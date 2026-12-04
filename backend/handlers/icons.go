package handlers

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"flatnasgo-backend/config"

	"github.com/gin-gonic/gin"
)

// AliIcons Cache
type cachedAliIcons struct {
	Data      interface{}
	Timestamp time.Time
}

type aliIconRecord struct {
	Name        string `json:"name"`
	CnName      string `json:"cnName"`
	Domain      string `json:"domain"`
	Filename    string `json:"filename"`
	URL         string `json:"url"`
	DownloadURL string `json:"downloadUrl"`
}

var (
	aliIconsCache cachedAliIcons
	aliIconsMutex sync.RWMutex
	// Cache duration: 24 hours
	aliIconsCacheDuration = 24 * time.Hour
)

const (
	maxIconCacheSize    = 5 * 1024 * 1024
	defaultIconFileMode = 0644
)

var aliIconsSourceURLs = []string{
	"https://nasicon.top/icons.json",
	"https://2.nasicon.top/icons.json",
	"https://4.nasicon.top/icons.json",
	"https://icon-manager.1851365c.er.aliyun-esa.net/icons.json",
	"https://icon-manager2.1851365c.er.aliyun-esa.net/icons.json",
	"http://icon-manager3.1851365c.er.aliyun-esa.net/icons.json",
}

// IconStation (https://github.com/IMGZCQ/iconstation) icon library sources.
// Each file is {"icons":[{"name":"...","url":"https://..."}]} pointing at
// GitHub-hosted icon images (HD-Icons, homarr, open-icon-repository, etc.).
var iconStationSourceURLs = []string{
	"https://raw.githubusercontent.com/IMGZCQ/iconstation/main/static/json/HDiconsV2.json",
	"https://raw.githubusercontent.com/IMGZCQ/iconstation/main/static/json/homarr.json",
	"https://raw.githubusercontent.com/IMGZCQ/iconstation/main/static/json/open-icon.json",
	"https://raw.githubusercontent.com/IMGZCQ/iconstation/main/static/json/thiings-icons.json",
	"https://raw.githubusercontent.com/IMGZCQ/iconstation/main/static/json/MacIcons.json",
}

type iconStationRecord struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type iconStationFile struct {
	Icons []iconStationRecord `json:"icons"`
}

type iconCachePayload struct {
	URL     string `json:"url"`
	DataURL string `json:"dataUrl"`
}

type iconError struct {
	Status  int
	Code    string
	Message string
	Err     error
}

func (e *iconError) Error() string {
	return e.Message
}

func boolEnv(key string, fallback bool) bool {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return fallback
	}
	return v
}

func intEnv(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}

var (
	forceWebPEnabled = boolEnv("ICON_CACHE_FORCE_WEBP", true)
	webPQuality      = intEnv("ICON_CACHE_WEBP_QUALITY", 82)
)

func respondIconError(c *gin.Context, iconErr *iconError) {
	payload := gin.H{
		"success": false,
		"error": gin.H{
			"code":    iconErr.Code,
			"message": iconErr.Message,
		},
	}
	if iconErr.Err != nil {
		payload["error"].(gin.H)["details"] = iconErr.Err.Error()
	}
	c.JSON(iconErr.Status, payload)
}

func cacheNormalizedIconContent(content []byte, contentType string) (string, bool, *iconError) {
	if len(content) == 0 {
		return "", false, &iconError{
			Status:  http.StatusBadRequest,
			Code:    "empty_icon_content",
			Message: "Empty icon content",
		}
	}
	if len(content) > maxIconCacheSize {
		return "", false, &iconError{
			Status:  http.StatusRequestEntityTooLarge,
			Code:    "icon_too_large",
			Message: "Icon exceeds 5MB limit",
		}
	}

	ext := resolveImageExtension(contentType, content)
	if ext == "" {
		return "", false, &iconError{
			Status:  http.StatusUnsupportedMediaType,
			Code:    "unsupported_icon_type",
			Message: "Unsupported icon type",
		}
	}

	if ext == ".svg" {
		if err := validateSafeSVG(content); err != nil {
			return "", false, &iconError{
				Status:  http.StatusUnsupportedMediaType,
				Code:    "unsafe_svg",
				Message: "SVG contains unsupported or unsafe elements",
				Err:     err,
			}
		}
	}

	if forceWebPEnabled {
		normalizedContent, normalizedType, normalizedExt, converted, convErr := normalizeRasterToWebP(content, contentType, ext)
		if convErr != nil {
			log.Printf("[icon-cache] webp_normalize_failed err=%v", convErr)
		} else if converted {
			content = normalizedContent
			contentType = normalizedType
			ext = normalizedExt
		}
	}

	sum := sha256.Sum256(content)
	filename := fmt.Sprintf("%x%s", sum, ext)
	target := filepath.Join(config.IconCacheDir, filename)
	cacheHit := false
	if _, statErr := os.Stat(target); statErr == nil {
		cacheHit = true
	}
	if err := os.WriteFile(target, content, defaultIconFileMode); err != nil {
		return "", false, &iconError{
			Status:  http.StatusInternalServerError,
			Code:    "icon_cache_write_failed",
			Message: "Failed to write icon cache",
			Err:     err,
		}
	}
	return "/icon-cache/" + filename, cacheHit, nil
}

func cacheIconDataURLValue(raw string) (string, bool, *iconError) {
	content, contentType, err := decodeIconDataURL(raw)
	if err != nil {
		return "", false, err
	}
	return cacheNormalizedIconContent(content, contentType)
}

// CacheIcon caches a remote icon URL or dataURL to local disk.
func CacheIcon(c *gin.Context) {
	start := time.Now()
	var payload iconCachePayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		respondIconError(c, &iconError{
			Status:  http.StatusBadRequest,
			Code:    "invalid_json",
			Message: "Invalid JSON",
			Err:     err,
		})
		return
	}

	urlInput := strings.TrimSpace(payload.URL)
	dataURLInput := strings.TrimSpace(payload.DataURL)
	if (urlInput == "" && dataURLInput == "") || (urlInput != "" && dataURLInput != "") {
		respondIconError(c, &iconError{
			Status:  http.StatusBadRequest,
			Code:    "invalid_payload",
			Message: "Exactly one of url or dataUrl is required",
		})
		return
	}

	var (
		content     []byte
		contentType string
		err         *iconError
		sourceType  = "dataUrl"
	)
	if urlInput != "" {
		sourceType = "url"
		content, contentType, err = fetchIconFromURL(urlInput)
	} else {
		content, contentType, err = decodeIconDataURL(dataURLInput)
	}
	if err != nil {
		log.Printf("[icon-cache] source=%s cache_hit=false duration_ms=%d status=failed code=%s", sourceType, time.Since(start).Milliseconds(), err.Code)
		respondIconError(c, err)
		return
	}

	path, cacheHit, iconErr := cacheNormalizedIconContent(content, contentType)
	if iconErr != nil {
		log.Printf("[icon-cache] source=%s cache_hit=false duration_ms=%d status=failed code=%s", sourceType, time.Since(start).Milliseconds(), iconErr.Code)
		respondIconError(c, iconErr)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success":    true,
		"path":       path,
		"sourceType": sourceType,
		"cacheHit":   cacheHit,
		"mimeType":   contentType,
		"sizeBytes":  len(content),
	})
	log.Printf("[icon-cache] source=%s cache_hit=%t duration_ms=%d status=ok size=%d", sourceType, cacheHit, time.Since(start).Milliseconds(), len(content))
}

// getMergedIcons returns the merged icon library (nasicon + IconStation),
// using the 24h in-memory cache. The second return value collects upstream
// fetch errors (empty when at least one source succeeded).
func getMergedIcons() ([]aliIconRecord, []string) {
	aliIconsMutex.RLock()
	if aliIconsCache.Data != nil && time.Since(aliIconsCache.Timestamp) < aliIconsCacheDuration {
		if cached, ok := aliIconsCache.Data.([]aliIconRecord); ok {
			aliIconsMutex.RUnlock()
			return cached, nil
		}
	}
	aliIconsMutex.RUnlock()

	// Fetch from upstream
	client, err := getSharedProxyClient()
	if err != nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}

	type fetchResult struct {
		icons []aliIconRecord
		err   error
	}

	results := make(chan fetchResult, len(aliIconsSourceURLs)+len(iconStationSourceURLs))
	var wg sync.WaitGroup
	for _, sourceURL := range aliIconsSourceURLs {
		wg.Add(1)
		go func(sourceURL string) {
			defer wg.Done()
			icons, err := fetchAliIconsFromSource(client, sourceURL)
			results <- fetchResult{icons: icons, err: err}
		}(sourceURL)
	}
	for _, sourceURL := range iconStationSourceURLs {
		wg.Add(1)
		go func(sourceURL string) {
			defer wg.Done()
			icons, err := fetchIconStationFromSource(client, sourceURL)
			results <- fetchResult{icons: icons, err: err}
		}(sourceURL)
	}
	wg.Wait()
	close(results)

	merged := make([]aliIconRecord, 0)
	seen := make(map[string]struct{})
	var errs []string
	for result := range results {
		if result.err != nil {
			errs = append(errs, result.err.Error())
			continue
		}
		for _, icon := range result.icons {
			key := strings.TrimSpace(icon.DownloadURL)
			if key == "" {
				key = strings.TrimSpace(icon.URL)
			}
			if key == "" {
				key = fmt.Sprintf("%s|%s|%s", icon.Name, icon.CnName, icon.Filename)
			}
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			merged = append(merged, icon)
		}
	}

	if len(merged) == 0 {
		return nil, errs
	}

	// Update cache
	aliIconsMutex.Lock()
	aliIconsCache.Data = merged
	aliIconsCache.Timestamp = time.Now()
	aliIconsMutex.Unlock()

	return merged, errs
}

// GetAliIcons proxies the request to Alibaba Icon Manager to avoid CORS issues
func GetAliIcons(c *gin.Context) {
	merged, errs := getMergedIcons()
	if len(merged) == 0 {
		c.JSON(http.StatusBadGateway, gin.H{
			"error":   "Failed to fetch icons from all upstream sources",
			"details": strings.Join(errs, "; "),
		})
		return
	}
	c.JSON(http.StatusOK, merged)
}

// GetPublicIcons is the public (no-auth) icon library API for external callers.
// Query params: q (keyword filter on name/cnName/domain), limit (default 100,
// max 1000), offset (default 0). Returns direct image URLs.
func GetPublicIcons(c *gin.Context) {
	merged, errs := getMergedIcons()
	if len(merged) == 0 {
		c.JSON(http.StatusBadGateway, gin.H{
			"success": false,
			"error":   "Failed to fetch icons from all upstream sources",
			"details": strings.Join(errs, "; "),
		})
		return
	}

	q := strings.ToLower(strings.TrimSpace(c.Query("q")))
	limit := 100
	if v, err := strconv.Atoi(c.Query("limit")); err == nil && v > 0 {
		limit = v
	}
	if limit > 1000 {
		limit = 1000
	}
	offset := 0
	if v, err := strconv.Atoi(c.Query("offset")); err == nil && v > 0 {
		offset = v
	}

	filtered := merged
	if q != "" {
		filtered = make([]aliIconRecord, 0, len(merged))
		for _, icon := range merged {
			if strings.Contains(strings.ToLower(icon.Name), q) ||
				strings.Contains(strings.ToLower(icon.CnName), q) ||
				strings.Contains(strings.ToLower(icon.Domain), q) {
				filtered = append(filtered, icon)
			}
		}
	}

	total := len(filtered)
	page := []aliIconRecord{}
	if offset < total {
		end := offset + limit
		if end > total {
			end = total
		}
		page = filtered[offset:end]
	}

	type publicIcon struct {
		Name   string `json:"name"`
		CnName string `json:"cnName"`
		Domain string `json:"domain"`
		URL    string `json:"url"`
		Img    string `json:"img"`
	}
	icons := make([]publicIcon, 0, len(page))
	for _, icon := range page {
		u := strings.TrimSpace(icon.DownloadURL)
		if u == "" {
			u = strings.TrimSpace(icon.URL)
		}
		icons = append(icons, publicIcon{
			Name:   icon.Name,
			CnName: icon.CnName,
			Domain: icon.Domain,
			URL:    u,
			Img:    "/openapi/icons/img?name=" + url.QueryEscape(icon.Name),
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"total":   total,
		"count":   len(icons),
		"offset":  offset,
		"limit":   limit,
		"icons":   icons,
	})
}

// GetPublicIconImage serves an icon image by exact name from the merged library.
// The image is fetched through the backend proxy client (so GitHub-hosted icons
// work even where direct access is unreliable) and cached to icon-cache.
// GET /openapi/icons/img?name=<icon name>
func GetPublicIconImage(c *gin.Context) {
	name := strings.TrimSpace(c.Query("name"))
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "name is required"})
		return
	}

	merged, errs := getMergedIcons()
	if len(merged) == 0 {
		c.JSON(http.StatusBadGateway, gin.H{
			"success": false,
			"error":   "Failed to fetch icons from all upstream sources",
			"details": strings.Join(errs, "; "),
		})
		return
	}

	var target *aliIconRecord
	for i := range merged {
		if strings.EqualFold(merged[i].Name, name) || strings.EqualFold(merged[i].CnName, name) {
			target = &merged[i]
			break
		}
	}
	if target == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": "icon not found"})
		return
	}

	u := strings.TrimSpace(target.DownloadURL)
	if u == "" {
		u = strings.TrimSpace(target.URL)
	}
	if u == "" {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": "icon has no image url"})
		return
	}

	content, contentType, iconErr := fetchIconFromURL(u)
	if iconErr != nil {
		respondIconError(c, iconErr)
		return
	}

	// Best-effort disk cache so the file also exists under /icon-cache/.
	_, _, _ = cacheNormalizedIconContent(content, contentType)

	c.Header("Cache-Control", "public, max-age=86400")
	c.Data(http.StatusOK, contentType, content)
}

func fetchAliIconsFromSource(client *http.Client, sourceURL string) ([]aliIconRecord, error) {
	resp, err := client.Get(sourceURL)
	if err != nil {
		return nil, fmt.Errorf("fetch %s failed: %w", sourceURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s returned status %d", sourceURL, resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read %s failed: %w", sourceURL, err)
	}

	var icons []aliIconRecord
	if err := json.Unmarshal(body, &icons); err != nil {
		return nil, fmt.Errorf("parse %s failed: %w", sourceURL, err)
	}

	baseURL, err := url.Parse(sourceURL)
	if err != nil {
		return nil, fmt.Errorf("parse base url %s failed: %w", sourceURL, err)
	}
	baseURL.Path = "/"
	baseURL.RawQuery = ""
	baseURL.Fragment = ""

	normalized := make([]aliIconRecord, 0, len(icons))
	for _, icon := range icons {
		icon.URL = resolveAliIconURL(baseURL, icon.URL)
		icon.DownloadURL = resolveAliIconURL(baseURL, icon.DownloadURL)
		normalized = append(normalized, icon)
	}

	return normalized, nil
}

func fetchIconStationFromSource(client *http.Client, sourceURL string) ([]aliIconRecord, error) {
	resp, err := client.Get(sourceURL)
	if err != nil {
		return nil, fmt.Errorf("fetch %s failed: %w", sourceURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s returned status %d", sourceURL, resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read %s failed: %w", sourceURL, err)
	}

	var file iconStationFile
	if err := json.Unmarshal(body, &file); err != nil {
		return nil, fmt.Errorf("parse %s failed: %w", sourceURL, err)
	}

	records := make([]aliIconRecord, 0, len(file.Icons))
	for _, icon := range file.Icons {
		name := strings.TrimSpace(icon.Name)
		iconURL := strings.TrimSpace(icon.URL)
		if name == "" || iconURL == "" {
			continue
		}
		records = append(records, aliIconRecord{
			Name:        name,
			CnName:      name,
			URL:         iconURL,
			DownloadURL: iconURL,
		})
	}
	return records, nil
}

func resolveAliIconURL(baseURL *url.URL, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "data:") {
		return raw
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if parsed.IsAbs() {
		return parsed.String()
	}
	if baseURL == nil {
		return raw
	}
	return baseURL.ResolveReference(parsed).String()
}

// GetIconBase64 fetches a URL and returns it as base64
func GetIconBase64(c *gin.Context) {
	urlStr := c.Query("url")
	if urlStr == "" {
		respondIconError(c, &iconError{
			Status:  http.StatusBadRequest,
			Code:    "missing_url",
			Message: "Missing url parameter",
		})
		return
	}

	body, contentType, err := fetchIconFromURL(urlStr)
	if err != nil {
		respondIconError(c, err)
		return
	}

	if len(body) == 0 {
		respondIconError(c, &iconError{
			Status:  http.StatusBadRequest,
			Code:    "empty_icon_content",
			Message: "Empty icon content",
		})
		return
	}

	ext := resolveImageExtension(contentType, body)
	if ext == "" {
		respondIconError(c, &iconError{
			Status:  http.StatusUnsupportedMediaType,
			Code:    "unsupported_icon_type",
			Message: "Unsupported icon type",
		})
		return
	}

	if ext == ".svg" {
		if err := validateSafeSVG(body); err != nil {
			respondIconError(c, &iconError{
				Status:  http.StatusUnsupportedMediaType,
				Code:    "unsafe_svg",
				Message: "SVG contains unsupported or unsafe elements",
				Err:     err,
			})
			return
		}
	}

	if normalizedType := mimeTypeFromExt(ext); normalizedType != "" {
		contentType = normalizedType
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	base64Str := base64.StdEncoding.EncodeToString(body)
	dataURI := fmt.Sprintf("data:%s;base64,%s", contentType, base64Str)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"icon":    dataURI,
	})
}

func fetchIconFromURL(urlStr string) ([]byte, string, *iconError) {
	parsed, err := url.Parse(urlStr)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, "", &iconError{
			Status:  http.StatusBadRequest,
			Code:    "invalid_url",
			Message: "Invalid URL",
			Err:     err,
		}
	}
	if IsBlockedHost(parsed.Hostname()) {
		return nil, "", &iconError{
			Status:  http.StatusForbidden,
			Code:    "blocked_host",
			Message: "Target host is not allowed",
		}
	}

	client, err := getSharedProxyClient()
	if err != nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Get(urlStr)
	if err != nil {
		return nil, "", &iconError{
			Status:  http.StatusBadGateway,
			Code:    "fetch_failed",
			Message: "Failed to fetch icon",
			Err:     err,
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", &iconError{
			Status:  http.StatusBadGateway,
			Code:    "upstream_status_not_ok",
			Message: fmt.Sprintf("Upstream returned non-200 status: %d", resp.StatusCode),
		}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxIconCacheSize+1))
	if err != nil {
		return nil, "", &iconError{
			Status:  http.StatusBadGateway,
			Code:    "fetch_read_failed",
			Message: "Failed to read icon body",
			Err:     err,
		}
	}
	if len(body) > maxIconCacheSize {
		return nil, "", &iconError{
			Status:  http.StatusRequestEntityTooLarge,
			Code:    "icon_too_large",
			Message: "Icon exceeds 5MB limit",
		}
	}
	return body, resp.Header.Get("Content-Type"), nil
}

func decodeIconDataURL(raw string) ([]byte, string, *iconError) {
	if !strings.HasPrefix(raw, "data:") {
		return nil, "", &iconError{
			Status:  http.StatusBadRequest,
			Code:    "invalid_data_url",
			Message: "Invalid dataUrl",
		}
	}
	comma := strings.Index(raw, ",")
	if comma <= 5 {
		return nil, "", &iconError{
			Status:  http.StatusBadRequest,
			Code:    "invalid_data_url",
			Message: "Invalid dataUrl",
		}
	}

	meta := raw[5:comma]
	dataPart := raw[comma+1:]
	if !strings.Contains(strings.ToLower(meta), ";base64") {
		return nil, "", &iconError{
			Status:  http.StatusBadRequest,
			Code:    "data_url_not_base64",
			Message: "dataUrl must be base64 encoded",
		}
	}
	baseType := strings.TrimSpace(strings.Split(meta, ";")[0])
	decoded, err := base64.StdEncoding.DecodeString(dataPart)
	if err != nil {
		return nil, "", &iconError{
			Status:  http.StatusBadRequest,
			Code:    "invalid_base64_data_url",
			Message: "Invalid base64 dataUrl",
			Err:     err,
		}
	}
	if len(decoded) > maxIconCacheSize {
		return nil, "", &iconError{
			Status:  http.StatusRequestEntityTooLarge,
			Code:    "icon_too_large",
			Message: "Icon exceeds 5MB limit",
		}
	}
	return decoded, baseType, nil
}

func validateSafeSVG(content []byte) error {
	lower := strings.ToLower(string(content))
	unsafeTokens := []string{
		"<script",
		"javascript:",
		"onload=",
		"onerror=",
		"onclick=",
		"<foreignobject",
		"<iframe",
		"<object",
		"<embed",
	}
	for _, token := range unsafeTokens {
		if strings.Contains(lower, token) {
			return fmt.Errorf("contains unsafe token: %s", token)
		}
	}
	return nil
}

func resolveImageExtension(contentType string, content []byte) string {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	if semi := strings.Index(ct, ";"); semi > 0 {
		ct = ct[:semi]
	}

	if ext := imageExtFromMime(ct); ext != "" {
		return ext
	}
	detected := strings.ToLower(http.DetectContentType(content))
	if semi := strings.Index(detected, ";"); semi > 0 {
		detected = detected[:semi]
	}
	if ext := imageExtFromMime(detected); ext != "" {
		return ext
	}
	if looksLikeSVG(content) {
		return ".svg"
	}
	if looksLikeICO(content) {
		return ".ico"
	}
	return ""
}

func imageExtFromMime(m string) string {
	switch m {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "image/svg+xml":
		return ".svg"
	case "image/x-icon", "image/vnd.microsoft.icon":
		return ".ico"
	}
	if m != "" {
		if exts, _ := mime.ExtensionsByType(m); len(exts) > 0 {
			for _, ext := range exts {
				switch ext {
				case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg", ".ico":
					if ext == ".jpeg" {
						return ".jpg"
					}
					return ext
				}
			}
		}
	}
	return ""
}

func mimeTypeFromExt(ext string) string {
	switch ext {
	case ".png":
		return "image/png"
	case ".jpg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".svg":
		return "image/svg+xml"
	case ".ico":
		return "image/x-icon"
	}
	return ""
}

func looksLikeSVG(content []byte) bool {
	trimmed := strings.TrimSpace(string(content))
	if trimmed == "" {
		return false
	}
	lower := strings.ToLower(trimmed)
	return strings.HasPrefix(lower, "<?xml") || strings.Contains(lower, "<svg")
}

func looksLikeICO(content []byte) bool {
	if len(content) < 4 {
		return false
	}
	return bytes.Equal(content[:4], []byte{0x00, 0x00, 0x01, 0x00})
}

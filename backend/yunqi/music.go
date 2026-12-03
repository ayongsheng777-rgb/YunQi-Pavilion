package yunqi

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"flatnasgo-backend/utils"

	"github.com/gin-gonic/gin"
)

// ---------------------------------------------------------------------------
// 音乐模块（LX Music 集成）：
//   - 云栖阁后端把前端的音乐请求代理给同项目的 music-engine 服务
//     （搜歌/歌词/榜单/歌单/音源脚本沙盒解析播放地址）
//   - 下载：后端把解析出的播放地址直接下载到 NAS 指定目录
//   - 配置存 data/yunqi/music_config.json
// ---------------------------------------------------------------------------

type MusicConfig struct {
	EngineURL      string `json:"engineUrl"`      // 音乐引擎地址（同 compose 网络内用 http://music-engine:23400）
	ProxyEnabled   bool   `json:"proxyEnabled"`   // 是否给引擎开代理
	ProxyHost      string `json:"proxyHost"`      // 代理主机（默认 NAS 本机 sing-box）
	ProxyPort      int    `json:"proxyPort"`      // 代理端口
	ProxyUser      string `json:"proxyUser"`      // 代理账号（sing-box 2026-10-21 起要认证）
	ProxyPass      string `json:"proxyPass,omitempty"` // 代理密码（只存 NAS 配置，接口不回传明文）
	DownloadDir    string `json:"downloadDir"`    // 容器内下载目录（compose 挂载 NAS 目录到 /downloads）
	DefaultSource  string `json:"defaultSource"`  // 默认音源平台 kw/kg/tx/wy/mg
	DefaultQuality string `json:"defaultQuality"` // 默认音质 128k/320k/flac/flac24bit
	DefaultMode    string `json:"defaultMode"`    // 默认模式 play/download/playDownload
	LyricDownload  bool   `json:"lyricDownload"`  // 下载歌曲时是否同时下载歌词（.lrc）
	AutoPlay       bool   `json:"autoPlay"`       // 打开网页时自动播放 NAS 上已下载的音乐
}

func musicConfigFile() string {
	return filepath.Join(YunqiDir(), "music_config.json")
}

func defaultMusicConfig() MusicConfig {
	return MusicConfig{
		EngineURL:      "http://music-engine:23400",
		ProxyEnabled:   true,
		ProxyHost:      "192.168.57.228",
		ProxyPort:      7890,
		DownloadDir:    "/downloads",
		DefaultSource:  "kw",
		DefaultQuality: "320k",
		DefaultMode:    "play",
	}
}

func loadMusicConfig() MusicConfig {
	cfg := defaultMusicConfig()
	var saved MusicConfig
	if err := utils.ReadJSON(musicConfigFile(), &saved); err == nil {
		if saved.EngineURL != "" {
			cfg.EngineURL = saved.EngineURL
		}
		cfg.ProxyEnabled = saved.ProxyEnabled
		if saved.ProxyHost != "" {
			cfg.ProxyHost = saved.ProxyHost
		}
		if saved.ProxyPort > 0 {
			cfg.ProxyPort = saved.ProxyPort
		}
		// 代理账号密码也要读回来：下载走代理时靠它认证，漏读会导致 407（2026-10-31 实测）
		if saved.ProxyUser != "" {
			cfg.ProxyUser = saved.ProxyUser
		}
		if saved.ProxyPass != "" {
			cfg.ProxyPass = saved.ProxyPass
		}
		if saved.DownloadDir != "" {
			cfg.DownloadDir = saved.DownloadDir
		}
		if saved.DefaultSource != "" {
			cfg.DefaultSource = saved.DefaultSource
		}
		if saved.DefaultQuality != "" {
			cfg.DefaultQuality = saved.DefaultQuality
		}
		if saved.DefaultMode != "" {
			cfg.DefaultMode = saved.DefaultMode
		}
		cfg.LyricDownload = saved.LyricDownload
		cfg.AutoPlay = saved.AutoPlay
	}
	return cfg
}

func saveMusicConfig(cfg MusicConfig) error {
	_ = os.MkdirAll(filepath.Dir(musicConfigFile()), 0755)
	return utils.WriteJSON(musicConfigFile(), cfg)
}

// musicProxyURL 拼带账号的代理地址（如 http://anyong:***@192.168.57.228:7890）
func musicProxyURL(cfg MusicConfig) string {
	u := &url.URL{Scheme: "http", Host: fmt.Sprintf("%s:%d", cfg.ProxyHost, cfg.ProxyPort)}
	if cfg.ProxyUser != "" {
		u.User = url.UserPassword(cfg.ProxyUser, cfg.ProxyPass)
	}
	return u.String()
}

// 把代理配置推给引擎（引擎运行时生效）
func pushProxyToEngine(cfg MusicConfig) {
	body := map[string]interface{}{"proxy": nil}
	if cfg.ProxyEnabled {
		body["proxy"] = map[string]interface{}{"host": cfg.ProxyHost, "port": cfg.ProxyPort, "user": cfg.ProxyUser, "pass": cfg.ProxyPass}
	}
	data, _ := json.Marshal(body)
	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequest("POST", strings.TrimRight(cfg.EngineURL, "/")+"/api/config", bytes.NewReader(data))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err == nil {
		resp.Body.Close()
	}
}

// ---- 配置接口 ----

// GET /api/music/config
func MusicGetConfig(c *gin.Context) {
	cfg := loadMusicConfig()
	cfg.ProxyPass = "" // 密码不回前端；保存时留空=不改
	c.JSON(http.StatusOK, gin.H{"config": cfg})
}

// POST /api/music/config
func MusicSaveConfig(c *gin.Context) {
	var cfg MusicConfig
	if err := c.ShouldBindJSON(&cfg); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "配置格式不对"})
		return
	}
	def := defaultMusicConfig()
	if cfg.EngineURL == "" {
		cfg.EngineURL = def.EngineURL
	}
	if cfg.ProxyHost == "" {
		cfg.ProxyHost = def.ProxyHost
	}
	if cfg.ProxyPort <= 0 {
		cfg.ProxyPort = def.ProxyPort
	}
	if cfg.DownloadDir == "" {
		cfg.DownloadDir = def.DownloadDir
	}
	if cfg.DefaultSource == "" {
		cfg.DefaultSource = def.DefaultSource
	}
	if cfg.DefaultQuality == "" {
		cfg.DefaultQuality = def.DefaultQuality
	}
	if cfg.DefaultMode == "" {
		cfg.DefaultMode = def.DefaultMode
	}
	if cfg.ProxyPass == "" || cfg.ProxyUser == "" {
		old := loadMusicConfig()
		if cfg.ProxyPass == "" {
			cfg.ProxyPass = old.ProxyPass
		}
		if cfg.ProxyUser == "" {
			cfg.ProxyUser = old.ProxyUser
		}
	}
	if err := saveMusicConfig(cfg); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存配置失败"})
		return
	}
	pushProxyToEngine(cfg)
	c.JSON(http.StatusOK, gin.H{"success": true, "config": cfg})
}

// ---- 引擎代理 ----

var engineClient = &http.Client{Timeout: 60 * time.Second}

// 取播放地址要等引擎逐个试音源脚本，慢平台可能要几分钟，用单独的长超时
var engineSlowClient = &http.Client{Timeout: 240 * time.Second}

// engineRequest 构造向引擎的请求，path 形如 /api/search
func engineRequest(cfg MusicConfig, method, path string, query url.Values, body io.Reader, contentType string) (*http.Response, error) {
	return engineRequestWith(cfg, engineClient, method, path, query, body, contentType)
}

func engineRequestWith(cfg MusicConfig, client *http.Client, method, path string, query url.Values, body io.Reader, contentType string) (*http.Response, error) {
	u := strings.TrimRight(cfg.EngineURL, "/") + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequest(method, u, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return client.Do(req)
}

// musicProxy 把某个引擎接口原样代理给前端
func MusicProxyEngine(enginePath string) gin.HandlerFunc {
	return func(c *gin.Context) {
		cfg := loadMusicConfig()
		var body io.Reader
		var contentType string
		if c.Request.Method == "POST" {
			data, _ := io.ReadAll(c.Request.Body)
			body = bytes.NewReader(data)
			contentType = "application/json"
		}
		path := enginePath
		// 路径参数 :id 替换
		if id := c.Param("id"); id != "" {
			path = strings.Replace(path, ":id", url.PathEscape(id), 1)
		}
		resp, err := engineRequest(cfg, c.Request.Method, path, c.Request.URL.Query(), body, contentType)
		if err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 502, "msg": "音乐引擎连不上：" + err.Error()})
			return
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		c.Data(http.StatusOK, "application/json; charset=utf-8", data)
	}
}

// ---- 下载 ----

type DownloadTask struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Singer    string    `json:"singer"`
	Source    string    `json:"source"`
	Quality   string    `json:"quality"`
	Status    string    `json:"status"` // downloading / done / failed
	Progress  int64     `json:"progress"`
	Total     int64     `json:"total"`
	File      string    `json:"file"`
	Error     string    `json:"error,omitempty"`
	StartedAt time.Time `json:"startedAt"`
}

var (
	downloadMu    sync.Mutex
	downloadTasks = map[string]*DownloadTask{}
	downloadOrder []string
)

func qualityExt(quality string) string {
	if strings.HasPrefix(quality, "flac") {
		return ".flac"
	}
	return ".mp3"
}

// cleanFileName 去掉文件名非法字符
func cleanFileName(name string) string {
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")
	name = strings.TrimSpace(replacer.Replace(name))
	if len([]rune(name)) > 120 {
		name = string([]rune(name)[:120])
	}
	if name == "" {
		name = "music"
	}
	return name
}

// POST /api/music/download  { source, musicInfo, quality }
func MusicDownload(c *gin.Context) {
	var req struct {
		Source    string                 `json:"source"`
		MusicInfo map[string]interface{} `json:"musicInfo"`
		Quality   string                 `json:"quality"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.MusicInfo == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数不对"})
		return
	}
	cfg := loadMusicConfig()
	if req.Quality == "" {
		req.Quality = cfg.DefaultQuality
	}
	name, _ := req.MusicInfo["name"].(string)
	singer, _ := req.MusicInfo["singer"].(string)
	task := &DownloadTask{
		ID:        fmt.Sprintf("dl-%d", time.Now().UnixNano()),
		Name:      name,
		Singer:    singer,
		Source:    req.Source,
		Quality:   req.Quality,
		Status:    "downloading",
		StartedAt: time.Now(),
	}
	downloadMu.Lock()
	downloadTasks[task.ID] = task
	downloadOrder = append([]string{task.ID}, downloadOrder...)
	if len(downloadOrder) > 50 {
		downloadOrder = downloadOrder[:50]
	}
	downloadMu.Unlock()

	go runDownload(cfg, task, req.Source, req.MusicInfo)

	c.JSON(http.StatusOK, gin.H{"success": true, "taskId": task.ID})
}

// 下载用的浏览器 UA：引擎验真用浏览器 UA，有些 CDN 对 Go 默认 UA 直接 403，
// 两边用同一个 UA 避免"验真通过、下载被拒"。
const downloadUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36"

// fetchMusicURL 问引擎要播放地址（长超时：引擎要逐个试音源脚本，还会降档）。
// 返回地址和实际取到的音质。
func fetchMusicURL(cfg MusicConfig, source string, musicInfo map[string]interface{}, quality string) (string, string, error) {
	payload, _ := json.Marshal(map[string]interface{}{"source": source, "musicInfo": musicInfo, "quality": quality})
	resp, err := engineRequestWith(cfg, engineSlowClient, "POST", "/api/music-url", nil, bytes.NewReader(payload), "application/json")
	if err != nil {
		return "", "", fmt.Errorf("音乐引擎连不上")
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var engineResp struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			URL     string `json:"url"`
			Quality string `json:"quality"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &engineResp) != nil || engineResp.Code != 0 || engineResp.Data.URL == "" {
		msg := engineResp.Msg
		if msg == "" {
			msg = "拿不到播放地址"
		}
		return "", "", fmt.Errorf("%s", msg)
	}
	actual := engineResp.Data.Quality
	if actual == "" {
		actual = quality
	}
	return engineResp.Data.URL, actual, nil
}

// downloadFile 把地址下载到 filePath，更新 task 进度；失败删残文件并返回错误。
func downloadFile(cfg MusicConfig, task *DownloadTask, fileURL, filePath string) error {
	dlClient := &http.Client{}
	if cfg.ProxyEnabled && cfg.ProxyHost != "" {
		proxyURL, perr := url.Parse(musicProxyURL(cfg))
		if perr == nil {
			dlClient.Transport = &http.Transport{Proxy: http.ProxyURL(proxyURL)}
		}
	}
	req, err := http.NewRequest("GET", fileURL, nil)
	if err != nil {
		return fmt.Errorf("下载地址不对")
	}
	req.Header.Set("User-Agent", downloadUA)
	dlResp, err := dlClient.Do(req)
	if err != nil {
		return fmt.Errorf("下载失败")
	}
	defer dlResp.Body.Close()
	if dlResp.StatusCode != 200 {
		return fmt.Errorf("下载失败（%d）", dlResp.StatusCode)
	}
	downloadMu.Lock()
	task.Total = dlResp.ContentLength
	task.Progress = 0
	downloadMu.Unlock()
	f, err := os.Create(filePath)
	if err != nil {
		return fmt.Errorf("写文件失败")
	}
	defer f.Close()
	buf := make([]byte, 64*1024)
	for {
		n, rerr := dlResp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				os.Remove(filePath)
				return fmt.Errorf("写文件失败")
			}
			downloadMu.Lock()
			task.Progress += int64(n)
			downloadMu.Unlock()
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			os.Remove(filePath)
			return fmt.Errorf("下载中断")
		}
	}
	return nil
}

// normSongKey 归一化歌名/歌手用于跨平台同名匹配
func normSongKey(s string) string {
	r := strings.NewReplacer(" ", "", "　", "", "-", "", "_", "", "·", "", "・", "", "'", "", "\"", "", "(", "", ")", "", "（", "", "）", "", "[", "", "]", "", "《", "", "》", "")
	return strings.ToLower(r.Replace(strings.TrimSpace(s)))
}

// findSameSongOnOtherSource 在其他平台搜同名同歌手的歌，找到返回其平台和歌曲信息。
func findSameSongOnOtherSource(cfg MusicConfig, name, singer, exclude string) (string, map[string]interface{}, bool) {
	wantName := normSongKey(name)
	wantSinger := normSongKey(singer)
	for _, src := range []string{"kw", "kg", "tx", "wy", "mg"} {
		if src == exclude {
			continue
		}
		q := url.Values{}
		q.Set("source", src)
		q.Set("q", strings.TrimSpace(name+" "+singer))
		q.Set("limit", "10")
		resp, err := engineRequest(cfg, "GET", "/api/search", q, nil, "")
		if err != nil {
			continue
		}
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		var sr struct {
			Code int `json:"code"`
			Data struct {
				List []map[string]interface{} `json:"list"`
			} `json:"data"`
		}
		if json.Unmarshal(data, &sr) != nil || sr.Code != 0 {
			continue
		}
		for _, it := range sr.Data.List {
			n, _ := it["name"].(string)
			s, _ := it["singer"].(string)
			nn, ns := normSongKey(n), normSongKey(s)
			nameOK := nn == wantName || strings.Contains(nn, wantName) || strings.Contains(wantName, nn)
			singerOK := wantSinger == "" || ns == wantSinger || strings.Contains(ns, wantSinger) || strings.Contains(wantSinger, ns)
			if nameOK && singerOK {
				return src, it, true
			}
		}
	}
	return "", nil, false
}

func runDownload(cfg MusicConfig, task *DownloadTask, source string, musicInfo map[string]interface{}) {
	fail := func(msg string) {
		downloadMu.Lock()
		task.Status = "failed"
		task.Error = msg
		downloadMu.Unlock()
	}
	downloadDir := resolveDownloadDir(cfg)
	if err := os.MkdirAll(downloadDir, 0755); err != nil {
		fail("下载目录打不开：" + downloadDir)
		return
	}

	// 尝试顺序：原平台（失败重新取址再试一次）→ 换其他平台同名歌（最多换 2 个平台）。
	// 引擎取址本身已带脚本切换和音质降档，这里再兜一层下载失败与平台级失败。
	type attempt struct {
		source string
		info   map[string]interface{}
	}
	attempts := []attempt{{source, musicInfo}, {source, musicInfo}}
	triedOther := map[string]bool{source: true}
	var lastErr error
	var usedSource, usedQuality, filePath, fileName string
	var usedInfo map[string]interface{}
	for i := 0; i < len(attempts); i++ {
		at := attempts[i]
		fileURL, actualQuality, err := fetchMusicURL(cfg, at.source, at.info, task.Quality)
		if err == nil {
			fileName = cleanFileName(task.Name+" - "+task.Singer) + qualityExt(actualQuality)
			filePath = filepath.Join(downloadDir, fileName)
			downloadMu.Lock()
			task.File = fileName
			downloadMu.Unlock()
			err = downloadFile(cfg, task, fileURL, filePath)
		}
		if err == nil {
			usedSource, usedQuality, usedInfo = at.source, actualQuality, at.info
			break
		}
		lastErr = err
		// 原平台两次都失败后，找同名歌的其他平台版本排进尝试队列
		if i == 1 {
			for len(attempts) < 4 {
				ns, ninfo, ok := findSameSongOnOtherSource(cfg, task.Name, task.Singer, source)
				if !ok || triedOther[ns] {
					break
				}
				triedOther[ns] = true
				attempts = append(attempts, attempt{ns, ninfo})
			}
		}
	}
	if usedSource == "" {
		msg := "下载失败"
		if lastErr != nil {
			msg = lastErr.Error()
		}
		fail(msg)
		return
	}

	downloadMu.Lock()
	task.Status = "done"
	task.Progress = task.Total
	task.Source = usedSource
	task.Quality = usedQuality
	downloadMu.Unlock()

	// 歌单记录 + 按设置同步下载歌词（用实际下载成功的平台信息）
	hasLyric := false
	if cfg.LyricDownload {
		hasLyric = fetchAndSaveLyric(cfg, usedSource, usedInfo, filePath)
	}
	if st, err := os.Stat(filePath); err == nil {
		recordDownloaded(DownloadedSong{
			Name: task.Name, Singer: task.Singer, File: fileName, Path: filePath,
			Size: st.Size(), HasLyric: hasLyric, Source: usedSource, Quality: usedQuality,
			DownloadedAt: time.Now(),
		})
	}
}

// resolveDownloadDir 把设置里的下载目录写法翻译成容器内绝对路径：
//   空 = /downloads；vol1/... 或 vol2/... 开头 = 对应磁盘下的任意路径；
//   以 / 开头 = 容器内绝对路径原样用；只填名字 = /downloads 下的子目录。
func resolveDownloadDir(cfg MusicConfig) string {
	dir := strings.TrimSpace(cfg.DownloadDir)
	switch {
	case dir == "":
		return "/downloads"
	case dir == "vol1" || dir == "vol2" ||
		strings.HasPrefix(dir, "vol1/") || strings.HasPrefix(dir, "vol2/"):
		return filepath.Join("/nas", dir)
	case filepath.IsAbs(dir):
		return dir
	default:
		return filepath.Join("/downloads", dir)
	}
}

// ---- 歌单：已下载歌曲的持久记录 + 目录扫描 ----

type DownloadedSong struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Singer       string    `json:"singer"`
	File         string    `json:"file"`
	Path         string    `json:"path"`
	Size         int64     `json:"size"`
	HasLyric     bool      `json:"hasLyric"`
	Source       string    `json:"source"`
	Quality      string    `json:"quality"`
	DownloadedAt time.Time `json:"downloadedAt"`
}

var playlistMu sync.Mutex

func downloadIndexFile() string {
	return filepath.Join(YunqiDir(), "download_index.json")
}

func songID(absPath string) string {
	h := sha1.Sum([]byte(absPath))
	return hex.EncodeToString(h[:])[:16]
}

func loadDownloadIndex() []DownloadedSong {
	var list []DownloadedSong
	if err := utils.ReadJSON(downloadIndexFile(), &list); err != nil {
		return []DownloadedSong{}
	}
	return list
}

func saveDownloadIndex(list []DownloadedSong) {
	_ = os.MkdirAll(filepath.Dir(downloadIndexFile()), 0755)
	_ = utils.WriteJSON(downloadIndexFile(), list)
}

// recordDownloaded 把一首下载完成的歌记入歌单（同路径覆盖）
func recordDownloaded(song DownloadedSong) {
	playlistMu.Lock()
	defer playlistMu.Unlock()
	list := loadDownloadIndex()
	out := list[:0]
	for _, s := range list {
		if s.Path != song.Path {
			out = append(out, s)
		}
	}
	song.ID = songID(song.Path)
	list = append(out, song)
	saveDownloadIndex(list)
}

func lyricSidecar(audioPath string) string {
	ext := filepath.Ext(audioPath)
	return strings.TrimSuffix(audioPath, ext) + ".lrc"
}

// fetchAndSaveLyric 问引擎要歌词并存成同名 .lrc；成功返回 true
func fetchAndSaveLyric(cfg MusicConfig, source string, musicInfo map[string]interface{}, audioPath string) bool {
	mi, _ := json.Marshal(musicInfo)
	q := url.Values{}
	q.Set("source", source)
	q.Set("musicInfo", string(mi))
	resp, err := engineRequest(cfg, "GET", "/api/lyric", q, nil, "")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	var env struct {
		Data struct {
			Lyric string `json:"lyric"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &env) != nil || strings.TrimSpace(env.Data.Lyric) == "" {
		return false
	}
	return os.WriteFile(lyricSidecar(audioPath), []byte(env.Data.Lyric), 0644) == nil
}

var audioExts = map[string]bool{".mp3": true, ".flac": true, ".m4a": true, ".wav": true, ".ogg": true}

// buildPlaylist 组装当前歌单：下载记录（文件还在的）+ 扫描当前下载目录里未记录的音频文件
func buildPlaylist(cfg MusicConfig) []DownloadedSong {
	byPath := map[string]*DownloadedSong{}
	var list []DownloadedSong
	add := func(s DownloadedSong) {
		if _, ok := byPath[s.Path]; ok {
			return
		}
		s.ID = songID(s.Path)
		cp := s
		byPath[s.Path] = &cp
		list = append(list, cp)
	}
	for _, s := range loadDownloadIndex() {
		if st, err := os.Stat(s.Path); err == nil && !st.IsDir() {
			s.Size = st.Size()
			_, lerr := os.Stat(lyricSidecar(s.Path))
			s.HasLyric = lerr == nil
			add(s)
		}
	}
	dir := resolveDownloadDir(cfg)
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if e.IsDir() || !audioExts[strings.ToLower(filepath.Ext(e.Name()))] {
				continue
			}
			p := filepath.Join(dir, e.Name())
			if _, ok := byPath[p]; ok {
				continue
			}
			info, ierr := e.Info()
			if ierr != nil {
				continue
			}
			base := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			name, singer := base, ""
			if parts := strings.SplitN(base, " - ", 2); len(parts) == 2 {
				name, singer = parts[0], parts[1]
			}
			_, lerr := os.Stat(lyricSidecar(p))
			add(DownloadedSong{
				Name: name, Singer: singer, File: e.Name(), Path: p,
				Size: info.Size(), HasLyric: lerr == nil,
				Source: "local", DownloadedAt: info.ModTime(),
			})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].DownloadedAt.After(list[j].DownloadedAt) })
	return list
}

// GET /api/music/playlist
func MusicPlaylist(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"list": buildPlaylist(loadMusicConfig())})
}

// GET /api/music/stream?id=  播放已下载的本地歌曲（支持 token 查询参数，音频标签用）
func MusicStream(c *gin.Context) {
	id := c.Query("id")
	for _, s := range buildPlaylist(loadMusicConfig()) {
		if s.ID == id {
			c.File(s.Path)
			return
		}
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "歌曲不存在"})
}

// GET /api/music/playlist/lyric?id=  读本地歌的 .lrc 歌词
func MusicPlaylistLyric(c *gin.Context) {
	id := c.Query("id")
	for _, s := range buildPlaylist(loadMusicConfig()) {
		if s.ID == id {
			data, err := os.ReadFile(lyricSidecar(s.Path))
			if err != nil {
				c.JSON(http.StatusOK, gin.H{"lyric": ""})
				return
			}
			c.JSON(http.StatusOK, gin.H{"lyric": string(data)})
			return
		}
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "歌曲不存在"})
}

// POST /api/music/playlist/delete { id }
func MusicPlaylistDelete(c *gin.Context) {
	var req struct {
		ID string `json:"id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.ID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数不对"})
		return
	}
	for _, s := range buildPlaylist(loadMusicConfig()) {
		if s.ID == req.ID {
			_ = os.Remove(s.Path)
			_ = os.Remove(lyricSidecar(s.Path))
			playlistMu.Lock()
			var kept []DownloadedSong
			for _, x := range loadDownloadIndex() {
				if x.Path != s.Path {
					kept = append(kept, x)
				}
			}
			saveDownloadIndex(kept)
			playlistMu.Unlock()
			c.JSON(http.StatusOK, gin.H{"success": true})
			return
		}
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "歌曲不存在"})
}

// GET /api/music/download/tasks
func MusicDownloadTasks(c *gin.Context) {
	downloadMu.Lock()
	defer downloadMu.Unlock()
	list := []*DownloadTask{}
	for _, id := range downloadOrder {
		if t, ok := downloadTasks[id]; ok {
			list = append(list, t)
		}
	}
	c.JSON(http.StatusOK, gin.H{"tasks": list})
}

// DELETE /api/music/download/tasks/:id — 删除一条下载记录；失败任务同时删掉未下完的残文件
func MusicDownloadTaskDelete(c *gin.Context) {
	id := c.Param("id")
	downloadMu.Lock()
	t, ok := downloadTasks[id]
	if ok {
		delete(downloadTasks, id)
		for i, oid := range downloadOrder {
			if oid == id {
				downloadOrder = append(downloadOrder[:i], downloadOrder[i+1:]...)
				break
			}
		}
	}
	downloadMu.Unlock()
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "任务不存在"})
		return
	}
	if t.Status == "failed" && t.File != "" {
		cfg := loadMusicConfig()
		_ = os.Remove(filepath.Join(resolveDownloadDir(cfg), t.File))
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// DELETE /api/music/download/tasks?status=failed — 清空所有失败的下载记录（含残文件）
func MusicDownloadTasksClearFailed(c *gin.Context) {
	if c.Query("status") != "failed" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "只支持 status=failed"})
		return
	}
	cfg := loadMusicConfig()
	dir := resolveDownloadDir(cfg)
	downloadMu.Lock()
	removed := 0
	kept := downloadOrder[:0]
	for _, id := range downloadOrder {
		if t, ok := downloadTasks[id]; ok && t.Status == "failed" {
			if t.File != "" {
				_ = os.Remove(filepath.Join(dir, t.File))
			}
			delete(downloadTasks, id)
			removed++
		} else {
			kept = append(kept, id)
		}
	}
	downloadOrder = kept
	downloadMu.Unlock()
	c.JSON(http.StatusOK, gin.H{"success": true, "removed": removed})
}

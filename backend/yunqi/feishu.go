package yunqi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// ---------------------------------------------------------------------------
// 飞书机器人直推：IT&AI 日报到达云栖阁后，由云栖阁自己推飞书卡片。
// 配置存 data/yunqi/feishu.json（0600），设置页可改，换机器人不用动 n8n。
// 默认关闭；开启前 n8n 工作流里的飞书节点仍在推送，开启并测试通过后应移除
// 工作流飞书节点，避免重复推送。
// ---------------------------------------------------------------------------

type feishuConfig struct {
	Enabled   bool   `json:"enabled"`
	AppID     string `json:"appId"`
	AppSecret string `json:"appSecret"`
	ReceiveID string `json:"receiveId"` // 接收人 open_id
}

func feishuConfigFile() string {
	return filepath.Join(YunqiDir(), "feishu.json")
}

func loadFeishuConfig() feishuConfig {
	var cfg feishuConfig
	data, err := os.ReadFile(feishuConfigFile())
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(data, &cfg)
	return cfg
}

func saveFeishuConfig(cfg feishuConfig) error {
	if err := os.MkdirAll(YunqiDir(), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(feishuConfigFile(), data, 0600)
}

// GET /api/feishu-config（JWT）：不回传 Secret 原文，只报是否已保存。
func FeishuGetConfig(c *gin.Context) {
	cfg := loadFeishuConfig()
	c.JSON(http.StatusOK, gin.H{
		"enabled":   cfg.Enabled,
		"appId":     cfg.AppID,
		"receiveId": cfg.ReceiveID,
		"hasSecret": strings.TrimSpace(cfg.AppSecret) != "",
	})
}

type feishuConfigRequest struct {
	Enabled   *bool  `json:"enabled"`
	AppID     string `json:"appId"`
	AppSecret string `json:"appSecret"` // 留空表示保留原值
	ReceiveID string `json:"receiveId"`
}

func mergeFeishuRequest(req feishuConfigRequest) feishuConfig {
	cfg := loadFeishuConfig()
	if req.Enabled != nil {
		cfg.Enabled = *req.Enabled
	}
	if v := strings.TrimSpace(req.AppID); v != "" {
		cfg.AppID = v
	}
	if v := strings.TrimSpace(req.AppSecret); v != "" {
		cfg.AppSecret = v
	}
	if v := strings.TrimSpace(req.ReceiveID); v != "" {
		cfg.ReceiveID = v
	}
	return cfg
}

// POST /api/feishu-config（JWT）：保存飞书机器人配置。
func FeishuSaveConfig(c *gin.Context) {
	var req feishuConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求格式不对"})
		return
	}
	cfg := mergeFeishuRequest(req)
	if err := saveFeishuConfig(cfg); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "hasSecret": cfg.AppSecret != ""})
}

// POST /api/feishu-config/test（JWT）：用当前表单（Secret 留空用已保存的）发一条测试卡片。
func FeishuTestSend(c *gin.Context) {
	var req feishuConfigRequest
	_ = c.ShouldBindJSON(&req)
	cfg := mergeFeishuRequest(req)
	if cfg.AppID == "" || cfg.AppSecret == "" || cfg.ReceiveID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "App ID、App Secret、接收人 open_id 都要填"})
		return
	}
	card := map[string]interface{}{
		"config": map[string]interface{}{"wide_screen_mode": true},
		"header": map[string]interface{}{
			"template": "indigo",
			"title":    map[string]interface{}{"tag": "plain_text", "content": "📰 云栖阁飞书机器人测试"},
		},
		"elements": []interface{}{
			map[string]interface{}{"tag": "div", "text": map[string]interface{}{
				"tag": "lark_md", "content": "配置成功 ✅ 以后 IT&AI 日报会由云栖阁直接推到这里。",
			}},
		},
	}
	if err := feishuSendCards(cfg, []map[string]interface{}{card}); err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "发送失败：" + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func feishuHTTPClient() *http.Client {
	transport := &http.Transport{}
	if pu, err := url.Parse(sharedProxyURL()); err == nil && pu.Host != "" {
		transport.Proxy = http.ProxyURL(pu)
	}
	return &http.Client{Transport: transport, Timeout: 30 * time.Second}
}

func feishuTenantToken(cfg feishuConfig) (string, error) {
	body, _ := json.Marshal(map[string]string{"app_id": cfg.AppID, "app_secret": cfg.AppSecret})
	resp, err := feishuHTTPClient().Post(
		"https://open.feishu.cn/open-apis/auth/v3/tenant_access_token/internal",
		"application/json; charset=utf-8", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out struct {
		Code              int    `json:"code"`
		Msg               string `json:"msg"`
		TenantAccessToken string `json:"tenant_access_token"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("飞书响应解析失败")
	}
	if out.Code != 0 || out.TenantAccessToken == "" {
		return "", fmt.Errorf("获取飞书 token 失败（code=%d %s）", out.Code, out.Msg)
	}
	return out.TenantAccessToken, nil
}

func feishuSendCards(cfg feishuConfig, cards []map[string]interface{}) error {
	token, err := feishuTenantToken(cfg)
	if err != nil {
		return err
	}
	client := feishuHTTPClient()
	for _, card := range cards {
		content, _ := json.Marshal(card)
		payload, _ := json.Marshal(map[string]string{
			"receive_id": cfg.ReceiveID,
			"msg_type":   "interactive",
			"content":    string(content),
		})
		receiveIDType := "open_id"
		if strings.HasPrefix(cfg.ReceiveID, "oc_") {
			receiveIDType = "chat_id"
		}
		req, err := http.NewRequest(http.MethodPost,
			"https://open.feishu.cn/open-apis/im/v1/messages?receive_id_type="+receiveIDType,
			bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		var out struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		}
		_ = json.Unmarshal(raw, &out)
		if out.Code != 0 {
			return fmt.Errorf("飞书发送失败（code=%d %s）", out.Code, out.Msg)
		}
	}
	return nil
}

// --- 日报卡片渲染（移植自 n8n Workflow-02「飞书推送日报」节点，行为保持一致） ---

var feishuSectionMeta = map[string]struct{ emoji, tpl string }{
	"游娱": {"🎮", "carmine"},
	"硬件": {"🖥️", "blue"},
	"软件": {"💻", "turquoise"},
	"行业": {"🏭", "orange"},
	"AI":  {"🤖", "purple"},
}

func feishuLinkTitle(title, rawURL string) string {
	t := strings.TrimSpace(strings.NewReplacer("[", "", "]", "").Replace(title))
	if rawURL == "" {
		return t
	}
	return "[" + t + "](" + rawURL + ")"
}

func feishuStr(v interface{}) string {
	s, _ := v.(string)
	return s
}

func feishuList(v interface{}) []interface{} {
	l, _ := v.([]interface{})
	return l
}

func feishuMap(v interface{}) map[string]interface{} {
	m, _ := v.(map[string]interface{})
	return m
}

func feishuDiv(content string) map[string]interface{} {
	return map[string]interface{}{"tag": "div", "text": map[string]interface{}{"tag": "lark_md", "content": content}}
}

func feishuCard(template, title string, elements []interface{}) map[string]interface{} {
	return map[string]interface{}{
		"config": map[string]interface{}{"wide_screen_mode": true},
		"header": map[string]interface{}{
			"template": template,
			"title":    map[string]interface{}{"tag": "plain_text", "content": title},
		},
		"elements": elements,
	}
}

func buildFeishuOverviewCard(j map[string]interface{}) map[string]interface{} {
	sections := feishuList(j["sections"])
	parts := make([]string, 0, len(sections))
	for _, s := range sections {
		sec := feishuMap(s)
		parts = append(parts, fmt.Sprintf("%s %d", feishuStr(sec["name"]), len(feishuList(sec["items"]))))
	}
	count := 0
	if f, ok := j["count"].(float64); ok {
		count = int(f)
	}
	elements := []interface{}{feishuDiv(fmt.Sprintf("**今日 %d 条**\n%s", count, strings.Join(parts, " · ")))}
	if trend := feishuStr(j["trend"]); trend != "" {
		elements = append(elements, map[string]interface{}{"tag": "hr"})
		elements = append(elements, feishuDiv("**📈 今日概览**\n"+trend))
	}
	if bugs := feishuList(j["bugs"]); len(bugs) > 0 {
		var bm strings.Builder
		bm.WriteString("**🐛 今日 Bug / 故障速报**\n")
		for k, bv := range bugs {
			b := feishuMap(bv)
			fmt.Fprintf(&bm, "\n**%d. %s**", k+1, feishuLinkTitle(feishuStr(b["title"]), feishuStr(b["url"])))
			if v := feishuStr(b["problem"]); v != "" {
				bm.WriteString("\n问题：" + v)
			}
			if v := feishuStr(b["solution"]); v != "" {
				bm.WriteString("\n解决：" + v)
			}
		}
		elements = append(elements, map[string]interface{}{"tag": "hr"})
		elements = append(elements, feishuDiv(bm.String()))
	}
	return feishuCard("indigo", "📰 IT&AI日报 · "+feishuStr(j["reportDate"]), elements)
}

func buildFeishuSectionCard(name string, items []interface{}, partSuffix string) map[string]interface{} {
	meta, ok := feishuSectionMeta[name]
	if !ok {
		meta = struct{ emoji, tpl string }{"📌", "grey"}
	}
	var md strings.Builder
	for k, hv := range items {
		h := feishuMap(hv)
		if k > 0 {
			md.WriteString("\n")
		}
		fmt.Fprintf(&md, "**%d. %s**", k+1, feishuLinkTitle(feishuStr(h["title"]), feishuStr(h["url"])))
		if v := feishuStr(h["brief"]); v != "" {
			md.WriteString("\n简要：" + v)
		}
		if v := feishuStr(h["impact"]); v != "" {
			md.WriteString("\n影响：" + v)
		}
		if v := feishuStr(h["advice"]); v != "" {
			md.WriteString("\n建议：" + v)
		}
	}
	title := fmt.Sprintf("%s %s · %d 条%s", meta.emoji, name, len(items), partSuffix)
	return feishuCard(meta.tpl, title, []interface{}{feishuDiv(md.String())})
}

const feishuCardMaxBytes = 24000

func chunkFeishuSection(name string, items []interface{}) [][]interface{} {
	var chunks [][]interface{}
	var cur []interface{}
	for _, it := range items {
		trial := append(append([]interface{}{}, cur...), it)
		raw, _ := json.Marshal(buildFeishuSectionCard(name, trial, ""))
		if len(cur) > 0 && len(raw) > feishuCardMaxBytes {
			chunks = append(chunks, cur)
			cur = []interface{}{it}
		} else {
			cur = trial
		}
	}
	if len(cur) > 0 {
		chunks = append(chunks, cur)
	}
	return chunks
}

// PushITDailyToFeishu 日报到达后异步调用；未开启或未配置时直接跳过。
func PushITDailyToFeishu(payload map[string]interface{}) {
	cfg := loadFeishuConfig()
	if !cfg.Enabled || cfg.AppID == "" || cfg.AppSecret == "" || cfg.ReceiveID == "" {
		return
	}
	count := 0
	if f, ok := payload["count"].(float64); ok {
		count = int(f)
	}
	sections := feishuList(payload["sections"])
	var cards []map[string]interface{}
	if count == 0 || len(sections) == 0 {
		cards = append(cards, buildFeishuOverviewCard(map[string]interface{}{
			"reportDate": payload["reportDate"], "count": float64(0),
			"sections": []interface{}{}, "trend": "", "bugs": []interface{}{},
		}))
	} else {
		cards = append(cards, buildFeishuOverviewCard(payload))
		for _, sv := range sections {
			sec := feishuMap(sv)
			name := feishuStr(sec["name"])
			chunks := chunkFeishuSection(name, feishuList(sec["items"]))
			for ci, chunk := range chunks {
				suffix := ""
				if len(chunks) > 1 {
					suffix = fmt.Sprintf("（%d/%d）", ci+1, len(chunks))
				}
				cards = append(cards, buildFeishuSectionCard(name, chunk, suffix))
			}
		}
	}
	if err := feishuSendCards(cfg, cards); err != nil {
		log.Printf("飞书日报推送失败: %v", err)
		return
	}
	log.Printf("飞书日报推送成功: %d 张卡片", len(cards))
}

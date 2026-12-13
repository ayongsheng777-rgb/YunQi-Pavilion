# IT&AI 日报（n8n）

云栖阁「IT&AI 日报」组件的数据由 n8n 生成，云栖阁后端只负责接收和展示：

- 接收：`POST /openapi/v1/itdaily/push`（OpenAPI Token 鉴权），落盘 `data/yunqi/it_daily.json`
- 展示：`GET /api/itdaily/latest`（登录后），前端组件读取

## 组成

n8n 与新闻数据库和云栖阁跑在同一个 compose 项目里，附加服务见
[`docker-compose.itdaily.yml`](docker-compose.itdaily.yml)（占位符需替换为本机实际值）。

两条工作流（导出文件在本目录，密钥已脱敏，导入后需重新填）：

| 文件 | 作用 | 触发 |
| --- | --- | --- |
| `workflow-01-news-collect.json` | 抓 RSS 新闻入库（hw-postgres 的 hardware_news 表） | 每天北京时间 00:00 / 12:00 |
| `workflow-02-it-daily.json` | 读近 24 小时新闻渲染日报，推云栖阁 + 飞书卡片 | 每天北京时间 19:00 |

导入前需在 n8n 里建好两个凭据并在节点上重新选择：

- Postgres 凭据（hw-postgres，库 hardware_ai）
- 飞书应用凭据（httpCustomAuth，获取 tenant_access_token 用）

工作流文件里需替换的占位符：

- `Bearer <YUNQI_API_TOKEN>`：云栖阁 OpenAPI Token（`data/yunqi/api_token.txt`）
- `ou_<FEISHU_RECEIVE_OPEN_ID>`：飞书接收人 open_id（在「飞书推送日报」代码节点里）

## 节点顺序（重要）

Workflow-02 的顺序是：解析日报 → 推云栖阁 → 获取飞书 Token → 飞书推送日报，
且飞书两个节点设为「失败继续」。这样飞书接口出问题时，云栖阁照样能收到日报。

## 网络要求

- n8n 容器出站走 sing-box 代理（compose 里已配 HTTP(S)_PROXY 环境变量），
  本地与容器间流量在 NO_PROXY 里直连；不要把 `open.feishu.cn` 放进 NO_PROXY。
- sing-box 路由需加一条规则让飞书域名走代理出口，否则会被 geosite-cn 规则
  送回直连（直连路由曾挂死，导致日报连续两天没推到云栖阁，2026-12-13 修复）：

```json
{ "domain_suffix": ["feishu.cn", "larksuite.com"], "outbound": "proxy" }
```

  这条规则要放在 geosite-cn / geoip-cn 直连规则之前。

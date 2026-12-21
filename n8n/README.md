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
| `workflow-02-it-daily.json` | 读近 24 小时新闻渲染日报，推云栖阁（飞书卡片由云栖阁直推，见下） | 每天北京时间 19:00 |

导入前需在 n8n 里建好凭据并在节点上重新选择：

- Postgres 凭据（hw-postgres，库 hardware_ai）

飞书推送不在工作流里：日报到达云栖阁后，由云栖阁按设置页「飞书机器人配置」
（App ID / App Secret / 接收人 open_id 或会话 ID）直接推卡片，换机器人改设置即可。

工作流文件里需替换的占位符：

- `Bearer <YUNQI_API_TOKEN>`：云栖阁 OpenAPI Token（`data/yunqi/api_token.txt`）

## 节点顺序（重要）

Workflow-02 的顺序是：解析日报 → 推云栖阁。飞书推送由云栖阁在收到日报后
异步完成，飞书接口出问题不影响云栖阁收到日报。

## 网络要求

- n8n 容器出站走 sing-box 代理（compose 里已配 HTTP(S)_PROXY 环境变量），
  本地与容器间流量在 NO_PROXY 里直连；不要把 `open.feishu.cn` 放进 NO_PROXY。
- 代理地址写 `host.docker.internal`（compose 里给容器加
  `extra_hosts: ["host.docker.internal:host-gateway"]`），不要写宿主机的
  局域网 IP：容器内 `127.0.0.1` 是容器自己，局域网 IP 一变（换网卡、
  重启后地址变化）代理链路就断。2026-12-18 至 12-20 飞书卡片连推三天
  失败，根因就是云栖阁里存的代理地址是已失效的旧局域网 IP；同理云栖阁
  后端（飞书直推、AI、VPS 监控）与音乐引擎的代理地址也统一写
  `host.docker.internal`（2026-12-21 已全部切换并实测飞书测试卡成功）。
- sing-box 路由需加一条规则让飞书域名走代理出口，否则会被 geosite-cn 规则
  送回直连（直连路由曾挂死，导致日报连续两天没推到云栖阁，2026-12-13 修复）：

```json
{ "domain_suffix": ["feishu.cn", "larksuite.com"], "outbound": "proxy" }
```

  这条规则要放在 geosite-cn / geoip-cn 直连规则之前。

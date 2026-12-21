# 云栖阁 YunQi Pavilion

一个放在自己家里的**个人导航主页**：打开浏览器就能看到自己收藏的网站，还能管签到、听歌、看热榜、问 AI、让 AI 助手帮你操作书签。

> 本项目基于 [FlatNas](https://github.com/Garry-QD/FlatNas) 二次开发，原项目 LICENSE（AGPL）完整保留在 `LICENSE` 文件中。另融合了 sun-panel 定制版的 AI、MCP 与插件收藏接口能力，音乐播放器基于 LX Music 的音源脚本机制（音源脚本由用户自行导入）。

## 能做什么（大白话版）

| 功能 | 一句话说明 |
|---|---|
| 网址导航 | 把常用网站做成图标放在首页，点一下就打开 |
| 图标库 | 内置 5 万多个图标（集成 IconStation 等多个图标源）；编辑书签时点"智能匹配"会自动配图标（先用网站自己的图标，拿不到就按名称/域名规则从图标库里配，纯代码运行不用 AI），也可以点"图标库"自己搜、自己选 |
| IT&AI 日报 | 首页小组件显示每天的 IT/AI 新闻日报（由 n8n 工作流采集生成，见 `n8n/` 目录）；日报同时推送到飞书 |
| 备忘录 | 首页小组件记多条备忘，带版本管理（切换、搜索历史版本），多设备自动同步，冲突时弹窗提醒不会互相覆盖 |
| 音乐播放 | 顶部播放器 + 点歌台：五家曲库一起搜、合并去重；歌曲下载到 NAS 后播放，**只播已下载到 NAS 的歌**（点没下过的歌会自动先下载、下完自动播）；带音量调节、歌词显示，可开"打开网页自动播放" |
| 热榜与新闻小组件 | 微博、B站、IT之家、Hacker News 等热榜聚合显示，RSS 订阅（如阮一峰博客）也能放首页 |
| 网站签到提醒 | 把每天要签到的网站（如论坛、云服务）登记进来；首页小组件和顶栏铃铛会显示"今天签了几个、还剩几个"；从导航点开过才算签到，签到状态每天自动清零 |
| AI 小助手 | 右下角悬浮按钮，点开就能中文聊天，还能让它帮你找书签 |
| Chrome 插件收藏 | 浏览器插件点一下，就能把当前网页存进云栖阁的书签（服务端接口已就绪） |
| MCP（给 AI 助手用） | 把书签、签到、AI 问答开放成标准接口，Claude、Cursor 这类 AI 工具连上就能直接操作（共 12 个工具） |
| 登录二次验证 | 可选开启手机验证码（OTP）；常用设备可勾选"30 天内免验证"，换设备才需要验证码 |
| 保存防空与自动备份 | 整包保存时若新数据比旧数据少得离谱会被拦下，防止页面异常把收藏冲掉；分组/小组件结构变化时自动留一份带时间的备份（保留最近 10 份） |
| 壁纸自动更换 | 可开每日自动换壁纸（电脑端、手机端分别设置）；顶栏有"存/换"两个图标按钮，一键保存当前壁纸或立刻换一张 |
| VPS 监控 | 首页小组件看自己 VPS 的 CPU、内存、硬盘、流量（对接 1Panel 接口采集） |
| 天气 | 首页小组件显示当地天气（高德天气接口，需自己填 key） |
| 端口扫描与 Lucky 导入 | 设置页"端口扫描"：扫内网主机开放端口、识别服务并一键加为书签；可对接 Lucky 把已配好的 Web 服务批量导入 |
| 图标缓存清理 | 设置页可预览并清理不再被书签引用的图标缓存文件（24 小时内的新文件自动保护） |

## 一键 Docker 部署

在装有 Docker 的机器上（比如飞牛 NAS）：

```bash
# 1. 把代码拷到机器上，进目录
cd yunqi-pavilion

# 2. 构建并启动（第一次会下载依赖，多等一会儿）
docker compose up -d --build

# 3. 看日志确认起来了
docker logs -f yunqi-pavilion
```

然后浏览器打开：**http://你的机器IP:23000**

- 首次登录账号：`admin`，密码：`admin`（进去后请马上改密码）
- 数据保存在目录下的 `./data` 文件夹，升级、重装都不会丢

常用命令：

```bash
docker compose down        # 停掉
docker compose up -d        # 启动
docker compose up -d --build  # 更新代码后重新构建
```

同项目里还有一个 `music-engine` 服务（音乐引擎，容器内 23400 端口，不对外发布），随主服务一起启动，不用单独管。IT&AI 日报的两个附加服务（n8n + 新闻数据库）是可选的，装法见 `n8n/README.md`。

## 各功能怎么用

### 音乐播放
1. 先在"设置 → 音乐"里导入音源脚本（播放地址靠音源脚本解析；脚本自己准备，导入后列表里显示可用数量）
2. 点顶部播放器或音乐小组件打开点歌台，搜索框输歌名/歌手，五家曲库一起搜、结果合并成一个列表
3. 点一首歌：**已经下载过的直接播 NAS 上的文件；没下载过的会先自动下载到 NAS，下完自动开始播**（播放只播已下载的，不在线直放）。也可以点行尾的下载按钮只下载不播
4. 下载好的歌在"歌单"页里，点任意一首从它开始连播；模式可切"只播放 / 边播边下 / 只下载"，音质可选 128k / 320k / FLAC / FLAC 24bit
5. 音量滑杆调的是播放器自己的音量（记住上次）；"打开网页自动播放"开关在"设置 → 音乐"里，开着时打开页面自动放已下载的歌（浏览器拦自动出声时，第一次点击后自动开始）

### 网站签到提醒
1. 首页点"编辑"，把**签到提醒**小组件加到页面上
2. 小组件里点"管理站点"，填上要签到的网站（名称、网址、图标、备注）
3. 以后每天从导航点开这些网站，小组件和顶栏铃铛就会变成绿色"已签到"；没点开的显示橙色"待签到"
4. 第二天 0 点自动清零，重新开始记

### AI 小助手
1. "设置 → AI 聊天模型设置"里有现成的免费预设（Requesty 免费档），填上自己的 key 就能用；也可以换成 DeepSeek 等其他 OpenAI 兼容接口
2. 点右下角悬浮按钮，中文直接问就行；它还能帮你搜本站的书签

### 图标库
1. 编辑书签时，图标那一行有"智能匹配"和"图标库"两个按钮
2. "智能匹配"：自动找图标——先试网站自己的图标，拿不到就按书签名和域名从图标库里按规则配（纯代码，不调用 AI）；候选图标点一下就用上
3. "图标库"：打开 5 万多个图标的库，输入关键词筛选，点哪个用哪个
4. 图标库也对外开放免登录接口（给其他导航站/工具调用）：
   - `GET /openapi/icons?q=关键词&limit=100&offset=0`：搜索图标，返回总数和列表（含按名取图地址）
   - `GET /openapi/icons/img?name=图标名`：按名字直接取图标图片（服务端代理取图并缓存）
   - 局域网和外网地址都能用（外网走你自己的隧道/域名）

### IT&AI 日报
1. 首页把"IT&AI 日报"小组件加到页面上，每天 19:00 后显示当天日报
2. 日报由 n8n 工作流生成（采集 RSS → 入库 → 渲染 → 推云栖阁），飞书卡片由云栖阁收到日报后直推（机器人参数在"设置 → IT&AI 日报"下方"飞书机器人配置"里填，可发测试卡验证），部署和工作流文件见 [`n8n/README.md`](n8n/README.md)
3. 不装 n8n 也不影响其他功能，日报组件只是没数据

### 登录二次验证（OTP）
1. "设置 → 登录二次验证"点"开始绑定"，用手机验证器 App（如 Google Authenticator）扫二维码
2. 输入 App 上的 6 位数字完成绑定
3. 以后登录：输完账号密码，还要再输 6 位验证码；勾选"30天内这台设备免验证"，这台电脑/手机 30 天内就不用再输了
4. "设置 → 可信设备"里可以看到哪些设备免验证，不想要了点"撤销"

### 钥匙（Token）：插件和 MCP 都用它
- 在"设置 → 插件与 AI 助手的钥匙"里查看当前 token，点"重新生成"可换新（换新后插件和 MCP 客户端也要同步更新）
- 服务端文件位置：`./data/yunqi/api_token.txt`（只有本机能看）

## 浏览器助手插件

推荐使用原 FlatNas 项目的浏览器助手插件（flatnas-helper，功能比自带的收藏插件更完善），在云栖阁「设置 → 开放中心」里点「下载浏览器助手」获取。

云栖阁自带的插件包为优化版 3.4（基于上游 FlatNas 专用助手 3.3）：上游版解除 iframe 限制的规则未限定发起方，会对所有网站的内嵌框改响应头，导致 Cloudflare 人机验证框弹不出来；3.4 版只在配置的 NAS 地址作为发起方时才解除限制，并永不修改 Cloudflare 认证框（challenges.cloudflare.com）的响应头。装了旧版的机器请更新到 3.4。

### 插件用的服务端接口（给二次开发看）

插件用 token 鉴权：请求头 `Authorization: Bearer <token>`，或地址后面加 `?token=<token>`。

| 接口 | 说明 |
|---|---|
| `POST /openapi/v1/bookmark/create` | 收藏网址。参数：`title`（标题，必填）、`url`（网址，必填）、`description`（描述）、`category`（分类名，必填；不存在会自动建） |
| `GET /openapi/v1/categories` | 取全部分类列表 |
| `GET /openapi/v1/version` | 取服务端版本，确认连通性 |

收藏成功返回 `{"success":true,"id":"..."}`；缺必填项返回中文错误，如 `{"error":"标题不能为空"}`。

## MCP 接入说明（给 AI 助手用）

- 地址：`POST http://你的机器IP:23000/mcp`
- 鉴权：请求头 `Authorization: Bearer <token>`（token 见上一节"钥匙"）
- 协议：JSON-RPC 2.0（MCP Streamable HTTP），先调 `initialize`，再调 `tools/list` 看工具
- 工具（共 12 个，都有中文说明）：搜书签 `search_bookmarks`、分类列表 `list_categories`、按分类列书签 `list_bookmarks`、取书签详情 `get_bookmark`、新建书签 `create_bookmark`、改书签 `update_bookmark`、删书签 `delete_bookmark`、签到站点 `checkin_sites`、今日签到状态 `checkin_today_status`、标记签到 `checkin_mark_done`、AI 问答 `ai_ask`、系统状态 `system_status`

在 Claude / Cursor 里配 MCP 时，URL 填上面地址，Header 加上 Authorization 即可。

## 当前版本状态（2026-12-21）

- 代理地址统一改 `host.docker.internal`：云栖阁、音乐引擎、n8n 三个容器加 `extra_hosts: host-gateway`，飞书直推/AI/VPS 监控/音乐/n8n 的代理地址不再写宿主机局域网 IP。起因是宿主机地址变化后旧 IP 失效，飞书卡片连推三天失败（日报本身三期都正常到达）；切换后飞书测试卡实测成功（2026-12-21）
- 浏览器助手优化版 3.4 远程电脑实测通过，源码入仓 `browser-helper/`（图标二进制未入库，云栖阁下载包为完整 3.4）；设置页下载已换 3.4（2026-12-17）
- 飞书机器人配置进设置页：日报到达云栖阁后由后端直推卡片（`backend/yunqi/feishu.go`，配置 `data/yunqi/feishu.json`），接收人支持 open_id（ou_）与会话 ID（oc_）自动识别；n8n 工作流不再带飞书节点（2026-12-13）

- 上游 FlatNas v2.0.0 挑件升级：移植端口扫描、Lucky 导入、图标缓存清理、图标发现（智能匹配新增一路网站图标抓取）；按需求**移除 Docker 网页控制**（后端接口、前端组件与设置、部署的 docker.sock 挂载全删，仓库内旧 docker.go/DockerWidget.vue 文件已无引用、待手动删除）（2026-12-13）
- IT&AI 日报修复并同步仓库：工作流改先推云栖阁、飞书失败继续，n8n 容器配代理、飞书域名走代理出口；工作流导出与部署配置进 `n8n/` 目录（2026-12-13）
- 图标库集成完成：5 万多个图标（IconStation 五个图标源 + 原有图标源合并去重），编辑书签新增"图标库"入口可搜索选取；智能匹配增强为纯代码规则匹配（缩写子序列、中文二字词组重叠等）；图标库对外开放免登录接口 `/openapi/icons` 与按名取图 `/openapi/icons/img`，内外网均可调用（2026-12-03）
- 书签整理：22 个分类收成 17 个、358 条一条没删；虚拟卡/AI 会员算力类单独建"卷码商城"分类；全部书签图标补齐（2026-12-03）
- 音乐播放改为**只播 NAS 已下载歌曲**：在线歌点播时先自动下载到 NAS、下完再放本地文件（2026-12-03）
- 音乐下载/播放机制优化：每个音源脚本取址加 25 秒上限、失败自动换脚本/降音质/换平台重试；播放器新增音量调节与"打开网页自动播放"开关；顶栏播放器、歌词与搜索框布局修复（2026-12-02）
- 保存防空与自动备份上线：异常整包保存被拦、结构变化自动备份、保存日志带来源 IP 与数量（2026-12-02）
- 新闻板块去重：Hacker News 并入热榜小组件，重复的 RSS 板块已移除（2026-12-02）

## 还需要你做的事

1. **配 AI 的 key**：在"设置 → AI 聊天模型设置"选免费预设或填自己的 key，AI 聊天才能用
2. **导入音源脚本**：音乐播放要靠自己导入的音源脚本解析播放地址，没导入时搜得到歌但下不了、播不了
3. 首次登录后**把 admin 密码改掉**；重要数据建议定期备份 `./data` 目录
4. 想要 IT&AI 日报的，按 `n8n/README.md` 把附加服务和两条工作流装上

---

## 开发者备注

- Go module 名仍为 `flatnasgo-backend`（沿用 FlatNas，避免改名风险）；新增后端代码在 `backend/yunqi/`（checkin.go / openapi.go / mcp.go / ai.go / otp.go / music.go / itdaily.go / vps.go / yunqi.go），路由在 `backend/main.go` 注册
- 图标库后端在 `backend/handlers/icons.go`：多图标源合并去重（24 小时缓存）、公开接口 `GET /openapi/icons`（搜索分页）与 `GET /openapi/icons/img`（按名取图、代理取图加磁盘缓存）；前端智能匹配规则在 `frontend/src/composables/useSmartIconMatch.ts`，图标库入口在 `frontend/src/components/EditModal.vue`
- IT&AI 日报：后端 `backend/yunqi/itdaily.go` 只接收（`POST /openapi/v1/itdaily/push`）和展示（`GET /api/itdaily/latest`），生成靠 `n8n/` 目录里的两条工作流 + hw-postgres；飞书直推在 `backend/yunqi/feishu.go`（配置 `data/yunqi/feishu.json`，接口 `/api/itdaily/feishu-config` 与 `/test`）；节点顺序与网络要求见 `n8n/README.md`。容器访问宿主机上的代理统一用 `host.docker.internal`（compose `extra_hosts: host-gateway`），不要写局域网 IP
- 云栖阁数据文件：`server/data/yunqi/`（checkin.json、checkin_records.json、devices.json、otp.json、ai.json、api_token.txt）；主数据整包保存走 `backend/handlers/data.go`（含防空与自动备份逻辑）
- 音乐引擎在 `music-engine/`（Node 服务，LX 音源脚本运行环境）；前端播放器状态在 `frontend/src/stores/musicPlayer.ts`，点歌台在 `frontend/src/components/MusicPanel.vue`
- 接口总表见后端报告；前端构建用 `npm run build-only`（vite），`npm run build` 里的 type-check 在基线即有 1 处既有报错（`src/stores/save.ts:254`），与本次改动无关
- 后端验证：`cd backend && go build ./... && go vet ./...` 零报错

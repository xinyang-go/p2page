# P2Page — 内网应用 WebRTC P2P 反向代理

P2Page 把运行在内网的应用通过 **WebRTC DataChannel 点对点** 暴露到公网浏览器：

- **server（公网）**：Material 风格管理后台、邀请码注册、用户/客户端/应用管理、STUN/TURN 配置、WebRTC 信令交换与轻量引导页。**不转发任何上游应用数据**。
- **client（内网）**：只需公网 server 地址和随机接入 Token 即可运行。主动连接 server 建立信令长连接，收到浏览器会话后与浏览器建立 WebRTC 直连（或经 TURN 转发），把 HTTP/HTTPS/WebSocket 请求代理到内网上游应用。
- **browser bootstrap**：通过 Service Worker 拦截 iframe 中的应用请求，复用页面里的 WebRTC DataChannel 多路复用传输；可移动悬浮球实时显示 `断开 / 直连 / 转发` 状态、延迟与流量。

> 文档中的 `example.com`、`p2page.test`、`p2p_xxx`、`<appname>` 等均为占位符。请替换为你自己的域名、Token 和应用名。仓库不包含任何特定部署环境的配置或凭据。

```
┌──────────┐   1. 加载 bootstrap 页面 / 静态资源（仅元数据）
│ Browser  │ ───────────────────────────────────────────────► ┌──────────┐
│          │   2. WebSocket 信令（SDP / ICE / Ticket）         │  server  │
│ iframe + │ ◄──────────────────────────────────────────────► │ (公网)   │
│ SW+页面  │                                                   └────┬─────┘
│          │   3. 信令长连接（仅 SDP / ICE）                         │
│          │        ┌───────────────────────────────────────────────┘
│          │        ▼
│          │   ┌──────────┐   4. WebRTC DataChannel（应用数据，P2P/TURN）
│          │◄─►│  client  │◄──────────────────────────────────────┐
└──────────┘   │ (内网)   │                                       │
               └────┬─────┘                                       │
                    │ HTTP / WebSocket                             │
                    ▼                                              │
               ┌──────────┐                                       │
               │ 上游应用 │                            应用数据不经 server
               └──────────┘
```

## 功能特性

- 应用外部 URL：`https://<appname>-<username>.<domain>`；`appname` 与 `username` 只能由字母和数字组成（1–32 位），显示名不受限制。
- 应用公开/私有：公开应用任何人可访问；私有应用必须登录 P2Page 账号（Cookie 作用域为整个主域，支持登录后跳回原地址）。
- 邀请码注册制：管理员创建/撤销/删除邀请码（可设置最大使用次数与有效期）。
- 管理员用户管理：角色调整、停用/启用（立即踢下线并断开客户端）、重置密码、删除账号；系统始终保留至少一个可用管理员，且不能误操作当前登录管理员。
- 客户端管理：随机 Token 仅创建/轮换时显示一次（数据库仅保存 SHA-256），可重命名、停用、轮换、删除；实时在线状态、最近上线时间/IP。
- 应用管理：所属客户端、上游 URL、应用名、显示名、公开/私有、独立 STUN/TURN 配置；全局默认 STUN/TURN 可在管理员设置中修改。
- 数据传输：单 WebRTC DataChannel 上多路复用 HTTP 流与 WebSocket；应用层逐流信用流控、SCTP 背压、大消息分片（HTTP 48 KiB、WebSocket 32 KiB）。
- 浏览体验：应用占满整个视口；支持 SPA 路由地址同步、相对/绝对路径、重定向、Cookie（含 HttpOnly / 删除 / `document.cookie` 模拟）、文件上传下载（含 `<a download>` 下载）、Range、SSE 流式响应、WebSocket 文本/二进制、多标签页并发、断线自动重连。
- 顶层窗口语义兼容：应用根文档中的 `window.parent` 指向自身、`window.frameElement` 为 `null`，兼容假定自己运行在顶层窗口的 Web 应用（例如 qBittorrent WebUI）。
- 标签页图标会同步为已连接应用自身的 favicon；应用动态修改 favicon 时自动更新。
- 悬浮球可拖动，显示连接状态、延迟与流量，可刷新应用或重新连接。
- 安全性：Argon2id 密码哈希、HttpOnly/Secure/SameSite 会话 Cookie、请求头 + Origin 双重 CSRF 防护、登录/注册/会话限流、Token 仅存哈希、一次性信令 Ticket、可恢复会话 Token、严格的 host/Origin 校验和 CSP。
- 单二进制部署：`p2page-server` 内嵌全部前端与引导资源；SQLite（纯 Go 驱动）持久化，无需额外依赖。

## 目录结构

```
cmd/p2page-server       公网 server 入口
cmd/p2page-client       内网 client 入口
internal/protocol       数据通道二进制帧协议、ICE 配置校验
internal/auth           Argon2id / bcrypt、Token、邀请码与输入校验
internal/store          SQLite 数据层（用户/邀请码/客户端/应用/会话/设置）
internal/server         HTTP 路由、API、信令 Hub、应用域名分发、WebSocket
internal/web            内嵌后台页面、引导页、Service Worker 与 runtime
internal/client         信令重连、WebRTC 会话、HTTP 流代理、WebSocket 代理
Dockerfile              多阶段构建（server / client 两个镜像目标）
.github/workflows/ci.yml  GitHub Actions：测试并构建/推送 GHCR 镜像
deploy/                 systemd unit、环境变量、Docker Compose 与 Cloudflare Tunnel 示例
test/e2e/upstream       浏览器端到端测试使用的本地上游应用
```

## 快速开始（本地开发）

要求 Go 1.24+。构建 server/client 不需要 Node.js。

```bash
make build          # 生成 bin/p2page-server、bin/p2page-client
make test           # 运行 Go 测试
```

### 1. 启动 server

本地可以用保留测试域名 `p2page.test`：

```bash
P2PAGE_ADMIN_PASSWORD='ChangeMe123!' \
./bin/p2page-server \
  -listen 127.0.0.1:18000 \
  -domain p2page.test \
  -public-scheme http \
  -public-port 18000 \
  -data-dir ./data
```

浏览器需要将 `p2page.test` 和 `*.p2page.test` 解析到本机。例如使用 Chromium：

```bash
chromium \
  --host-resolver-rules="MAP p2page.test 127.0.0.1, MAP *.p2page.test 127.0.0.1" \
  --unsafely-treat-insecure-origin-as-secure=http://p2page.test:18000 \
  http://p2page.test:18000
```

> 应用子域首次访问时也需要加入浏览器的安全上下文列表，例如
> `http://nas-alice.p2page.test:18000`。生产环境使用 HTTPS 时不需要此设置。

登录后台（首次启动会使用 `P2PAGE_ADMIN_PASSWORD` 创建管理员；如果未设置，会在日志中打印一次随机密码）：

1. 「内网客户端」→ 添加客户端 → 复制 Token。
2. 在内网机器运行：

   ```bash
   ./bin/p2page-client \
     --server http://127.0.0.1:18000 \
     --token p2p_xxx
   ```

3. 「上游应用」→ 添加应用 → 选择客户端、填写上游地址（例如 `http://192.168.1.10:8080`）、应用名和访问权限。
4. 打开生成的外部 URL（例如 `http://nas-alice.p2page.test:18000`），等待悬浮球变为「直连」或「转发」。

### 2. 本地测试上游应用

仓库自带一个功能丰富的测试上游，便于验证代理行为：

```bash
cd test/e2e/upstream
go run . -addr 127.0.0.1:18099
```

将应用的上游地址配置为 `http://127.0.0.1:18099`，即可测试 HTML/CSS/JS、fetch、Cookie、重定向、SSE、Range、文件上传下载和 WebSocket。

## 生产部署（Cloudflare Tunnel + systemd）

以下步骤以 `example.com` 为例。你需要拥有该域名，并能够创建 Cloudflare Tunnel 和通配符 DNS 记录。

### 1. 安装二进制与运行用户

```bash
make build
sudo useradd --system --home-dir /var/lib/p2page --shell /usr/sbin/nologin p2page 2>/dev/null || true
sudo install -d -o p2page -g p2page -m 0750 /var/lib/p2page
sudo install -d -m 0755 /etc/p2page
sudo install -m 0755 bin/p2page-server /usr/local/bin/p2page-server
sudo install -m 0755 bin/p2page-client /usr/local/bin/p2page-client
sudo install -m 0644 deploy/p2page-server.service /etc/systemd/system/p2page-server.service
```

### 2. 配置 server

```bash
sudo tee /etc/p2page/server.env >/dev/null <<'EOF'
P2PAGE_LISTEN=127.0.0.1:8000
P2PAGE_DOMAIN=example.com
P2PAGE_PUBLIC_SCHEME=https
P2PAGE_DATA_DIR=/var/lib/p2page
P2PAGE_LOG_LEVEL=info
P2PAGE_ADMIN_USERNAME=admin
# 只在首次启动（数据库无用户）时使用；初始化后可从环境文件删除
P2PAGE_ADMIN_PASSWORD=<随机强密码>
P2PAGE_ADMIN_DISPLAY_NAME=Administrator
EOF
sudo chown root:p2page /etc/p2page/server.env
sudo chmod 0640 /etc/p2page/server.env
sudo systemctl daemon-reload
sudo systemctl enable --now p2page-server
sudo journalctl -u p2page-server -f
```

数据库位于 `/var/lib/p2page/p2page.db`（SQLite，WAL 模式），请纳入备份。

### 3. 配置 Cloudflare Tunnel

`deploy/cloudflared.example.yml` 提供了 ingress 示例。关键点是把主域和通配符子域都转发到 P2Page：

```yaml
tunnel: <tunnel-id>
credentials-file: /etc/cloudflared/<tunnel-id>.json

ingress:
  - hostname: "*.example.com"
    service: http://localhost:8000
  - hostname: example.com
    service: http://localhost:8000
  - service: http_status:404
```

同时为 `example.com` 和 `*.example.com` 创建到该 Tunnel 的 DNS 记录（例如 `cloudflared tunnel route dns <tunnel-id> "*.example.com"`）。启动 cloudflared 后：

- `https://example.com` 是 P2Page 管理后台。
- `https://<appname>-<username>.example.com` 是对应用户应用的公网地址。
- 应用数据只经过浏览器 ↔ 内网客户端的 WebRTC 通道，不经过 cloudflared。

### 4. 运行内网客户端

客户端只需要 server 地址与 Token：

```bash
p2page-client --server https://example.com --token p2p_xxx
```

也支持环境变量 `P2PAGE_SERVER` / `P2PAGE_TOKEN`。生产环境可参考 `deploy/p2page-client.service.example` 配置 systemd 常驻：

```bash
sudo install -d -m 0755 /etc/p2page
sudo cp deploy/client.env.example /etc/p2page/client.env
sudo chown root:p2page /etc/p2page/client.env
sudo chmod 0640 /etc/p2page/client.env
# 编辑 /etc/p2page/client.env，填写 P2PAGE_SERVER 和 P2PAGE_TOKEN
sudo install -m 0644 deploy/p2page-client.service.example /etc/systemd/system/p2page-client.service
sudo systemctl daemon-reload
sudo systemctl enable --now p2page-client
```

客户端特性：

- 信令断线指数退避自动重连；信令短暂中断不会断开已建立的 P2P 会话。
- 多应用、多浏览器标签页并发会话。
- HTTP/HTTPS 上游默认校验 TLS 证书；访问自签证书内网应用时可设置 `P2PAGE_CLIENT_INSECURE_UPSTREAM=1`（仅建议内网可信环境使用）。
- 客户端不会在本地开放任何监听端口，所有连接均为出站连接。

### 5. STUN / TURN

- 未配置时默认使用 `stun:stun.cloudflare.com:3478` 与 `stun:stun.l.google.com:19302`。
- 管理员可在「STUN / TURN 默认」中修改全局默认配置；每个应用编辑弹窗中也可开启「自定义 STUN / TURN」独立覆盖。
- STUN 地址格式：`stun:host:port` / `stuns:host:port`。
- TURN 地址格式：`turn:host:port?transport=udp`、`turn:host:port?transport=tcp`、`turns:host:port`，必须填写用户名和凭据。
- 双方都无法直连时流量经 TURN 转发，带宽受 TURN 服务器限制，但不经过 P2Page server；悬浮球会显示「转发」。

## Docker 部署

仓库提供多阶段 `Dockerfile`，包含 `server` 与 `client` 两个构建目标，均以非 root 用户运行。GitHub Actions 会在主分支和标签推送时构建多架构镜像（`linux/amd64`、`linux/arm64`）并推送到 GHCR：

- `ghcr.io/xinyang-go/p2page-server:latest`
- `ghcr.io/xinyang-go/p2page-client:latest`

本地构建：

```bash
docker build --target server -t p2page-server .
docker build --target client -t p2page-client .
```

直接运行：

```bash
# 公网 server（容器内默认监听 0.0.0.0:8000，数据目录 /var/lib/p2page）
docker run -d --name p2page-server --restart unless-stopped \
  -p 127.0.0.1:8000:8000 \
  -v p2page-data:/var/lib/p2page \
  -e P2PAGE_DOMAIN=example.com \
  -e P2PAGE_ADMIN_PASSWORD='ChangeMe123!' \
  ghcr.io/xinyang-go/p2page-server:latest

# 内网 client（只发起出站连接，不监听端口）
docker run -d --name p2page-client --restart unless-stopped \
  -e P2PAGE_SERVER=https://example.com \
  -e P2PAGE_TOKEN=p2p_xxx \
  ghcr.io/xinyang-go/p2page-client:latest
```

也可以参考 `deploy/docker-compose.example.yml`：

```bash
cp deploy/docker-compose.example.yml docker-compose.yml
# 按需编辑环境变量后，只启动当前机器需要的服务
docker compose up -d p2page-server
docker compose up -d p2page-client
```

> Docker 部署时容器内必须监听 `0.0.0.0:8000` 才能接收映射流量；对外建议仅绑定 `127.0.0.1:8000` 供本机 cloudflared 或其他反向代理访问，不要直接暴露到公网。

## 配置项

### p2page-server

| Flag | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `-listen` | `P2PAGE_LISTEN` | `127.0.0.1:8000` | HTTP 监听地址；生产建议仅监听回环，由 cloudflared 反代 |
| `-domain` | `P2PAGE_DOMAIN` | **必填** | 主域名，例如 `example.com`；应用域名为 `<appname>-<username>.<domain>` |
| `-public-scheme` | `P2PAGE_PUBLIC_SCHEME` | `https` | 外部 URL 与 Cookie Secure 判定使用的协议 |
| `-public-port` | `P2PAGE_PUBLIC_PORT` | 空 | 非默认端口时生成的公网 URL 端口（本地开发用） |
| `-data-dir` | `P2PAGE_DATA_DIR` | `./data` | SQLite 数据目录 |
| `-admin-username` | `P2PAGE_ADMIN_USERNAME` | `admin` | 初始管理员用户名（仅空库首次启动创建） |
| `-admin-password` | `P2PAGE_ADMIN_PASSWORD` | 空 | 初始管理员密码；为空时随机生成并只在日志打印一次 |
| `-admin-display-name` | `P2PAGE_ADMIN_DISPLAY_NAME` | `Administrator` | 初始管理员显示名 |
| `-log-level` | `P2PAGE_LOG_LEVEL` | `info` | `debug` / `info` / `warn` / `error` |
| | `P2PAGE_BUILTIN_ICE` | 内置 STUN | 覆盖内置默认 ICE 配置的 JSON 数组 |

### p2page-client

| Flag | 环境变量 | 说明 |
| --- | --- | --- |
| `-server` | `P2PAGE_SERVER` | 公网 server URL，例如 `https://example.com` |
| `-token` | `P2PAGE_TOKEN` | 后台创建的客户端接入 Token |
| `-log-level` | `P2PAGE_LOG_LEVEL` | 日志级别 |
| | `P2PAGE_CLIENT_INSECURE_SERVER` | `1/true` 时跳过 server TLS 校验（仅测试/自签环境） |
| | `P2PAGE_CLIENT_INSECURE_UPSTREAM` | `1/true` 时跳过上游 HTTPS 证书校验 |

## 工作原理

1. 浏览器访问应用域名，server 校验应用是否存在、是否私有（私有应用需要登录 Cookie，否则 302 到 `/login?next=...`），返回轻量引导页。
2. 引导页注册 Service Worker（scope `/`），调用 `/_p2page/api/session` 获取一次性信令 Ticket、恢复 Token、ICE 配置。
3. 引导页与 server 建立 WebSocket 信令连接；server 通知目标客户端 `session_start`；浏览器创建 `RTCPeerConnection` 与 `p2page` DataChannel，经 server 交换 SDP/ICE（仅信令，不含应用数据）。
4. DataChannel 打开后，引导页把 iframe 指向当前应用路径（带临时 `__p2page_bridge` 参数，SW 转发前移除）。Service Worker 拦截 iframe 的所有 HTTP(S) 请求（顶层导航直接放行到 server），通过 MessageChannel 交给页面的隧道对象，经 DataChannel 多路复用发给客户端。
5. 客户端按会话内的上游配置发起请求，逐流传递请求体、响应头、响应体与流控窗口；上游连接断开、取消或浏览器取消请求时及时清理。
6. 注入到代理 HTML 文档头部的 `runtime.js` 负责模拟 `document.cookie`、同步 `Set-Cookie`、把同源 WebSocket 重写为 DataChannel 隧道、同步 SPA 地址栏和标签页 favicon；SW 对 HTML/JS/CSS/JSON 中的上游绝对地址改写为公网地址，剥离会阻碍代理运行的 CSP/X-Frame-Options 等响应头。
7. 悬浮球读取 `RTCPeerConnection.getStats()` 的已选候选对：候选类型包含 `relay` 时显示「转发」，否则显示「直连」；断开时自动重建会话并重连。

### 数据通道协议摘要

每条 DataChannel 消息为 `[1 字节类型][4 字节大端流 ID][负载]`：

- `OPEN`（JSON 请求元数据）、`REQ_DATA/REQ_END/REQ_ABORT`、`RESP_HEAD(JSON)/RESP_DATA/RESP_END/RESP_ABORT`
- `REQ_WINDOW/RESP_WINDOW`（4 字节字节信用额度）、`CANCEL`
- `WS_OPEN/WS_OPENED/WS_DATA_TEXT/WS_DATA_BIN/WS_CLOSE/WS_ERROR`；WS 数据帧首字节为分片标志（bit0 = 后续还有分片）
- `PING/PONG`

单条消息上限约 64 KiB（SCTP 默认限制）：HTTP 数据按 48 KiB 分帧，WebSocket 消息按 32 KiB 分片重组；响应头元数据 JSON 限制为 60 KiB。

## 安全说明

- 所有应用数据只经过浏览器 ↔ 内网客户端的 WebRTC（DTLS/SCTP 加密）通道；server 只处理登录/管理 API、静态资源、信令（SDP/ICE）和一次性 Ticket。TURN 场景下数据经过 TURN 服务器，但同样不经过 P2Page server。
- 公开应用允许匿名访问；私有应用要求有效的 P2Page 登录会话。任何已登录且未停用的账号都可以访问私有应用（按“必须登录 server 账号”实现）。
- 密码支持 Argon2id 与 bcrypt 哈希格式；客户端 Token 仅存 SHA-256 摘要；登录会话 Cookie 为 `HttpOnly + SameSite=Lax + Secure(HTTPS)` 并跨子域共享；所有修改类 API 要求自定义请求头并校验 Origin/Sec-Fetch-Site。
- 生产部署建议 server 只监听 `127.0.0.1:8000`，由 cloudflared 暴露；`CF-Connecting-IP` 仅在连接来自回环地址时用于限流/审计。
- 引导页会得到上游应用的**源站 origin**（协议+主机+端口，不含完整路径）用于改写绝对 URL，这是浏览器端代理重写的固有限制；如内网主机名敏感，请在应用侧知悉这一点。
- 由于应用页面通过公网应用域名提供，SW 会剥离上游响应的 CSP、X-Frame-Options、HSTS 等会阻止代理/注入脚本的安全头；Cookie 的 Domain 属性被映射到应用独立子域（各应用天然隔离）。
- 浏览器会缓存 Service Worker 与引导资源。升级后如果页面仍显示旧版本，可先普通刷新一次；仍异常时清理该应用子域的站点数据后重试。

## 已知限制

- 需要现代浏览器支持 Service Worker + WebRTC；首次访问需要 HTTPS（或 localhost）安全上下文。
- Web Worker 内直接创建的 `WebSocket` 不会被页面脚本替换（DOM 主线程的 WebSocket 已完整隧道化）；Service Worker 无法拦截 WebSocket，因此通过 runtime 重写实现。
- 上游强制返回非 `identity` 压缩编码的 HTML 页面会跳过 runtime 注入（HTTP 代理仍可用，但 Cookie 模拟/WebSocket 重写不可用）；P2Page 请求上游时会显式要求 `Accept-Encoding: identity`。
- 非 UTF-8 编码的 HTML 页面进行脚本注入/地址改写可能出现编码问题（现代 UTF-8 应用不受影响）；超大 HTML (>32 MiB) 或文本 (>16 MiB) 响应会退化为直接流式透传而不改写。
- 浏览器后退/前进只作用于顶层引导页（应用内部导航通过 `replaceState` 同步地址栏）；应用内部链接仍可在 iframe 内正常导航。
- 受浏览器限制 `window.top` 无法被重写，仍指向引导页；依赖 `window.top !== window` 做 iframe 检测或强制跳出框架的应用可能仍不兼容。
- TURN 中继带宽受 TURN 服务器限制；直连质量取决于双方 NAT 类型与 STUN 可达性。

## 测试

```bash
make test          # 单元/集成测试
go test -race ./... # 竞态检测
go vet ./...
```

测试覆盖：

- 协议帧编解码、ICE 配置校验；
- Argon2id/bcrypt、Token、邀请码和输入校验；
- SQLite 用户/邀请码/客户端/应用/会话/设置；
- HTTP API、管理员权限、Host 路由、私有应用登录跳转、CSRF；
- WebSocket 信令中继、Ticket/Resume 会话和客户端踢下线；
- 客户端请求头改写、响应头/重定向处理、请求体 Content-Length、WebSocket 分片重组。

浏览器端到端验证可使用 `test/e2e/upstream` 作为上游应用，然后用 Playwright、chromedp 或其他浏览器自动化工具验证完整页面交互。

GitHub Actions（`.github/workflows/ci.yml`）会在提交和 Pull Request 时运行 `go vet ./...` 与 `go test -race ./...`，并构建 `server` / `client` 两个 Docker 镜像；推送到 `main` 或 `v*` 标签时会登录 GHCR 并推送镜像，Pull Request 仅做构建验证不推送。

## 许可

MIT License（见 `LICENSE`）。

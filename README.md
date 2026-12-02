# StoryHub (`nas-audiobook-hub`) — NAS 一体化有声书整理、刮削与听书系统

集成 **整书目录自动防抖入库 + 中文集数智能清洗排序 + 多源中文刮削 + Web 听书/管理后台 + 自有客户端 API & Audiobookshelf 兼容协议** 的单容器、纯 Go 单二进制有声书系统。

## 核心特性

1. **专为国产有声书下载场景优化（喜马拉雅 / 蜻蜓FM / 懒人听书）**
   - 自动监控 `DOWNLOAD_DIR`（支持可视化配置多目录），按**整书目录**聚合识别并支持可配置的写入防抖（`dirSettleSec`，默认 15 秒），避免下载半成品被误入库。
   - **中文集数智能清洗与自然排序**：自动剥离平台水印与冗余书名前缀，解析 `第1集`、`第十二章`、`第一百零五回`、`EP05`、`序章`/`楔子`、`番外`/`后记`、`上/中/下` 分集，彻底解决 `第2集` 排在 `第10集` 后面的问题，并按总集数动态补零重命名（如 `001 - 第1集 科学边界.mp3`）。
   - **移动 / 复制双模式**：支持 `move`（默认，归档后自动清理空目录）与 `copy`（保留下载目录源文件并记录整书指纹防止重复入库）。
2. **多源中文刮削与无损目录归档**
   - 聚合喜马拉雅公开检索、Apple Books（国区）与豆瓣图书元数据，自动补全书名、作者、演播者、年份、分类、简介与高清封面。
   - 按 `<BOOK_DIR>/<作者>/<书名>/` 归档，生成目录级 `cover.jpg` 与兼容 Audiobookshelf 的 `metadata.json`（不逐个重写上千集音频的内嵌标签，秒级完成入库）。
   - 内置防误删整书回收站（`<BOOK_DIR>/.trash`），支持一键恢复原路径或彻底清空。
3. **双协议单端口接入（Web + 自有客户端 + iOS 现成客户端）**
   - 单端口（默认 `4534`）同时提供 Web 听书/管理后台、自有客户端 REST API（`/api/v1/*`）与 **Audiobookshelf 核心兼容子集**。
   - 支持 iOS 上的 **Plappa / ShelfPlayer** 直连听书与断点同步，同时为未来自研 SwiftUI 商业化 iOS 客户端提供干净的 `/api/v1` 分段选集、跳过片头片尾配置同步与书签接口。

---

## 快速启动

### 方式一：NAS Docker Compose 部署
修改 `docker-compose.yml` 中的宿主机目录映射及 `PUID` / `PGID` / `UMASK` 后运行：
```bash
docker compose up -d --build
```

### 方式二：本地构建单二进制运行
```bash
cd web && npm install && npm run build && cd ..
CGO_ENABLED=0 go build -o bin/storyhub ./cmd/storyhub
./bin/storyhub
```
打开浏览器访问 `http://localhost:4534`，默认账号 `admin`，密码 `admin123`。

---

## 本地开发与热更新联调

### 1. 环境准备
- **Go**：`1.27.4`（纯 Go 实现，`CGO_ENABLED=0`）
- **Node.js**：`22+`
- **ffmpeg / ffprobe**（可选）：用于客户端实时转码与部分音频时长探测

### 2. 前后端联调
**终端 1：启动 Go 后端**
```bash
PORT=4534 \
DOWNLOAD_DIR=./data/downloads \
BOOK_DIR=./data/audiobooks \
DATA_DIR=./data/db \
ADMIN_USER=admin \
ADMIN_PASS=admin123 \
go run ./cmd/storyhub
```

**终端 2：启动 Vite 前端开发服务**
```bash
cd web && npm run dev
```
访问 `http://localhost:5173`，`/api`、`/login`、`/ping`、`/status` 会自动代理到 `127.0.0.1:4534`。

---

## 常用环境变量

| 变量名 | 本地默认值 | Docker 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `PUID` / `PGID` | - | `99` / `100` | Docker 容器运行进程 UID/GID |
| `UMASK` | - | `022` | 新建目录/文件权限掩码 |
| `PORT` | `4534` | `4534` | HTTP 服务监听端口 |
| `DOWNLOAD_DIR` | `./data/downloads` | `/downloads` | 默认下载监控目录 |
| `DOWNLOAD_DIRS` | - | - | 多下载监控目录（`:` 或换行分隔） |
| `TRANSFER_MODE` | `move` | `move` | `move`（移动）或 `copy`（复制保留源文件） |
| `BOOK_DIR` | `./data/audiobooks` | `/audiobooks` | 正式有声书库目录（含 `.trash` 回收站） |
| `DATA_DIR` | `./data/db` | `/data` | SQLite 数据库（`storyhub.db`）、密钥与封面缓存目录 |
| `ADMIN_USER` | `admin` | `admin` | 初始管理员用户名 |
| `ADMIN_PASS` | `admin123` | `admin123` | 初始管理员密码 |

---

## iOS 客户端直连（Plappa / ShelfPlayer）
1. 在「系统设置」确认已开启 **启用 Audiobookshelf 兼容接口**（默认开启）。
2. 打开 Plappa 或 ShelfPlayer，添加服务器地址：`http://<NAS_IP>:4534`。
3. 使用账号密码（默认 `admin` / `admin123`）登录，即可同步书架、章节与断点进度。

---

## 常用检查与验证命令

```bash
# 前端类型检查与构建
cd web && npx tsc --noEmit && npm run build && cd ..

# 后端静态检查与全量测试
go vet ./...
go test -v ./...

# 交叉编译 Linux NAS 二进制
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/storyhub-linux-amd64 ./cmd/storyhub
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o bin/storyhub-linux-arm64 ./cmd/storyhub

# 健康与协议连通性验证
curl http://localhost:4534/healthz
curl http://localhost:4534/ping
```

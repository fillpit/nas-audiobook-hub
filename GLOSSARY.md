# StoryHub 领域词表（GLOSSARY）

本文件记录 `nas-audiobook-hub` 的核心领域术语，用于统一代码命名、测试设计与架构评审。

- **Audiobook / Book（有声书）**：归档于有声书库目录中的完整作品，包含元数据、封面与有序分集列表，总时长由各分集累计得出。
- **Episode（有声书分集）**：归属于某本 `Audiobook` 的单个音频文件，具有 `index_num` 顺序、单集时长 `duration` 与全书起始偏移 `start_offset`。
- **Podcast（播客）**：通过 RSS / 链接解析订阅的音频节目，与有声书独立归档在 `PODCAST_DIR`。
- **Podcast Episode（播客单集）**：归属于某个 `Podcast` 的单个节目，支持本地归档或远端代理流播放。
- **Playback Progress（播放断点进度）**：用户针对某本 `Audiobook` 或某个 `Podcast Episode` 的播放状态，包括当前位置、倍速（`[0.5, 3.5]`）、完播标记 `isFinished` 与完播次数 `finishCount`。写入时受 2000ms 陈旧写入保护与 60s 客户端时钟偏移裁剪约束。
- **Played Episodes（分集已播记录）**：独立于有声书整体断点的分集级已播集合，记录用户实际听完或手动标记的 `Episode`，跳转播放不会自动将中间分集标记为已播。
- **Relisten（正式重听轮次）**：将有声书进度原子重置到第 1 集 0s、清空 `Played Episodes`、保留 `finishCount` 与合法倍速，并让该书重新进入在听列表的操作。
- **Playback Session（播放会话）**：ABS 等协议客户端开启的有状态播放会话，采用 24 小时滑动 TTL（`SyncSession` 续期，惰性清理），`CloseSession` 幂等关闭且严格校验归属用户。
- **Progress Event（跨设备同步事件）**：仅在 `Playback Progress` 实际生效（`applied=true`）或 `Played Episodes` / `Relisten` 变更时，按用户非阻塞扇出给 SSE 订阅端的实时更新事件。
- **Active Media（当前播放媒体）**：前端播放引擎内部的统一判别联合状态（`book` 或 `podcast`），统一承载当前分集/单集、队列与片头片尾配置；播客场景通过类型化 `queueSource`（`up-next` | `context`）区分持久化待播队列与临时上下文列表。
- **Podcast Up-Next Queue（播客待播队列）**：用户跨设备持久化的「稍后收听」`Podcast Episode` 有序列表，前端由 `playbackEngine` 统一持有状态与变更协调，后端经 `s.writer` 事务原子落库；当 `Active Media` 绑定 `queueSource: { kind: 'up-next' }` 时，播放器移除/清空与持久化队列双向一致，单集自然播完或标记已听完后保留在队列中并实时更新完播状态。
- **Sync Conflict（跨设备同步冲突）**：本地处于播放中（`playing=true`）且收到其他设备偏移超过 5s、跨集或完播变更的 `Progress Event` 时产生的冲突提示；暂停态下则静默对齐。
- **Sync Invalidation（作用域同步失效）**：播放引擎在本地变更或远端同步事件后发出的带作用域失效信号（`all` / `book` / `podcast` 及实体 ID），让页面按需刷新，避免粗粒度版本号触发无关重拉。
- **Cover Art（封面图）**：按内容哈希 `coverArtId` 缓存于 `DATA_DIR/covers` 并支持目录回退探测的作品封面；双协议统一仅在命中 `coverArtId` 且请求携带版本参数（`cid` / `v` / `ts` / `updatedAt`）时返回 `immutable` 缓存头，否则返回 `private, no-cache`。
- **Transport Pool（共享代理传输池）**：由 `internal/netutil` 提供的线程安全 `*http.Transport` 复用池，按 `(proxyURL, respHeaderTimeout)` 缓存连接池并统一对回环/私网/CGNAT/单标签主机直连绕过代理。
- **Episode Audio Provider（单集音频供给接缝）**：`internal/ai` 定义的窄接口，由 `podcast.Manager` 实现，统一按「本地归档零拷贝 → YouTube `yt-dlp` 拉取 → 远端 HTTP 下载」顺序供给待转写音频，消除 `ai` 与 `podcast` 的包级耦合。

import { Smartphone, Terminal } from 'lucide-react'

export function AdminConnectPage() {
  const origin = typeof window !== 'undefined' ? window.location.origin : 'http://nas-ip:4534'

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-2xl font-bold text-sh-heading">客户端接入指引</h2>
        <p className="mt-1 text-xs text-sh-secondary">
          单端口同时提供 Audiobookshelf 兼容协议（立即可用 iOS 第三方客户端）与 StoryHub 自有现代 REST API
        </p>
      </div>

      <div className="grid grid-cols-1 gap-5 lg:grid-cols-2">
        <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 space-y-3">
          <div className="flex items-center gap-2 text-base font-semibold text-sh-heading">
            <Smartphone className="h-5 w-5 text-sh-accent" />
            <span>iOS 现成客户端接入（Plappa / ShelfPlayer）</span>
          </div>
          <p className="text-xs leading-relaxed text-sh-secondary">
            在「系统设置」开启 Audiobookshelf 兼容模式后，无需额外部署 Audiobookshelf 容器即可直连：
          </p>
          <div className="space-y-2 rounded-xl border border-sh-border bg-sh-recessed p-3.5 text-xs">
            <div className="flex justify-between gap-2">
              <span className="text-sh-secondary">服务器地址</span>
              <code className="font-mono text-sh-accent-text">{origin}</code>
            </div>
            <div className="flex justify-between gap-2">
              <span className="text-sh-secondary">登录账号 / 密码</span>
              <code className="font-mono text-sh-fg">使用本服务网页端账号密码</code>
            </div>
            <div className="flex justify-between gap-2">
              <span className="text-sh-secondary">连通性探测</span>
              <code className="font-mono text-sh-fg">GET {origin}/ping</code>
            </div>
          </div>
          <ul className="list-disc space-y-1 pl-4 text-xs text-sh-secondary">
            <li>支持浏览书架、作者、系列、分集章节表与封面缩略图</li>
            <li>支持断点续播同步（与 Web 端共享同一份 SQLite 进度记录）</li>
            <li>支持 HTTP Range 拖动与书签读写</li>
          </ul>
        </div>

        <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 space-y-3">
          <div className="flex items-center gap-2 text-base font-semibold text-sh-heading">
            <Terminal className="h-5 w-5 text-sh-accent" />
            <span>自研 iOS 客户端 API（/api/v1）</span>
          </div>
          <p className="text-xs leading-relaxed text-sh-secondary">
            为后续原生 SwiftUI 商业化客户端设计的轻量接口，统一支持千集中文有声书与播客订阅：
          </p>
          <div className="space-y-1.5 rounded-xl border border-sh-border bg-sh-recessed p-3.5 font-mono text-[11px] text-sh-fg">
            <div>POST /api/v1/auth/login</div>
            <div>GET  /api/v1/books?q=&amp;progress=in_progress</div>
            <div>GET  /api/v1/books/{'{id}'}/episodes?offset=0&amp;limit=50</div>
            <div>GET  /api/v1/episodes/{'{id}'}/stream</div>
            <div>PUT  /api/v1/books/{'{id}'}/progress</div>
            <div>GET  /api/v1/podcasts</div>
            <div>GET  /api/v1/podcast-episodes/latest?filter=unplayed</div>
            <div>GET  /api/v1/podcast-episodes/{'{id}'}/stream</div>
            <div>PUT  /api/v1/podcast-episodes/{'{id}'}/progress</div>
          </div>
          <p className="text-xs text-sh-secondary">
            原生支持每本书独立的 <code className="text-sh-accent-text">skipIntroSec</code> /{' '}
            <code className="text-sh-accent-text">skipOutroSec</code> 与按 50/100 集分页拉取章节。
          </p>
        </div>
      </div>
    </div>
  )
}

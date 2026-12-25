import { useEffect, useState } from 'react'
import { Bot, CheckCircle2, FolderPlus, HardDrive, KeyRound, Loader2, Radio, RefreshCw, Save, Sparkles, Trash2, XCircle } from 'lucide-react'
import {
  api,
  formatBytes,
  setToken,
  type AISettingsUpdate,
  type AISettingsView,
  type AITestResult,
  type DownloadDirStatus,
  type RuntimeSettings,
  type ScraperSourceInfo,
  type TranscodeCacheStats,
} from '../../api/client'
import { DirectoryBrowserModal } from '../../components/DirectoryBrowserModal'

const FALLBACK_SCRAPER_SOURCES: ScraperSourceInfo[] = [
  { id: 'ximalaya', name: '喜马拉雅', description: '综合中文有声书、多人有声剧与知识课程主力源', category: 'audio' },
  { id: 'dedao', name: '得到', description: '得到听书、知识课程与电子书', category: 'course' },
  { id: 'qingting', name: '蜻蜓 FM', description: '传统中文有声书、专栏节目与广播剧', category: 'audio' },
  { id: 'fandeng', name: '樊登读书', description: '讲书解读、经管励志、心理社科类书籍', category: 'course' },
  { id: 'maoer', name: '猫耳 FM', description: '广播剧与二次元有声剧', category: 'drama' },
  { id: 'lanren', name: '懒人听书', description: '网文小说与传统有声书源', category: 'audio' },
  { id: 'douban', name: '豆瓣读书', description: '出版图书原著作者、年份补全源', category: 'book' },
  { id: 'applebooks', name: 'Apple Books', description: '出版图书与外文有声书补全源', category: 'book' },
]

export function AdminSettingsPage() {
  const [settings, setSettings] = useState<RuntimeSettings | null>(null)
  const [statuses, setStatuses] = useState<DownloadDirStatus[]>([])
  const [sourceCatalog, setSourceCatalog] = useState<ScraperSourceInfo[]>(FALLBACK_SCRAPER_SOURCES)
  const [bookDir, setBookDir] = useState('')
  const [podcastDir, setPodcastDir] = useState('')
  const [dataDir, setDataDir] = useState('')
  const [saving, setSaving] = useState(false)
  const [msg, setMsg] = useState('')
  const [err, setErr] = useState('')
  const [showDirModal, setShowDirModal] = useState(false)

  const [oldPass, setOldPass] = useState('')
  const [newPass, setNewPass] = useState('')
  const [passMsg, setPassMsg] = useState('')

  const [cacheStats, setCacheStats] = useState<TranscodeCacheStats | null>(null)
  const [cacheRefreshing, setCacheRefreshing] = useState(false)
  const [cacheClearing, setCacheClearing] = useState(false)
  const [cacheMsg, setCacheMsg] = useState<{ tone: 'ok' | 'danger'; text: string } | null>(null)

  const [aiView, setAiView] = useState<AISettingsView | null>(null)
  const [aiForm, setAiForm] = useState<{
    enabled: boolean
    useProxy: boolean
    asrProvider: string
    asrBaseUrl: string
    asrApiKey: string
    clearAsrApiKey: boolean
    asrModel: string
    asrLanguage: string
    asrDiarize: boolean
    llmBaseUrl: string
    llmApiKey: string
    clearLlmApiKey: boolean
    llmModel: string
    summaryLanguage: string
  } | null>(null)
  const [aiSaving, setAiSaving] = useState(false)
  const [aiMsg, setAiMsg] = useState('')
  const [aiErr, setAiErr] = useState('')
  const [testingTarget, setTestingTarget] = useState<'' | 'asr' | 'llm'>('')
  const [asrTestRes, setAsrTestRes] = useState<AITestResult | null>(null)
  const [llmTestRes, setLlmTestRes] = useState<AITestResult | null>(null)

  const syncAiViewToForm = (view: AISettingsView) => {
    setAiView(view)
    setAiForm({
      enabled: view.enabled,
      useProxy: view.useProxy,
      asrProvider: view.asrProvider || 'deepgram',
      asrBaseUrl: view.asrBaseUrl || '',
      asrApiKey: '',
      clearAsrApiKey: false,
      asrModel: view.asrModel || 'nova-3',
      asrLanguage: view.asrLanguage || 'auto',
      asrDiarize: view.asrDiarize,
      llmBaseUrl: view.llmBaseUrl || 'https://api.openai.com/v1',
      llmApiKey: '',
      clearLlmApiKey: false,
      llmModel: view.llmModel || 'gpt-4o-mini',
      summaryLanguage: view.summaryLanguage || 'zh-CN',
    })
  }

  useEffect(() => {
    api.getSettings().then((res) => {
      setSettings({
        ...res.settings,
        scraperSources: res.settings.scraperSources ?? FALLBACK_SCRAPER_SOURCES.map((s) => s.id),
      })
      setStatuses(res.downloadDirStatuses || [])
      if (res.scraperSourceCatalog && res.scraperSourceCatalog.length > 0) {
        setSourceCatalog(res.scraperSourceCatalog)
      }
      setBookDir(res.bookDir)
      setPodcastDir(res.podcastDir || '')
      setDataDir(res.dataDir)
      if (res.transcodeCache) {
        setCacheStats(res.transcodeCache)
      } else {
        api
          .getTranscodeCacheStats()
          .then((cs) => setCacheStats(cs))
          .catch(() => {})
      }
    })
    api
      .getAISettings()
      .then((res) => syncAiViewToForm(res.settings))
      .catch(() => {})
  }, [])

  const save = async () => {
    if (!settings) return
    setSaving(true)
    setMsg('')
    setErr('')
    try {
      const res = await api.saveSettings(settings)
      setSettings(res.settings)
      setStatuses(res.downloadDirStatuses || [])
      setMsg('系统设置已保存')
    } catch (e) {
      setErr(e instanceof Error ? e.message : '保存失败')
    } finally {
      setSaving(false)
    }
  }

  const changePass = async () => {
    setPassMsg('')
    try {
      const res = await api.changePassword(oldPass, newPass)
      if (res.token) {
        setToken(res.token)
      }
      setOldPass('')
      setNewPass('')
      setPassMsg('密码已更新（其他设备需重新登录）')
    } catch (e) {
      setPassMsg(e instanceof Error ? e.message : '修改失败')
    }
  }

  const refreshCacheStats = async () => {
    setCacheRefreshing(true)
    setCacheMsg(null)
    try {
      const stats = await api.getTranscodeCacheStats()
      setCacheStats(stats)
    } catch (e) {
      setCacheMsg({ tone: 'danger', text: e instanceof Error ? e.message : '刷新缓存状态失败' })
    } finally {
      setCacheRefreshing(false)
    }
  }

  const clearCache = async () => {
    if (!cacheStats || cacheStats.fileCount === 0) return
    if (!window.confirm(`确定要清空全部 ${cacheStats.fileCount} 个转码缓存文件（${formatBytes(cacheStats.totalBytes)}）吗？后续播放低码率时会自动重新生成。`)) {
      return
    }
    setCacheClearing(true)
    setCacheMsg(null)
    try {
      const res = await api.clearTranscodeCache()
      setCacheStats(res.stats)
      setCacheMsg({
        tone: 'ok',
        text: `已清理 ${res.removed} 个缓存文件，释放 ${formatBytes(res.freedBytes)} 空间`,
      })
    } catch (e) {
      setCacheMsg({ tone: 'danger', text: e instanceof Error ? e.message : '清空缓存失败' })
    } finally {
      setCacheClearing(false)
    }
  }

  const buildAiUpdatePayload = (): AISettingsUpdate => {
    if (!aiForm) return {}
    return {
      enabled: aiForm.enabled,
      useProxy: aiForm.useProxy,
      asrProvider: aiForm.asrProvider,
      asrBaseUrl: aiForm.asrBaseUrl,
      asrApiKey: aiForm.asrApiKey.trim() || undefined,
      clearAsrApiKey: aiForm.clearAsrApiKey,
      asrModel: aiForm.asrModel,
      asrLanguage: aiForm.asrLanguage,
      asrDiarize: aiForm.asrDiarize,
      llmBaseUrl: aiForm.llmBaseUrl,
      llmApiKey: aiForm.llmApiKey.trim() || undefined,
      clearLlmApiKey: aiForm.clearLlmApiKey,
      llmModel: aiForm.llmModel,
      summaryLanguage: aiForm.summaryLanguage,
    }
  }

  const saveAI = async () => {
    if (!aiForm) return
    setAiSaving(true)
    setAiMsg('')
    setAiErr('')
    try {
      const res = await api.saveAISettings(buildAiUpdatePayload())
      syncAiViewToForm(res.settings)
      setAiMsg('AI 配置已保存（密钥已加密存储）')
    } catch (e) {
      setAiErr(e instanceof Error ? e.message : '保存 AI 配置失败')
    } finally {
      setAiSaving(false)
    }
  }

  const testAI = async (target: 'asr' | 'llm') => {
    if (!aiForm) return
    setTestingTarget(target)
    if (target === 'asr') setAsrTestRes(null)
    else setLlmTestRes(null)
    try {
      const res = await api.testAISettings({ target, ...buildAiUpdatePayload() })
      if (target === 'asr') setAsrTestRes(res)
      else setLlmTestRes(res)
    } catch (e) {
      const fail: AITestResult = {
        ok: false,
        message: e instanceof Error ? e.message : '测试请求失败',
        latencyMs: 0,
      }
      if (target === 'asr') setAsrTestRes(fail)
      else setLlmTestRes(fail)
    } finally {
      setTestingTarget('')
    }
  }

  if (!settings) {
    return <div className="py-12 text-center text-xs text-sh-tertiary">正在加载设置...</div>
  }

  const statusByPath = new Map(statuses.map((s) => [s.path, s]))
  const enabledSources = settings.scraperSources ?? []
  const enabledSet = new Set(enabledSources)

  const asrBaseTrimmed = (aiForm?.asrBaseUrl || '').trim().replace(/\/+$/, '')
  const defaultAsrBase =
    aiForm?.asrProvider === 'openai' ? 'https://api.openai.com/v1' : 'https://api.deepgram.com'
  const hasCustomAsrBaseUrl =
    asrBaseTrimmed !== '' && asrBaseTrimmed.toLowerCase() !== defaultAsrBase
  const llmBaseTrimmed = (aiForm?.llmBaseUrl || '').trim().replace(/\/+$/, '')
  const hasCustomLlmBaseUrl =
    llmBaseTrimmed !== '' && llmBaseTrimmed.toLowerCase() !== 'https://api.openai.com/v1'

  const toggleScraperSource = (id: string) => {
    const next = enabledSet.has(id)
      ? enabledSources.filter((s) => s !== id)
      : sourceCatalog.map((s) => s.id).filter((sid) => sid === id || enabledSet.has(sid))
    setSettings({ ...settings, scraperSources: next })
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-2xl font-bold text-sh-heading">系统设置</h2>
          <p className="mt-1 text-xs text-sh-secondary">配置下载监控目录、文件转移模式、整书防抖与客户端兼容协议</p>
        </div>
        <button
          type="button"
          disabled={saving}
          onClick={() => void save()}
          className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-4 py-2 text-xs font-semibold text-sh-on-accent hover:bg-sh-accent-hover disabled:opacity-50"
        >
          <Save className="h-3.5 w-3.5" />
          <span>{saving ? '保存中...' : '保存设置'}</span>
        </button>
      </div>

      {msg && <div className="rounded-xl border border-sh-success-border bg-sh-success-soft px-4 py-2.5 text-xs text-sh-success-text">{msg}</div>}
      {err && <div className="rounded-xl border border-sh-danger-border bg-sh-danger-soft px-4 py-2.5 text-xs text-sh-danger-text">{err}</div>}

      {/* Storage paths */}
      <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 space-y-4">
        <div className="flex items-center justify-between">
          <h3 className="text-sm font-semibold text-sh-heading">下载监控目录（支持多目录）</h3>
          <button
            type="button"
            onClick={() => setShowDirModal(true)}
            className="flex cursor-pointer items-center gap-1.5 rounded-lg bg-sh-tint px-3 py-1.5 text-xs text-sh-heading hover:bg-sh-tint-hover"
          >
            <FolderPlus className="h-3.5 w-3.5 text-sh-accent" />
            <span>浏览添加目录</span>
          </button>
        </div>

        <div className="space-y-2">
          {settings.downloadDirs.map((dir) => {
            const st = statusByPath.get(dir)
            return (
              <div
                key={dir}
                className="flex items-center justify-between gap-3 rounded-xl border border-sh-border bg-sh-recessed px-3.5 py-2.5 text-xs"
              >
                <div className="min-w-0">
                  <div className="truncate font-mono text-sh-fg">{dir}</div>
                  {st?.error ? (
                    <div className="mt-0.5 text-[11px] text-sh-accent">{st.error}</div>
                  ) : (
                    <div className="mt-0.5 text-[11px] text-sh-success-text">
                      {st?.writable ? '可读可写' : st?.readable ? '只读可访问' : '已配置'}
                    </div>
                  )}
                </div>
                <button
                  type="button"
                  onClick={() =>
                    setSettings({
                      ...settings,
                      downloadDirs: settings.downloadDirs.filter((d) => d !== dir),
                    })
                  }
                  className="cursor-pointer text-sh-secondary hover:text-sh-danger-text"
                >
                  <Trash2 className="h-4 w-4" />
                </button>
              </div>
            )
          })}
        </div>

        <div className="grid grid-cols-1 gap-3 pt-2 text-xs text-sh-secondary sm:grid-cols-3">
          <div className="rounded-xl border border-sh-border-subtle bg-sh-recessed p-3">
            <div>正式有声书库目录 (BOOK_DIR)</div>
            <div className="mt-1 truncate font-mono text-sh-fg">{bookDir}</div>
          </div>
          <div className="rounded-xl border border-sh-border-subtle bg-sh-recessed p-3">
            <div>播客归档目录 (PODCAST_DIR)</div>
            <div className="mt-1 truncate font-mono text-sh-fg">{podcastDir || '-'}</div>
          </div>
          <div className="rounded-xl border border-sh-border-subtle bg-sh-recessed p-3">
            <div>数据库与封面缓存目录 (DATA_DIR)</div>
            <div className="mt-1 truncate font-mono text-sh-fg">{dataDir}</div>
          </div>
        </div>
      </div>

      {/* Automation & Protocol */}
      <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 space-y-4 text-xs">
        <h3 className="text-sm font-semibold text-sh-heading">整理策略与兼容协议</h3>

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <label className="block">
            <span className="mb-1 block text-sh-secondary">下载文件转移模式</span>
            <select
              value={settings.transferMode}
              onChange={(e) =>
                setSettings({ ...settings, transferMode: e.target.value as 'move' | 'copy' })
              }
              className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
            >
              <option value="move">移动归档（整理后清理下载目录）</option>
              <option value="copy">复制归档（保留下载目录源文件并自动去重）</option>
            </select>
          </label>

          <label className="block">
            <span className="mb-1 block text-sh-secondary">整书目录写入防抖时间（秒）</span>
            <input
              type="number"
              min={0}
              value={settings.dirSettleSec}
              onChange={(e) => setSettings({ ...settings, dirSettleSec: Number(e.target.value) || 0 })}
              className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
            />
          </label>

          <label className="block">
            <span className="mb-1 block text-sh-secondary">自动扫描间隔（秒，最小 5）</span>
            <input
              type="number"
              min={5}
              value={settings.autoScrapeIntervalSec}
              onChange={(e) =>
                setSettings({ ...settings, autoScrapeIntervalSec: Number(e.target.value) || 30 })
              }
              className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
            />
          </label>

          <label className="block">
            <span className="mb-1 block text-sh-secondary">回收站自动清理保留天数（0=不清理）</span>
            <input
              type="number"
              min={0}
              value={settings.trashRetentionDays}
              onChange={(e) =>
                setSettings({ ...settings, trashRetentionDays: Number(e.target.value) || 0 })
              }
              className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
            />
          </label>
        </div>

        <div className="flex flex-wrap gap-6 pt-2">
          <label className="flex cursor-pointer items-center gap-2 text-sh-fg">
            <input
              type="checkbox"
              checked={settings.autoScrapeEnabled}
              onChange={(e) => setSettings({ ...settings, autoScrapeEnabled: e.target.checked })}
              className="accent-amber-500"
            />
            <span>启用后台自动整理刮削</span>
          </label>

          <label className="flex cursor-pointer items-center gap-2 text-sh-fg">
            <input
              type="checkbox"
              checked={settings.pauseUnmatchedScrape}
              onChange={(e) => setSettings({ ...settings, pauseUnmatchedScrape: e.target.checked })}
              className="accent-amber-500"
            />
            <span>刮削未匹配时暂停归档，等待人工确认（避免脏目录直接入库）</span>
          </label>

          <label className="flex cursor-pointer items-center gap-2 text-sh-fg">
            <input
              type="checkbox"
              checked={settings.absCompatEnabled}
              onChange={(e) => setSettings({ ...settings, absCompatEnabled: e.target.checked })}
              className="accent-amber-500"
            />
            <span>开启 Audiobookshelf 兼容接口（支持 Plappa / ShelfPlayer 直连）</span>
          </label>

          <label className="flex cursor-pointer items-center gap-2 text-sh-fg">
            <input
              type="checkbox"
              checked={settings.publicLoginUsersEnabled ?? true}
              onChange={(e) =>
                setSettings({ ...settings, publicLoginUsersEnabled: e.target.checked })
              }
              className="accent-amber-500"
            />
            <span>登录页显示成员头像列表（类 Emby 体验，登录仍需密码；公网暴露建议关闭）</span>
          </label>
        </div>
      </div>

      {/* Podcast Subscription & Archival */}
      <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 space-y-4 text-xs">
        <div className="flex items-center gap-2 text-sm font-semibold text-sh-heading">
          <Radio className="h-4 w-4 text-sh-accent" />
          <span>播客订阅与归档设置</span>
        </div>

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <label className="block">
            <span className="mb-1 block text-sh-secondary">自动刷新订阅间隔（分钟，最小 10）</span>
            <input
              type="number"
              min={10}
              value={settings.podcastRefreshIntervalMin}
              onChange={(e) =>
                setSettings({
                  ...settings,
                  podcastRefreshIntervalMin: Math.max(10, Number(e.target.value) || 60),
                })
              }
              className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
            />
          </label>

          <label className="block">
            <span className="mb-1 block text-sh-secondary">同时下载并发数（1 ~ 5）</span>
            <input
              type="number"
              min={1}
              max={5}
              value={settings.podcastMaxConcurrentDownloads}
              onChange={(e) =>
                setSettings({
                  ...settings,
                  podcastMaxConcurrentDownloads: Math.min(5, Math.max(1, Number(e.target.value) || 2)),
                })
              }
              className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
            />
          </label>

          <label className="block sm:col-span-2">
            <span className="mb-1 block text-sh-secondary">
              播客网络代理（可选，支持 http://、https://、socks5://，用于访问海外或受限 RSS）
            </span>
            <input
              type="text"
              value={settings.podcastProxyUrl}
              onChange={(e) => setSettings({ ...settings, podcastProxyUrl: e.target.value })}
              placeholder="例如 http://127.0.0.1:7890 或 socks5://127.0.0.1:7891（留空直连）"
              className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 font-mono text-sh-heading placeholder:text-sh-tertiary"
            />
          </label>
        </div>

        <div className="flex flex-wrap gap-6 pt-1">
          <label className="flex cursor-pointer items-center gap-2 text-sh-fg">
            <input
              type="checkbox"
              checked={settings.podcastAutoRefreshEnabled}
              onChange={(e) => setSettings({ ...settings, podcastAutoRefreshEnabled: e.target.checked })}
              className="accent-amber-500"
            />
            <span>启用后台定时刷新播客 RSS</span>
          </label>

          <label className="flex cursor-pointer items-center gap-2 text-sh-fg">
            <input
              type="checkbox"
              checked={settings.podcastAutoDownload}
              onChange={(e) => setSettings({ ...settings, podcastAutoDownload: e.target.checked })}
              className="accent-amber-500"
            />
            <span>新订阅默认开启自动归档下载</span>
          </label>
        </div>
      </div>

      {/* Podcast AI Transcription & Chapter Summary */}
      {aiForm && aiView && (
        <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 space-y-5 text-xs">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <div className="flex items-center gap-2 text-sm font-semibold text-sh-heading">
                <Bot className="h-4 w-4 text-sh-accent" />
                <span>AI 播客转写与章节摘要</span>
                <span
                  className={`rounded px-2 py-0.5 text-[11px] font-medium ${
                    aiForm.enabled
                      ? 'bg-sh-success-soft text-sh-success-text'
                      : 'bg-sh-tint text-sh-secondary'
                  }`}
                >
                  {aiForm.enabled ? '已开启' : '未启用'}
                </span>
              </div>
              <p className="mt-1 text-sh-secondary">
                支持云端 API 或本地自建兼容服务（如 Voicebox / Ollama / faster-whisper），按单集按需触发，API Key 经 AES-GCM 加密存储。
              </p>
            </div>
            <button
              type="button"
              disabled={aiSaving}
              onClick={() => void saveAI()}
              className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-3.5 py-2 font-semibold text-sh-on-accent hover:bg-sh-accent-hover disabled:opacity-50"
            >
              <Save className="h-3.5 w-3.5" />
              <span>{aiSaving ? '保存中...' : '保存 AI 配置'}</span>
            </button>
          </div>

          {aiMsg && (
            <div className="rounded-xl border border-sh-success-border bg-sh-success-soft px-3.5 py-2 text-sh-success-text">
              {aiMsg}
            </div>
          )}
          {aiErr && (
            <div className="rounded-xl border border-sh-danger-border bg-sh-danger-soft px-3.5 py-2 text-sh-danger-text">
              {aiErr}
            </div>
          )}

          <div className="flex flex-wrap gap-6">
            <label className="flex cursor-pointer items-center gap-2 text-sh-fg">
              <input
                type="checkbox"
                checked={aiForm.enabled}
                onChange={(e) => setAiForm({ ...aiForm, enabled: e.target.checked })}
                className="accent-amber-500"
              />
              <span>启用播客 AI 转写与章节摘要</span>
            </label>

            <label className="flex cursor-pointer items-center gap-2 text-sh-fg">
              <input
                type="checkbox"
                checked={aiForm.useProxy}
                onChange={(e) => setAiForm({ ...aiForm, useProxy: e.target.checked })}
                className="accent-amber-500"
              />
              <span>
                复用播客网络代理
                {aiView.podcastProxyUrl ? ` (${aiView.podcastProxyUrl})` : '（当前未配置代理）'}
                （本地 / 局域网地址自动直连不走代理）
              </span>
            </label>
          </div>

          <div className="grid grid-cols-1 gap-5 lg:grid-cols-2">
            {/* ASR Config */}
            <div className="space-y-3 rounded-xl border border-sh-border bg-sh-recessed p-4">
              <div className="flex items-center justify-between">
                <div className="font-semibold text-sh-heading">语音转写与说话人分离（ASR）</div>
                <button
                  type="button"
                  disabled={testingTarget !== ''}
                  onClick={() => void testAI('asr')}
                  className="flex cursor-pointer items-center gap-1 rounded-lg border border-sh-border bg-sh-tint px-2.5 py-1 text-[11px] text-sh-fg hover:bg-sh-tint-hover disabled:opacity-50"
                >
                  {testingTarget === 'asr' && <Loader2 className="h-3 w-3 animate-spin" />}
                  <span>测试 ASR</span>
                </button>
              </div>

              {asrTestRes && (
                <div
                  className={`flex items-start gap-2 rounded-lg border px-3 py-2 text-[11px] ${
                    asrTestRes.ok
                      ? 'border-sh-success-border bg-sh-success-soft text-sh-success-text'
                      : 'border-sh-danger-border bg-sh-danger-soft text-sh-danger-text'
                  }`}
                >
                  {asrTestRes.ok ? (
                    <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                  ) : (
                    <XCircle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                  )}
                  <span>
                    {asrTestRes.message}
                    {asrTestRes.latencyMs > 0 ? ` (${asrTestRes.latencyMs}ms)` : ''}
                  </span>
                </div>
              )}

              <label className="block">
                <span className="mb-1 block text-sh-secondary">ASR 服务商</span>
                <select
                  value={aiForm.asrProvider}
                  onChange={(e) => {
                    const nextProv = e.target.value
                    const nextModel =
                      nextProv === 'openai'
                        ? aiForm.asrModel === 'nova-3' || aiForm.asrModel === 'nova-2' || !aiForm.asrModel
                          ? 'gpt-4o-transcribe-diarize'
                          : aiForm.asrModel
                        : aiForm.asrModel === 'gpt-4o-transcribe-diarize' ||
                            aiForm.asrModel === 'whisper-1' ||
                            !aiForm.asrModel
                          ? 'nova-3'
                          : aiForm.asrModel
                    setAiForm({ ...aiForm, asrProvider: nextProv, asrModel: nextModel })
                  }}
                  className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
                >
                  <option value="deepgram">Deepgram（推荐：极速 + 原生精准说话人分离）</option>
                  <option value="openai">OpenAI 兼容 Audio API（gpt-4o-transcribe-diarize / Voicebox / Groq / 本地服务）</option>
                </select>
              </label>

              <label className="block">
                <span className="mb-1 block text-sh-secondary">
                  ASR Base URL（留空使用默认：
                  {aiForm.asrProvider === 'openai' ? 'https://api.openai.com/v1' : 'https://api.deepgram.com'}）
                </span>
                <input
                  type="text"
                  value={aiForm.asrBaseUrl}
                  onChange={(e) => setAiForm({ ...aiForm, asrBaseUrl: e.target.value })}
                  placeholder={
                    aiForm.asrProvider === 'openai' ? 'https://api.openai.com/v1' : 'https://api.deepgram.com'
                  }
                  className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 font-mono text-sh-heading placeholder:text-sh-tertiary"
                />
              </label>

              <div className="space-y-1">
                <div className="flex items-center justify-between text-sh-secondary">
                  <span>ASR API Key{hasCustomAsrBaseUrl ? '（自定义地址可留空）' : ''}</span>
                  {aiView.hasAsrApiKey && !aiForm.clearAsrApiKey && (
                    <span className="flex items-center gap-2">
                      <span className="font-mono text-[11px] text-sh-success-text">
                        已配置：{aiView.asrApiKeyMask}
                      </span>
                      <button
                        type="button"
                        onClick={() => setAiForm({ ...aiForm, clearAsrApiKey: true, asrApiKey: '' })}
                        className="cursor-pointer text-[11px] text-sh-danger-text hover:underline"
                      >
                        清除
                      </button>
                    </span>
                  )}
                  {aiForm.clearAsrApiKey && (
                    <span className="text-[11px] text-sh-accent-text">保存后将清除现有密钥</span>
                  )}
                </div>
                <input
                  type="password"
                  value={aiForm.asrApiKey}
                  onChange={(e) =>
                    setAiForm({ ...aiForm, asrApiKey: e.target.value, clearAsrApiKey: false })
                  }
                  placeholder={
                    aiView.hasAsrApiKey && !aiForm.clearAsrApiKey
                      ? '留空表示保持现有密钥不变'
                      : hasCustomAsrBaseUrl
                        ? '本地 / 免鉴权服务可留空'
                        : '输入 API Key'
                  }
                  className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 font-mono text-sh-heading placeholder:text-sh-tertiary"
                />
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <label className="block">
                  <span className="mb-1 block text-sh-secondary">ASR 模型</span>
                  <input
                    type="text"
                    value={aiForm.asrModel}
                    onChange={(e) => setAiForm({ ...aiForm, asrModel: e.target.value })}
                    className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 font-mono text-sh-heading"
                  />
                  <div className="mt-1.5 flex flex-wrap gap-1.5">
                    {(aiForm.asrProvider === 'openai'
                      ? ['gpt-4o-transcribe-diarize', 'whisper-large-v3-turbo', 'whisper-1']
                      : ['nova-3', 'nova-2']
                    ).map((m) => (
                      <button
                        key={m}
                        type="button"
                        onClick={() => setAiForm({ ...aiForm, asrModel: m })}
                        className="cursor-pointer rounded bg-sh-tint px-1.5 py-0.5 font-mono text-[10px] text-sh-fg hover:bg-sh-accent-soft hover:text-sh-accent-text"
                      >
                        {m}
                      </button>
                    ))}
                  </div>
                </label>

                <label className="block">
                  <span className="mb-1 block text-sh-secondary">音频语言</span>
                  <select
                    value={aiForm.asrLanguage}
                    onChange={(e) => setAiForm({ ...aiForm, asrLanguage: e.target.value })}
                    className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
                  >
                    <option value="auto">自动检测 (auto)</option>
                    <option value="multi">中英混杂多语 (multi)</option>
                    <option value="zh">中文 (zh)</option>
                    <option value="en">英文 (en)</option>
                    <option value="ja">日文 (ja)</option>
                  </select>
                </label>
              </div>

              <label className="flex cursor-pointer items-center gap-2 pt-1 text-sh-fg">
                <input
                  type="checkbox"
                  checked={aiForm.asrDiarize}
                  onChange={(e) => setAiForm({ ...aiForm, asrDiarize: e.target.checked })}
                  className="accent-amber-500"
                />
                <span>开启说话人分离（Diarization）</span>
              </label>
            </div>

            {/* LLM Config */}
            <div className="space-y-3 rounded-xl border border-sh-border bg-sh-recessed p-4">
              <div className="flex items-center justify-between">
                <div className="font-semibold text-sh-heading">章节摘要大模型（OpenAI 兼容 Chat）</div>
                <button
                  type="button"
                  disabled={testingTarget !== ''}
                  onClick={() => void testAI('llm')}
                  className="flex cursor-pointer items-center gap-1 rounded-lg border border-sh-border bg-sh-tint px-2.5 py-1 text-[11px] text-sh-fg hover:bg-sh-tint-hover disabled:opacity-50"
                >
                  {testingTarget === 'llm' && <Loader2 className="h-3 w-3 animate-spin" />}
                  <span>测试 LLM</span>
                </button>
              </div>

              {llmTestRes && (
                <div
                  className={`flex items-start gap-2 rounded-lg border px-3 py-2 text-[11px] ${
                    llmTestRes.ok
                      ? 'border-sh-success-border bg-sh-success-soft text-sh-success-text'
                      : 'border-sh-danger-border bg-sh-danger-soft text-sh-danger-text'
                  }`}
                >
                  {llmTestRes.ok ? (
                    <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                  ) : (
                    <XCircle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                  )}
                  <span>
                    {llmTestRes.message}
                    {llmTestRes.latencyMs > 0 ? ` (${llmTestRes.latencyMs}ms)` : ''}
                  </span>
                </div>
              )}

              <label className="block">
                <span className="mb-1 block text-sh-secondary">
                  LLM Base URL（支持 OpenAI / DeepSeek / 通义百炼 / OpenRouter / Ollama 本地服务）
                </span>
                <input
                  type="text"
                  value={aiForm.llmBaseUrl}
                  onChange={(e) => setAiForm({ ...aiForm, llmBaseUrl: e.target.value })}
                  placeholder="https://api.openai.com/v1"
                  className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 font-mono text-sh-heading placeholder:text-sh-tertiary"
                />
              </label>

              <div className="space-y-1">
                <div className="flex items-center justify-between text-sh-secondary">
                  <span>LLM API Key{hasCustomLlmBaseUrl ? '（自定义地址可留空）' : ''}</span>
                  {aiView.hasLlmApiKey && !aiForm.clearLlmApiKey && (
                    <span className="flex items-center gap-2">
                      <span className="font-mono text-[11px] text-sh-success-text">
                        已配置：{aiView.llmApiKeyMask}
                      </span>
                      <button
                        type="button"
                        onClick={() => setAiForm({ ...aiForm, clearLlmApiKey: true, llmApiKey: '' })}
                        className="cursor-pointer text-[11px] text-sh-danger-text hover:underline"
                      >
                        清除
                      </button>
                    </span>
                  )}
                  {aiForm.clearLlmApiKey && (
                    <span className="text-[11px] text-sh-accent-text">保存后将清除现有密钥</span>
                  )}
                </div>
                <input
                  type="password"
                  value={aiForm.llmApiKey}
                  onChange={(e) =>
                    setAiForm({ ...aiForm, llmApiKey: e.target.value, clearLlmApiKey: false })
                  }
                  placeholder={
                    aiView.hasLlmApiKey && !aiForm.clearLlmApiKey
                      ? '留空表示保持现有密钥不变'
                      : hasCustomLlmBaseUrl
                        ? '本地 / 免鉴权服务（如 Ollama）可留空'
                        : '输入 API Key'
                  }
                  className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 font-mono text-sh-heading placeholder:text-sh-tertiary"
                />
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <label className="block">
                  <span className="mb-1 block text-sh-secondary">摘要模型名称</span>
                  <input
                    type="text"
                    value={aiForm.llmModel}
                    onChange={(e) => setAiForm({ ...aiForm, llmModel: e.target.value })}
                    placeholder="gpt-4o-mini"
                    className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 font-mono text-sh-heading"
                  />
                  <div className="mt-1.5 flex flex-wrap gap-1.5">
                    {['gpt-4o-mini', 'deepseek-chat', 'qwen-plus'].map((m) => (
                      <button
                        key={m}
                        type="button"
                        onClick={() => setAiForm({ ...aiForm, llmModel: m })}
                        className="cursor-pointer rounded bg-sh-tint px-1.5 py-0.5 font-mono text-[10px] text-sh-fg hover:bg-sh-accent-soft hover:text-sh-accent-text"
                      >
                        {m}
                      </button>
                    ))}
                  </div>
                </label>

                <label className="block">
                  <span className="mb-1 block text-sh-secondary">摘要输出语言</span>
                  <select
                    value={aiForm.summaryLanguage}
                    onChange={(e) => setAiForm({ ...aiForm, summaryLanguage: e.target.value })}
                    className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
                  >
                    <option value="zh-CN">简体中文</option>
                    <option value="en">English</option>
                    <option value="auto">跟随节目语言</option>
                  </select>
                </label>
              </div>
            </div>
          </div>
        </div>
      )}

      {/* Online Scraper Sources */}
      <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 space-y-4 text-xs">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <div className="flex items-center gap-2 text-sm font-semibold text-sh-heading">
              <Sparkles className="h-4 w-4 text-sh-accent" />
              <span>在线刮削源配置</span>
              <span className="rounded bg-sh-accent-soft px-2 py-0.5 text-[11px] font-medium text-sh-accent-text">
                已启用 {enabledSources.length} / {sourceCatalog.length}
              </span>
            </div>
            <p className="mt-1 text-sh-secondary">
              勾选参与自动入库刮削与手动在线搜索的元数据来源（修改后需点击右上角「保存设置」生效）
            </p>
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => setSettings({ ...settings, scraperSources: sourceCatalog.map((s) => s.id) })}
              className="cursor-pointer rounded-lg border border-sh-border bg-sh-tint px-2.5 py-1 text-sh-fg hover:bg-sh-tint-hover"
            >
              全选
            </button>
            <button
              type="button"
              onClick={() => setSettings({ ...settings, scraperSources: [] })}
              className="cursor-pointer rounded-lg border border-sh-border bg-sh-tint px-2.5 py-1 text-sh-fg hover:bg-sh-tint-hover"
            >
              全不选
            </button>
          </div>
        </div>

        {enabledSources.length === 0 && (
          <div className="rounded-xl border border-sh-accent-border bg-sh-accent-soft px-3.5 py-2 text-sh-accent-text">
            当前未启用任何在线刮削源，自动整理入库与手动在线搜索将不会请求外部站点。
          </div>
        )}

        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          {sourceCatalog.map((src) => {
            const checked = enabledSet.has(src.id)
            return (
              <label
                key={src.id}
                className={`flex cursor-pointer items-start gap-3 rounded-xl border p-3 transition ${
                  checked
                    ? 'border-sh-accent-border bg-sh-accent-soft'
                    : 'border-sh-border bg-sh-recessed opacity-75 hover:opacity-100'
                }`}
              >
                <input
                  type="checkbox"
                  checked={checked}
                  onChange={() => toggleScraperSource(src.id)}
                  className="mt-0.5 accent-amber-500"
                />
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <span className="font-semibold text-sh-heading">{src.name}</span>
                    <span className="rounded bg-sh-tint px-1.5 py-0.5 font-mono text-[10px] text-sh-secondary">
                      {src.id}
                    </span>
                  </div>
                  <div className="mt-1 text-[11px] text-sh-secondary">{src.description}</div>
                </div>
              </label>
            )
          })}
        </div>
      </div>

      {/* Audio Transcode Cache */}
      {cacheStats && (
        <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 space-y-4 text-xs">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <div className="flex items-center gap-2 text-sm font-semibold text-sh-heading">
                <HardDrive className="h-4 w-4 text-sh-accent" />
                <span>音频转码缓存</span>
              </div>
              <p className="mt-1 text-sh-secondary">
                上限由环境变量 <code className="font-mono text-sh-fg">TRANSCODE_CACHE_MAX_MB</code> 控制，超出时按最近最少使用自动淘汰
              </p>
            </div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                disabled={cacheRefreshing || cacheClearing}
                onClick={() => void refreshCacheStats()}
                className="flex cursor-pointer items-center gap-1.5 rounded-lg border border-sh-border bg-sh-tint px-3 py-1.5 text-sh-fg hover:bg-sh-tint-hover disabled:opacity-50"
              >
                <RefreshCw className={`h-3.5 w-3.5 ${cacheRefreshing ? 'animate-spin' : ''}`} />
                <span>刷新</span>
              </button>
              <button
                type="button"
                disabled={cacheClearing || cacheStats.fileCount === 0}
                onClick={() => void clearCache()}
                className="flex cursor-pointer items-center gap-1.5 rounded-lg border border-sh-danger-border bg-sh-danger-soft px-3 py-1.5 font-medium text-sh-danger-text hover:bg-sh-danger-soft disabled:cursor-not-allowed disabled:opacity-45"
              >
                {cacheClearing ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Trash2 className="h-3.5 w-3.5" />}
                <span>{cacheClearing ? '清理中...' : '清空缓存'}</span>
              </button>
            </div>
          </div>

          <div className="rounded-xl border border-sh-border bg-sh-recessed p-4 space-y-2.5">
            <div className="flex items-baseline justify-between gap-2">
              <span className="font-medium text-sh-fg">缓存磁盘占用</span>
              <span className="font-mono text-sh-heading">
                {formatBytes(cacheStats.totalBytes)} / {formatBytes(cacheStats.maxBytes)}
              </span>
            </div>
            <div className="h-2 w-full overflow-hidden rounded-full bg-sh-tint">
              <div
                className="h-full rounded-full bg-amber-500 transition-all"
                style={{
                  width: `${Math.min(
                    100,
                    Math.max(0, cacheStats.maxBytes > 0 ? Math.round((cacheStats.totalBytes / cacheStats.maxBytes) * 100) : 0),
                  )}%`,
                }}
              />
            </div>
            <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-sh-secondary">
              <span>共 {cacheStats.fileCount} 个已缓存转码文件</span>
              <span className="font-mono break-all">{cacheStats.cacheDir}</span>
            </div>
          </div>

          {cacheMsg && (
            <div
              role={cacheMsg.tone === 'danger' ? 'alert' : 'status'}
              className={`flex items-center gap-1.5 rounded-xl border px-3.5 py-2 text-xs ${
                cacheMsg.tone === 'danger'
                  ? 'border-sh-danger-border bg-sh-danger-soft text-sh-danger-text'
                  : 'border-sh-success-border bg-sh-success-soft text-sh-success-text'
              }`}
            >
              {cacheMsg.tone === 'danger' ? (
                <XCircle className="h-4 w-4 shrink-0" />
              ) : (
                <CheckCircle2 className="h-4 w-4 shrink-0" />
              )}
              <span>{cacheMsg.text}</span>
            </div>
          )}
        </div>
      )}

      {/* Password */}
      <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 space-y-3 text-xs">
        <div className="flex items-center gap-2 text-sm font-semibold text-sh-heading">
          <KeyRound className="h-4 w-4 text-sh-accent" />
          <span>修改管理员密码</span>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <input
            type="password"
            value={oldPass}
            onChange={(e) => setOldPass(e.target.value)}
            placeholder="原密码"
            className="rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
          />
          <input
            type="password"
            value={newPass}
            onChange={(e) => setNewPass(e.target.value)}
            placeholder="新密码（至少 4 位）"
            className="rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
          />
          <button
            type="button"
            onClick={() => void changePass()}
            className="cursor-pointer rounded-xl bg-sh-tint px-4 py-2 font-medium text-sh-heading hover:bg-sh-tint-hover"
          >
            更新密码
          </button>
          {passMsg && <span className="text-sh-accent-text">{passMsg}</span>}
        </div>
      </div>

      <DirectoryBrowserModal
        open={showDirModal}
        onClose={() => setShowDirModal(false)}
        onSelect={(path) => {
          if (!settings.downloadDirs.includes(path)) {
            setSettings({
              ...settings,
              downloadDirs: [...settings.downloadDirs, path],
            })
          }
        }}
      />
    </div>
  )
}

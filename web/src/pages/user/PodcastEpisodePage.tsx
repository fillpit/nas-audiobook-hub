import { Fragment, useEffect, useMemo, useRef, useState } from 'react'
import {
  ArrowLeft,
  BookOpenText,
  Check,
  CheckCircle2,
  Download,
  Edit3,
  FileText,
  Languages,
  Loader2,
  Pause,
  Play,
  RefreshCw,
  Search,
  Settings,
  Sparkles,
  Trash2,
  Users,
} from 'lucide-react'
import {
  api,
  formatDuration,
  type AICapabilities,
  type PodcastEpisode,
  type PodcastEpisodeAI,
} from '../../api/client'
import { PodcastCover } from '../../components/PodcastCover'
import { QueueToggleButton } from '../../components/QueueToggleButton'
import { useConditionalPoller } from '../../hooks/useConditionalPoller'
import { useSyncInvalidation } from '../../hooks/useSyncInvalidation'
import { useAuthStore } from '../../stores/useAuthStore'
import { usePlayerStore } from '../../stores/usePlayerStore'
import { canUseAI } from '../../utils/permissions'

const SPEAKER_BADGE_STYLES = [
  'border-sh-accent-border bg-sh-accent-soft text-sh-accent-text',
  'border-sh-info-border bg-sh-info-soft text-sh-info-text',
  'border-sh-success-border bg-sh-success-soft text-sh-success-text',
  'border-violet-500/30 bg-violet-500/15 text-violet-300',
  'border-sh-danger-border bg-sh-danger-soft text-sh-danger-text',
  'border-cyan-500/30 bg-cyan-500/15 text-cyan-300',
]

function highlightText(text: string, query: string) {
  const kw = query.trim()
  if (!kw) return text
  const escaped = kw.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const re = new RegExp(`(${escaped})`, 'gi')
  const parts = text.split(re)
  return parts.map((part, idx) =>
    part.toLowerCase() === kw.toLowerCase() ? (
      <mark key={idx} className="rounded bg-amber-400/30 px-0.5 text-sh-accent-text">
        {part}
      </mark>
    ) : (
      <Fragment key={idx}>{part}</Fragment>
    ),
  )
}

function renderStageLabel(ai: PodcastEpisodeAI | null) {
  if (!ai) return ''
  if (ai.transcriptStatus === 'queued') return '任务排队中，等待语音转写...'
  if (ai.transcriptStatus === 'processing') {
    switch (ai.transcriptStage) {
      case 'preparing':
        return '正在准备与压缩音频...'
      case 'transcribing':
        return '正在调用云端 ASR 进行高速转写与说话人分离...'
      default:
        return '正在处理语音转写...'
    }
  }
  if (ai.summaryStatus === 'queued') return '排队生成章节摘要...'
  if (ai.summaryStatus === 'processing') return '正在调用大模型提炼章节大纲与核心要点...'
  if (ai.translationStatus === 'queued') return '排队生成双语逐句译文...'
  if (ai.translationStatus === 'processing') return '正在上下文批量翻译逐字稿，请稍候...'
  return ''
}

export function PodcastEpisodePage({
  episodeId,
  onBack,
  onOpenPodcast,
  onOpenSettings,
}: {
  episodeId: string
  onBack: () => void
  onOpenPodcast: (podcastId: string) => void
  onOpenSettings: () => void
}) {
  const user = useAuthStore((s) => s.user)
  const allowAI = canUseAI(user)
  const [episode, setEpisode] = useState<PodcastEpisode | null>(null)
  const [ai, setAI] = useState<PodcastEpisodeAI | null>(null)
  const [caps, setCaps] = useState<AICapabilities | null>(null)
  const [loading, setLoading] = useState(true)
  const [busyAction, setBusyAction] = useState('')
  const [err, setErr] = useState('')
  const [msg, setMsg] = useState('')

  const [searchQuery, setSearchQuery] = useState('')
  const [speakerFilter, setSpeakerFilter] = useState<string>('all')
  const [autoScroll, setAutoScroll] = useState(true)
  const [showNotes, setShowNotes] = useState(false)
  const [displayMode, setDisplayMode] = useState<'original' | 'translated' | 'bilingual'>('original')
  const [userPickedDisplayMode, setUserPickedDisplayMode] = useState(false)
  const [mobileTab, setMobileTab] = useState<'transcript' | 'summary'>('transcript')

  const [editingSpeakers, setEditingSpeakers] = useState(false)
  const [speakerDraft, setSpeakerDraft] = useState<Record<string, string>>({})
  const [savingSpeakers, setSavingSpeakers] = useState(false)

  const mode = usePlayerStore((s) => s.mode)
  const currentPodcastEpisode = usePlayerStore((s) => s.currentPodcastEpisode)
  const playing = usePlayerStore((s) => s.playing)
  const currentTime = usePlayerStore((s) => s.currentTime)
  const playPodcastEpisode = usePlayerStore((s) => s.playPodcastEpisode)
  const togglePlay = usePlayerStore((s) => s.togglePlay)
  const setPodcastEpisodeFinished = usePlayerStore((s) => s.setPodcastEpisodeFinished)
  const seekTo = usePlayerStore((s) => s.seekTo)

  const activeSegRef = useRef<HTMLDivElement | null>(null)
  const lastScrolledSegIdRef = useRef<number>(-1)

  const isCurrent = mode === 'podcast' && currentPodcastEpisode?.id === episodeId
  const isPlaying = isCurrent && playing

  const loadData = async (silent = false) => {
    if (!silent) {
      setLoading(true)
      setErr('')
    }
    try {
      const res = await api.getPodcastEpisodeAI(episodeId)
      setEpisode(res.episode)
      setAI(res.ai)
      setCaps(res.capabilities)
      if (!userPickedDisplayMode) {
        if (res.ai?.translationStatus === 'completed') {
          setDisplayMode('bilingual')
        } else {
          setDisplayMode('original')
        }
      }
      if (res.ai?.speakerNames && !editingSpeakers) {
        setSpeakerDraft(res.ai.speakerNames)
      }
    } catch (e) {
      if (!silent) {
        setErr(e instanceof Error ? e.message : '加载单集详情失败')
      }
    } finally {
      if (!silent) {
        setLoading(false)
      }
    }
  }

  useEffect(() => {
    lastScrolledSegIdRef.current = -1
    setUserPickedDisplayMode(false)
    void loadData(false)
  }, [episodeId])

  useSyncInvalidation({ scope: 'podcast', episodeId }, () => {
    void loadData(true)
  })

  const isJobRunning =
    ai?.transcriptStatus === 'queued' ||
    ai?.transcriptStatus === 'processing' ||
    ai?.summaryStatus === 'queued' ||
    ai?.summaryStatus === 'processing' ||
    ai?.translationStatus === 'queued' ||
    ai?.translationStatus === 'processing'

  useConditionalPoller(Boolean(isJobRunning), 2000, () => loadData(true))

  const speakersList = useMemo(() => {
    const seen = new Set<string>()
    const ordered: string[] = []
    for (const seg of ai?.segments || []) {
      const spk = (seg.speaker || '').trim()
      if (spk && !seen.has(spk)) {
        seen.add(spk)
        ordered.push(spk)
      }
    }
    return ordered
  }, [ai?.segments])

  const speakerDisplayName = (raw: string) => {
    const custom = ai?.speakerNames?.[raw]?.trim()
    return custom || raw
  }

  const speakerColorClass = (raw: string) => {
    const idx = speakersList.indexOf(raw)
    if (idx < 0) return SPEAKER_BADGE_STYLES[0]
    return SPEAKER_BADGE_STYLES[idx % SPEAKER_BADGE_STYLES.length]
  }

  const filteredSegments = useMemo(() => {
    const kw = searchQuery.trim().toLowerCase()
    return (ai?.segments || []).filter((seg) => {
      if (speakerFilter !== 'all' && seg.speaker !== speakerFilter) {
        return false
      }
      if (kw) {
        const hitOrig = seg.text.toLowerCase().includes(kw)
        const hitTrans = (seg.translatedText || '').toLowerCase().includes(kw)
        if (!hitOrig && !hitTrans) return false
      }
      return true
    })
  }, [ai?.segments, speakerFilter, searchQuery])

  const activeSegmentId = useMemo(() => {
    if (!isCurrent || !ai?.segments?.length) return -1
    for (let i = 0; i < ai.segments.length; i++) {
      const seg = ai.segments[i]
      const nextStart = i + 1 < ai.segments.length ? ai.segments[i + 1].startSec : Number.POSITIVE_INFINITY
      const endBound = seg.endSec > seg.startSec ? Math.max(seg.endSec, nextStart) : nextStart
      if (currentTime >= seg.startSec && currentTime < endBound) {
        return seg.id
      }
    }
    return -1
  }, [isCurrent, currentTime, ai?.segments])

  const activeChapterIdx = useMemo(() => {
    if (!isCurrent || !ai?.chapters?.length) return -1
    for (let i = 0; i < ai.chapters.length; i++) {
      const ch = ai.chapters[i]
      const nextStart = i + 1 < ai.chapters.length ? ai.chapters[i + 1].startSec : Number.POSITIVE_INFINITY
      const endBound = ch.endSec > ch.startSec ? ch.endSec : nextStart
      if (currentTime >= ch.startSec && currentTime < endBound) {
        return i
      }
    }
    return -1
  }, [isCurrent, currentTime, ai?.chapters])

  useEffect(() => {
    if (!autoScroll || !isCurrent || activeSegmentId < 0) return
    if (lastScrolledSegIdRef.current === activeSegmentId) return
    lastScrolledSegIdRef.current = activeSegmentId
    activeSegRef.current?.scrollIntoView({ behavior: 'smooth', block: 'center' })
  }, [activeSegmentId, autoScroll, isCurrent])

  const jumpAndPlay = async (sec: number) => {
    if (!episode) return
    if (isCurrent) {
      seekTo(sec)
      if (!playing) {
        togglePlay()
      }
    } else {
      await playPodcastEpisode(null, episode, sec)
    }
  }

  const handleToggleFinished = async () => {
    if (!episode || busyAction !== '') return
    const nextFin = !(episode.progress?.isFinished ?? false)
    setBusyAction('finished')
    setErr('')
    setMsg('')
    try {
      const res = await setPodcastEpisodeFinished(episode, nextFin)
      if (!res.skipped) {
        setEpisode((prev) => (prev ? { ...prev, progress: res.progress ?? prev.progress } : prev))
        setMsg(nextFin ? '已标记为已听完' : '已标记为未听')
      }
    } catch (e) {
      setErr(e instanceof Error ? e.message : '更新收听状态失败')
    } finally {
      setBusyAction('')
    }
  }

  const handleTranscribe = async (autoSummarize: boolean, autoTranslate: boolean, force: boolean) => {
    setBusyAction('transcribe')
    setErr('')
    setMsg('')
    try {
      const res = await api.transcribePodcastEpisode(episodeId, { autoSummarize, autoTranslate, force })
      setAI(res.ai)
      setMsg(res.started ? '已提交 AI 转写任务，后台正在处理' : '任务已在处理中')
    } catch (e) {
      setErr(e instanceof Error ? e.message : '启动转写失败')
    } finally {
      setBusyAction('')
    }
  }

  const handleTranslate = async (force: boolean) => {
    setBusyAction('translate')
    setErr('')
    setMsg('')
    try {
      const res = await api.translatePodcastEpisode(episodeId, { force })
      setAI(res.ai)
      if (!userPickedDisplayMode) {
        setDisplayMode('bilingual')
      }
      setMsg(res.started ? '已提交 AI 逐句双语翻译任务' : '翻译任务已在处理中')
    } catch (e) {
      setErr(e instanceof Error ? e.message : '启动翻译失败')
    } finally {
      setBusyAction('')
    }
  }

  const handleSummarize = async (force: boolean) => {
    setBusyAction('summarize')
    setErr('')
    setMsg('')
    try {
      const res = await api.summarizePodcastEpisode(episodeId, { force })
      setAI(res.ai)
      setMsg(res.started ? '已提交章节摘要生成任务' : '摘要任务已在处理中')
    } catch (e) {
      setErr(e instanceof Error ? e.message : '生成摘要失败')
    } finally {
      setBusyAction('')
    }
  }

  const handleSaveSpeakerNames = async () => {
    setSavingSpeakers(true)
    setErr('')
    try {
      const res = await api.updatePodcastEpisodeSpeakers(episodeId, speakerDraft)
      setAI(res.ai)
      setEditingSpeakers(false)
      setMsg('说话人名称已更新')
    } catch (e) {
      setErr(e instanceof Error ? e.message : '保存说话人名称失败')
    } finally {
      setSavingSpeakers(false)
    }
  }

  const handleDeleteAI = async () => {
    if (!window.confirm('确定清空该单集的 AI 转写与章节摘要缓存吗？')) return
    setBusyAction('delete')
    setErr('')
    setMsg('')
    try {
      await api.deletePodcastEpisodeAI(episodeId)
      setAI(null)
      setMsg('已清空该单集的 AI 数据')
    } catch (e) {
      setErr(e instanceof Error ? e.message : '清空失败')
    } finally {
      setBusyAction('')
    }
  }

  const handleExportMarkdown = () => {
    if (!episode || !ai) return
    const lines: string[] = [
      `# ${episode.title}`,
      '',
      `- 节目：${episode.podcastTitle || ''}`,
      episode.publishedAt > 0 ? `- 发布时间：${new Date(episode.publishedAt * 1000).toLocaleDateString('zh-CN')}` : '',
      episode.duration > 0 ? `- 时长：${formatDuration(episode.duration)}` : '',
      '',
    ].filter(Boolean)

    if (ai.overview) {
      lines.push('## 核心摘要', '', ai.overview, '')
    }
    if (ai.keyPoints && ai.keyPoints.length > 0) {
      lines.push('## 关键要点', '')
      for (const kp of ai.keyPoints) {
        lines.push(`- ${kp}`)
      }
      lines.push('')
    }
    if (ai.chapters && ai.chapters.length > 0) {
      lines.push('## 章节大纲', '')
      for (const ch of ai.chapters) {
        lines.push(`### [${formatDuration(ch.startSec)}] ${ch.title}`, '', ch.summary, '')
      }
    }
    if (ai.segments && ai.segments.length > 0) {
      lines.push('## 带时间戳逐字稿', '')
      for (const seg of ai.segments) {
        const spk = seg.speaker ? ` **${speakerDisplayName(seg.speaker)}**:` : ''
        lines.push(`- [${formatDuration(seg.startSec)}]${spk} ${seg.text}`)
        if (seg.translatedText) {
          lines.push(`  > ${seg.translatedText}`)
        }
      }
    }

    const blob = new Blob([lines.join('\n')], { type: 'text/markdown;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${episode.title.slice(0, 50).replace(/[\\/:*?"<>|]/g, '_') || 'transcript'}.md`
    a.click()
    URL.revokeObjectURL(url)
  }

  if (loading && !episode) {
    return <div className="py-16 text-center text-xs text-sh-tertiary">正在加载单集精读工作台...</div>
  }

  if (!episode) {
    return (
      <div className="space-y-4">
        <button
          type="button"
          onClick={onBack}
          className="inline-flex cursor-pointer items-center gap-1.5 text-xs text-sh-secondary hover:text-sh-heading"
        >
          <ArrowLeft className="h-4 w-4" />
          <span>返回</span>
        </button>
        <div className="rounded-xl border border-sh-danger-border bg-sh-danger-soft p-4 text-xs text-sh-danger-text">
          {err || '单集不存在'}
        </div>
      </div>
    )
  }

  const transcriptReady = ai?.transcriptStatus === 'completed'
  const summaryReady = ai?.summaryStatus === 'completed'
  const translationReady = ai?.translationStatus === 'completed'
  const stageText = renderStageLabel(ai)

  return (
    <div className="space-y-6">
      {/* Top Breadcrumb */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <button
          type="button"
          onClick={onBack}
          className="inline-flex cursor-pointer items-center gap-1.5 text-xs font-medium text-sh-secondary hover:text-sh-heading"
        >
          <ArrowLeft className="h-4 w-4" />
          <span>返回上一页</span>
        </button>

        {episode.podcastId && (
          <button
            type="button"
            onClick={() => onOpenPodcast(episode.podcastId)}
            className="cursor-pointer text-xs text-sh-accent-text hover:underline"
          >
            查看所属节目：{episode.podcastTitle || '播客详情'}
          </button>
        )}
      </div>

      {/* Episode Header */}
      <div className="flex flex-col gap-5 rounded-2xl border border-sh-border bg-sh-surface p-5 sm:flex-row">
        <PodcastCover
          podcastId={episode.podcastId}
          title={episode.podcastTitle || episode.title}
          coverArtId={episode.podcastCoverArtId}
          size={320}
          className="h-28 w-28 shrink-0 rounded-2xl border border-sh-border object-cover shadow-xl sm:h-32 sm:w-32"
        />

        <div className="min-w-0 flex-1 flex flex-col justify-between gap-4">
          <div className="space-y-2">
            <div className="flex flex-wrap items-center gap-2">
              <span className="inline-flex items-center gap-1 rounded-md bg-sh-accent-soft px-2 py-0.5 text-[11px] font-medium text-sh-accent-text">
                <BookOpenText className="h-3 w-3" />
                AI 精读工作台
              </span>
              {ai?.hasDiarization && (
                <span className="rounded-md bg-sh-info-soft px-2 py-0.5 text-[11px] text-sh-info-text">
                  说话人分离 · {ai.speakerCount} 人
                </span>
              )}
              {ai?.transcriptLanguage && (
                <span className="rounded-md bg-sh-tint px-2 py-0.5 font-mono text-[10px] text-sh-fg">
                  {ai.transcriptLanguage}
                </span>
              )}
              {episode.progress?.isFinished && (
                <span className="inline-flex items-center gap-1 rounded-md bg-sh-success-soft px-2 py-0.5 text-[11px] font-medium text-sh-success-text">
                  <CheckCircle2 className="h-3 w-3" />
                  已听完
                </span>
              )}
            </div>

            <h1 className="text-lg font-bold text-sh-heading sm:text-xl">{episode.title}</h1>

            <div className="flex flex-wrap items-center gap-3 text-xs text-sh-secondary">
              {episode.podcastTitle && <span>{episode.podcastTitle}</span>}
              {episode.publishedAt > 0 && (
                <span>{new Date(episode.publishedAt * 1000).toLocaleDateString('zh-CN')}</span>
              )}
              {episode.duration > 0 && <span>时长 {formatDuration(episode.duration)}</span>}
              {ai?.transcriptModel && <span>ASR: {ai.transcriptModel}</span>}
              {ai?.summaryModel && <span>摘要: {ai.summaryModel}</span>}
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2 text-xs">
            <button
              type="button"
              onClick={() => {
                if (isCurrent) {
                  togglePlay()
                } else {
                  void playPodcastEpisode(null, episode)
                }
              }}
              className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-3.5 py-2 font-semibold text-sh-on-accent hover:bg-sh-accent-hover"
            >
              {isPlaying ? <Pause className="h-3.5 w-3.5 fill-current" /> : <Play className="h-3.5 w-3.5 fill-current" />}
              <span>{isPlaying ? '暂停播放' : isCurrent ? '继续播放' : '播放单集'}</span>
            </button>

            <QueueToggleButton episodeId={episode.id} />

            <button
              type="button"
              disabled={busyAction !== ''}
              onClick={() => void handleToggleFinished()}
              className={`flex cursor-pointer items-center gap-1.5 rounded-xl border px-3 py-2 font-medium disabled:opacity-50 ${
                episode.progress?.isFinished
                  ? 'border-sh-success-border bg-sh-success-soft text-sh-success-text'
                  : 'border-sh-border bg-sh-tint text-sh-fg hover:bg-sh-tint-hover'
              }`}
            >
              <CheckCircle2 className="h-3.5 w-3.5" />
              <span>{episode.progress?.isFinished ? '标记为未听' : '标记为已听完'}</span>
            </button>

            {allowAI && caps?.enabled && caps.asrConfigured && !isJobRunning && (
              <>
                {!transcriptReady ? (
                  <>
                    <button
                      type="button"
                      disabled={busyAction !== ''}
                      onClick={() => void handleTranscribe(true, caps.llmConfigured, false)}
                      className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-accent-border bg-sh-accent-soft px-3.5 py-2 font-medium text-sh-accent-text hover:bg-sh-accent-soft disabled:opacity-50"
                    >
                      <Sparkles className="h-3.5 w-3.5" />
                      <span>{caps.llmConfigured ? 'AI 转写 · 双语 · 摘要' : '开始 AI 转写'}</span>
                    </button>
                    {caps.llmConfigured && (
                      <button
                        type="button"
                        disabled={busyAction !== ''}
                        onClick={() => void handleTranscribe(false, false, false)}
                        className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-border bg-sh-tint px-3 py-2 text-sh-fg hover:bg-sh-tint-hover disabled:opacity-50"
                      >
                        <span>仅转写</span>
                      </button>
                    )}
                  </>
                ) : (
                  <>
                    {caps.llmConfigured && (
                      <button
                        type="button"
                        disabled={busyAction !== ''}
                        onClick={() => void handleTranslate(translationReady)}
                        className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-accent-border bg-sh-accent-soft px-3 py-2 font-medium text-sh-accent-text hover:bg-sh-accent-soft disabled:opacity-50"
                      >
                        <Languages className="h-3.5 w-3.5" />
                        <span>{translationReady ? '重新翻译' : 'AI 翻译'}</span>
                      </button>
                    )}
                    {caps.llmConfigured && (
                      <button
                        type="button"
                        disabled={busyAction !== ''}
                        onClick={() => void handleSummarize(summaryReady)}
                        className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-border bg-sh-tint px-3 py-2 font-medium text-sh-fg hover:bg-sh-tint-hover disabled:opacity-50"
                      >
                        <Sparkles className="h-3.5 w-3.5 text-sh-accent-text" />
                        <span>{summaryReady ? '重新生成摘要' : '生成 AI 章节摘要'}</span>
                      </button>
                    )}
                    <button
                      type="button"
                      disabled={busyAction !== ''}
                      onClick={() => void handleTranscribe(caps.llmConfigured, translationReady, true)}
                      className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-border bg-sh-tint px-3 py-2 text-sh-fg hover:bg-sh-tint-hover disabled:opacity-50"
                    >
                      <RefreshCw className="h-3.5 w-3.5" />
                      <span>重新转写</span>
                    </button>
                  </>
                )}
              </>
            )}

            {transcriptReady && (
              <button
                type="button"
                onClick={handleExportMarkdown}
                className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-border bg-sh-tint px-3 py-2 text-sh-fg hover:bg-sh-tint-hover"
              >
                <Download className="h-3.5 w-3.5" />
                <span>导出 Markdown</span>
              </button>
            )}

            {allowAI && ai && (
              <button
                type="button"
                disabled={busyAction !== ''}
                onClick={() => void handleDeleteAI()}
                title="清空本集 AI 转写与摘要数据"
                className="flex cursor-pointer items-center gap-1 rounded-xl border border-sh-border bg-sh-tint px-3 py-2 text-sh-secondary hover:border-sh-danger-border hover:text-sh-danger-text"
              >
                <Trash2 className="h-3.5 w-3.5" />
                <span>清空</span>
              </button>
            )}
          </div>
        </div>
      </div>

      {/* Disabled or unconfigured prompt */}
      {caps && (!caps.enabled || !caps.asrConfigured) && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-sh-accent-border bg-sh-accent-soft px-4 py-3 text-xs text-sh-accent-text">
          <div>
            {!caps.enabled
              ? 'AI 播客转写功能尚未开启，开启并配置云端 ASR / LLM Key 后即可按单集按需转写与摘要。'
              : '尚未配置云端 ASR 语音转写 API Key。'}
          </div>
          {user?.isAdmin && (
            <button
              type="button"
              onClick={onOpenSettings}
              className="inline-flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-3 py-1.5 font-semibold text-sh-on-accent hover:bg-sh-accent-hover"
            >
              <Settings className="h-3.5 w-3.5" />
              <span>前往系统设置</span>
            </button>
          )}
        </div>
      )}

      {/* Running banner */}
      {isJobRunning && (
        <div className="flex items-center gap-3 rounded-2xl border border-sh-info-border bg-sh-info-soft px-4 py-3 text-xs text-sh-info-text">
          <Loader2 className="h-4 w-4 shrink-0 animate-spin text-sh-info-text" />
          <div className="flex-1">
            <div className="font-medium">{stageText}</div>
            <div className="mt-0.5 text-[11px] text-sh-info-text/80">
              云端处理中，页面每 2 秒自动刷新状态，你可以继续收听或浏览其他页面。
            </div>
          </div>
        </div>
      )}

      {msg && (
        <div className="rounded-xl border border-sh-success-border bg-sh-success-soft px-4 py-2.5 text-xs text-sh-success-text">
          {msg}
        </div>
      )}
      {err && (
        <div className="rounded-xl border border-sh-danger-border bg-sh-danger-soft px-4 py-2.5 text-xs text-sh-danger-text">
          {err}
        </div>
      )}
      {ai?.transcriptStatus === 'failed' && ai.transcriptError && (
        <div className="rounded-xl border border-sh-danger-border bg-sh-danger-soft px-4 py-2.5 text-xs text-sh-danger-text">
          转写失败：{ai.transcriptError}
        </div>
      )}
      {ai?.summaryStatus === 'failed' && ai.summaryError && (
        <div className="rounded-xl border border-sh-danger-border bg-sh-danger-soft px-4 py-2.5 text-xs text-sh-danger-text">
          摘要失败：{ai.summaryError}
        </div>
      )}
      {ai?.translationStatus === 'failed' && ai.translationError && (
        <div className="rounded-xl border border-sh-danger-border bg-sh-danger-soft px-4 py-2.5 text-xs text-sh-danger-text">
          翻译失败：{ai.translationError}
        </div>
      )}

      {/* Mobile Tab Switcher (翻译 / 总结) */}
      <div className="flex items-center gap-2 lg:hidden">
        <button
          type="button"
          onClick={() => setMobileTab('transcript')}
          className={`flex-1 cursor-pointer rounded-xl py-2 text-xs font-semibold transition ${
            mobileTab === 'transcript'
              ? 'bg-sh-accent text-sh-on-accent'
              : 'border border-sh-border bg-sh-surface text-sh-fg'
          }`}
        >
          翻译与逐字稿
        </button>
        <button
          type="button"
          onClick={() => setMobileTab('summary')}
          className={`flex-1 cursor-pointer rounded-xl py-2 text-xs font-semibold transition ${
            mobileTab === 'summary'
              ? 'bg-sh-accent text-sh-on-accent'
              : 'border border-sh-border bg-sh-surface text-sh-fg'
          }`}
        >
          AI 总结与章节
        </button>
      </div>

      {/* Main Split Workspace */}
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-12">
        {/* Left: Summary & Chapters */}
        <div className={`space-y-4 lg:col-span-5 ${mobileTab === 'summary' ? 'block' : 'hidden lg:block'}`}>
          <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 space-y-4">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2 text-sm font-semibold text-sh-heading">
                <Sparkles className="h-4 w-4 text-sh-accent" />
                <span>AI 章节摘要</span>
              </div>
              {summaryReady && ai?.chapters && (
                <span className="rounded bg-sh-tint px-2 py-0.5 text-[11px] text-sh-secondary">
                  {ai.chapters.length} 个章节
                </span>
              )}
            </div>

            {!summaryReady ? (
              <div className="rounded-xl border border-dashed border-sh-border bg-sh-recessed p-5 text-center text-xs text-sh-secondary space-y-2">
                <div>
                  {ai?.summaryStatus === 'queued' || ai?.summaryStatus === 'processing'
                    ? '正在生成核心摘要与章节大纲...'
                    : transcriptReady
                      ? '已完成转写，点击上方「生成 AI 章节摘要」即可提炼大纲与时间轴。'
                      : '完成语音转写后，将在此生成核心观点与可点击跳转的章节大纲。'}
                </div>
              </div>
            ) : (
              <div className="space-y-4">
                {ai?.overview && (
                  <div className="rounded-xl border border-sh-accent-border bg-sh-accent-soft p-3.5 text-xs leading-relaxed text-sh-fg">
                    {ai.overview}
                  </div>
                )}

                {ai?.keyPoints && ai.keyPoints.length > 0 && (
                  <div className="space-y-2">
                    <div className="text-[11px] font-semibold uppercase tracking-wider text-sh-secondary">
                      关键要点
                    </div>
                    <ul className="space-y-1.5 text-xs text-sh-fg">
                      {ai.keyPoints.map((kp, idx) => (
                        <li key={idx} className="flex items-start gap-2">
                          <span className="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full bg-amber-400" />
                          <span className="leading-relaxed">{kp}</span>
                        </li>
                      ))}
                    </ul>
                  </div>
                )}

                {ai?.chapters && ai.chapters.length > 0 && (
                  <div className="space-y-2">
                    <div className="text-[11px] font-semibold uppercase tracking-wider text-sh-secondary">
                      章节时间轴（点击跳转播放）
                    </div>
                    <div className="space-y-2">
                      {ai.chapters.map((ch, idx) => {
                        const active = idx === activeChapterIdx
                        return (
                          <button
                            key={idx}
                            type="button"
                            onClick={() => void jumpAndPlay(ch.startSec)}
                            className={`w-full cursor-pointer rounded-xl border p-3 text-left transition ${
                              active
                                ? 'border-sh-accent-border bg-sh-accent-soft'
                                : 'border-sh-border bg-sh-recessed hover:border-sh-border-strong hover:bg-sh-tint'
                            }`}
                          >
                            <div className="flex items-center justify-between gap-2">
                              <span className="text-xs font-semibold text-sh-heading">{ch.title}</span>
                              <span
                                className={`shrink-0 rounded px-1.5 py-0.5 font-mono text-[10px] ${
                                  active
                                    ? 'bg-sh-accent text-sh-on-accent font-semibold'
                                    : 'bg-sh-tint text-sh-accent-text'
                                }`}
                              >
                                {formatDuration(ch.startSec)}
                              </span>
                            </div>
                            {ch.summary && (
                              <p className="mt-1.5 text-[11px] leading-relaxed text-sh-secondary">
                                {ch.summary}
                              </p>
                            )}
                          </button>
                        )
                      })}
                    </div>
                  </div>
                )}
              </div>
            )}
          </div>

          {episode.summary && (
            <div className="rounded-2xl border border-sh-border bg-sh-surface p-4 text-xs">
              <button
                type="button"
                onClick={() => setShowNotes((v) => !v)}
                className="flex w-full cursor-pointer items-center justify-between font-medium text-sh-fg hover:text-sh-heading"
              >
                <span className="flex items-center gap-2">
                  <FileText className="h-3.5 w-3.5 text-sh-secondary" />
                  原始 Show Notes
                </span>
                <span className="text-[11px] text-sh-tertiary">{showNotes ? '收起' : '展开'}</span>
              </button>
              {showNotes && (
                <div className="mt-3 border-t border-sh-border pt-3 text-xs leading-relaxed text-sh-secondary whitespace-pre-line break-words">
                  {episode.summary}
                </div>
              )}
            </div>
          )}
        </div>

        {/* Right: Timestamped Speaker Transcript & Bilingual */}
        <div className={`lg:col-span-7 ${mobileTab === 'transcript' ? 'block' : 'hidden lg:block'}`}>
          <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-wrap items-center gap-2 text-sm font-semibold text-sh-heading">
                <Users className="h-4 w-4 text-sh-accent" />
                <span>双语逐字稿</span>
                {transcriptReady && ai?.segments && (
                  <span className="rounded bg-sh-tint px-2 py-0.5 text-[11px] text-sh-secondary">
                    {filteredSegments.length} / {ai.segments.length} 句
                  </span>
                )}
                {transcriptReady && (
                  <div className="inline-flex rounded-full border border-sh-border bg-sh-recessed p-0.5 text-[11px] font-medium">
                    {(
                      [
                        { id: 'original', label: '原文' },
                        { id: 'translated', label: '译文' },
                        { id: 'bilingual', label: '双语' },
                      ] as const
                    ).map((opt) => (
                      <button
                        key={opt.id}
                        type="button"
                        onClick={() => {
                          setDisplayMode(opt.id)
                          setUserPickedDisplayMode(true)
                        }}
                        className={`cursor-pointer rounded-full px-2.5 py-0.5 transition ${
                          displayMode === opt.id
                            ? 'bg-sh-accent text-sh-on-accent font-semibold'
                            : 'text-sh-secondary hover:text-sh-heading'
                        }`}
                      >
                        {opt.label}
                      </button>
                    ))}
                  </div>
                )}
              </div>

              {transcriptReady && (
                <div className="flex flex-wrap items-center gap-2 text-xs">
                  {allowAI && caps?.enabled && caps.llmConfigured && !translationReady && !isJobRunning && (
                    <button
                      type="button"
                      disabled={busyAction !== ''}
                      onClick={() => void handleTranslate(false)}
                      className="flex cursor-pointer items-center gap-1 rounded-lg border border-sh-accent-border bg-sh-accent-soft px-2.5 py-1 text-sh-accent-text hover:bg-sh-accent-soft disabled:opacity-50"
                    >
                      <Languages className="h-3 w-3" />
                      <span>生成译文</span>
                    </button>
                  )}

                  <label className="flex cursor-pointer items-center gap-1.5 text-sh-fg">
                    <input
                      type="checkbox"
                      checked={autoScroll}
                      onChange={(e) => setAutoScroll(e.target.checked)}
                      className="accent-amber-500"
                    />
                    <span>跟随播放滚动</span>
                  </label>

                  {allowAI && speakersList.length > 0 && (
                    <button
                      type="button"
                      onClick={() => {
                        setSpeakerDraft(ai?.speakerNames || {})
                        setEditingSpeakers((v) => !v)
                      }}
                      className="flex cursor-pointer items-center gap-1 rounded-lg border border-sh-border bg-sh-tint px-2.5 py-1 text-sh-fg hover:bg-sh-tint-hover"
                    >
                      <Edit3 className="h-3 w-3" />
                      <span>编辑说话人</span>
                    </button>
                  )}
                </div>
              )}
            </div>

            {editingSpeakers && speakersList.length > 0 && (
              <div className="rounded-xl border border-sh-border bg-sh-recessed p-3.5 space-y-3 text-xs">
                <div className="text-sh-fg font-medium">自定义说话人名称（将同步保存）</div>
                <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                  {speakersList.map((spk) => (
                    <label key={spk} className="flex items-center gap-2">
                      <span className="w-20 shrink-0 text-sh-secondary">{spk}</span>
                      <input
                        type="text"
                        value={speakerDraft[spk] ?? ''}
                        onChange={(e) =>
                          setSpeakerDraft((prev) => ({ ...prev, [spk]: e.target.value }))
                        }
                        placeholder="如 主播 / 嘉宾"
                        className="min-w-0 flex-1 rounded-lg border border-sh-border bg-sh-surface px-2.5 py-1.5 text-sh-heading placeholder-slate-600"
                      />
                    </label>
                  ))}
                </div>
                <div className="flex justify-end gap-2">
                  <button
                    type="button"
                    onClick={() => setEditingSpeakers(false)}
                    className="cursor-pointer rounded-lg border border-sh-border px-3 py-1 text-sh-secondary hover:text-sh-heading"
                  >
                    取消
                  </button>
                  <button
                    type="button"
                    disabled={savingSpeakers}
                    onClick={() => void handleSaveSpeakerNames()}
                    className="flex cursor-pointer items-center gap-1 rounded-lg bg-sh-accent px-3 py-1 font-semibold text-sh-on-accent hover:bg-sh-accent-hover disabled:opacity-50"
                  >
                    <Check className="h-3 w-3" />
                    <span>{savingSpeakers ? '保存中...' : '保存名称'}</span>
                  </button>
                </div>
              </div>
            )}

            {transcriptReady && (
              <div className="flex flex-wrap items-center gap-2 text-xs">
                <div className="relative min-w-48 flex-1">
                  <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-sh-tertiary" />
                  <input
                    type="text"
                    value={searchQuery}
                    onChange={(e) => setSearchQuery(e.target.value)}
                    placeholder="搜索逐字稿关键词..."
                    className="w-full rounded-xl border border-sh-border bg-sh-recessed py-1.5 pl-8 pr-3 text-sh-heading placeholder:text-sh-tertiary focus:border-sh-accent focus:outline-none"
                  />
                </div>

                {speakersList.length > 0 && (
                  <div className="flex flex-wrap items-center gap-1.5">
                    <button
                      type="button"
                      onClick={() => setSpeakerFilter('all')}
                      className={`cursor-pointer rounded-lg px-2.5 py-1 transition ${
                        speakerFilter === 'all'
                          ? 'bg-sh-accent-soft text-sh-accent-text'
                          : 'bg-sh-tint text-sh-secondary hover:text-sh-fg'
                      }`}
                    >
                      全部
                    </button>
                    {speakersList.map((spk) => (
                      <button
                        key={spk}
                        type="button"
                        onClick={() => setSpeakerFilter(spk)}
                        className={`cursor-pointer rounded-lg px-2.5 py-1 transition ${
                          speakerFilter === spk
                            ? 'bg-sh-accent-soft text-sh-accent-text'
                            : 'bg-sh-tint text-sh-secondary hover:text-sh-fg'
                        }`}
                      >
                        {speakerDisplayName(spk)}
                      </button>
                    ))}
                  </div>
                )}
              </div>
            )}

            {!transcriptReady ? (
              <div className="rounded-xl border border-dashed border-sh-border bg-sh-recessed py-16 text-center text-xs text-sh-tertiary space-y-2">
                <div>
                  {isJobRunning
                    ? stageText
                    : '暂无逐字稿数据。点击上方「AI 转写并生成摘要」按需开启云端转写。'}
                </div>
              </div>
            ) : filteredSegments.length === 0 ? (
              <div className="rounded-xl border border-dashed border-sh-border bg-sh-recessed py-12 text-center text-xs text-sh-tertiary">
                没有匹配当前搜索或说话人筛选的段落
              </div>
            ) : (
              <div className="sh-scroll max-h-[68vh] space-y-1.5 pr-1">
                {filteredSegments.map((seg) => {
                  const active = seg.id === activeSegmentId
                  const showOrig = displayMode === 'original' || displayMode === 'bilingual' || !seg.translatedText
                  const showTrans =
                    (displayMode === 'translated' || displayMode === 'bilingual') && !!seg.translatedText
                  return (
                    <div
                      key={seg.id}
                      ref={active ? activeSegRef : undefined}
                      onClick={() => void jumpAndPlay(seg.startSec)}
                      className={`group flex cursor-pointer items-start gap-3 rounded-xl border px-3 py-2.5 transition ${
                        active
                          ? 'border-amber-500/45 bg-sh-accent-soft'
                          : 'border-transparent hover:border-sh-border hover:bg-sh-tint'
                      }`}
                    >
                      <div className="flex w-14 shrink-0 flex-col items-start gap-1 pt-0.5">
                        <span
                          className={`rounded px-1.5 py-0.5 font-mono text-[11px] tabular-nums ${
                            active
                              ? 'bg-sh-accent text-sh-on-accent font-semibold'
                              : 'text-sh-secondary group-hover:text-sh-accent-text'
                          }`}
                        >
                          {formatDuration(seg.startSec)}
                        </span>
                        {seg.speaker && (
                          <span
                            className={`max-w-full truncate rounded border px-1 py-0.2 text-[9px] font-medium ${speakerColorClass(
                              seg.speaker,
                            )}`}
                          >
                            {speakerDisplayName(seg.speaker)}
                          </span>
                        )}
                      </div>

                      <div className="min-w-0 flex-1 space-y-1">
                        {showOrig && (
                          <p className="text-[13px] leading-relaxed text-sh-fg">
                            {highlightText(seg.text, searchQuery)}
                          </p>
                        )}
                        {showTrans && (
                          <p className="text-xs leading-relaxed text-sh-accent-text">
                            {highlightText(seg.translatedText || '', searchQuery)}
                          </p>
                        )}
                      </div>
                    </div>
                  )
                })}
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  )
}

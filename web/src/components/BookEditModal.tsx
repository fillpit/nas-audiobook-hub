import { useEffect, useState } from 'react'
import { Upload, X } from 'lucide-react'
import { api, type Book } from '../api/client'
import { BookCover } from './BookCover'

export function BookEditModal({
  book,
  onClose,
  onSaved,
}: {
  book: Book | null
  onClose: () => void
  onSaved: (updated: Book) => void
}) {
  const [title, setTitle] = useState('')
  const [author, setAuthor] = useState('')
  const [narrator, setNarrator] = useState('')
  const [series, setSeries] = useState('')
  const [seriesSeq, setSeriesSeq] = useState('')
  const [year, setYear] = useState(0)
  const [genre, setGenre] = useState('')
  const [description, setDescription] = useState('')
  const [skipIntroSec, setSkipIntroSec] = useState(0)
  const [skipOutroSec, setSkipOutroSec] = useState(0)
  const [renameDir, setRenameDir] = useState(false)
  const [saving, setSaving] = useState(false)
  const [uploadingCover, setUploadingCover] = useState(false)
  const [coverUploaded, setCoverUploaded] = useState(false)
  const [coverArtId, setCoverArtId] = useState('')
  const [err, setErr] = useState('')

  useEffect(() => {
    if (!book) return
    setTitle(book.title)
    setAuthor(book.author)
    setNarrator(book.narrator)
    setSeries(book.series)
    setSeriesSeq(book.seriesSeq)
    setYear(book.year || 0)
    setGenre(book.genre)
    setDescription(book.description)
    setSkipIntroSec(book.skipIntroSec || 0)
    setSkipOutroSec(book.skipOutroSec || 0)
    setRenameDir(false)
    setCoverUploaded(false)
    setErr('')
  }, [book?.id])

  useEffect(() => {
    setCoverArtId(book?.coverArtId || '')
  }, [book?.id, book?.coverArtId])

  if (!book) return null

  const cleanSeg = (s: string, fallback: string) => {
    const t = s.trim().replace(/[<>:"/\\|?*\x00-\x1f]/g, '_').replace(/^[. ]+|[. ]+$/g, '')
    return t || fallback
  }
  const n = narrator.trim()
  const a = author.trim()
  const group = n && n !== '未知演播者' ? n : a && a !== '未知作者' ? a : '未知演播者'
  const targetRelDir = `${cleanSeg(group, '未知演播者')}/${cleanSeg(title, '未命名有声书')}`

  const save = async () => {
    setSaving(true)
    setErr('')
    try {
      const res = await api.updateBookMetadata(book.id, {
        title,
        author,
        narrator,
        series,
        seriesSeq,
        year,
        genre,
        description,
        skipIntroSec,
        skipOutroSec,
        renameDir,
      })
      onSaved(res.book)
      onClose()
    } catch (e) {
      setErr(e instanceof Error ? e.message : '保存失败')
    } finally {
      setSaving(false)
    }
  }

  const handleCoverUpload = async (file: File | undefined) => {
    if (!file) return
    setUploadingCover(true)
    setCoverUploaded(false)
    setErr('')
    try {
      const res = await api.uploadBookCover(book.id, file)
      setCoverArtId(res.book.coverArtId || '')
      setCoverUploaded(true)
      onSaved(res.book)
    } catch (e) {
      setErr(e instanceof Error ? e.message : '封面上传失败')
    } finally {
      setUploadingCover(false)
    }
  }

  return (
    <div role="dialog" aria-modal="true" className="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4">
      <div className="flex max-h-[90vh] w-full max-w-xl flex-col rounded-2xl border border-sh-border bg-sh-surface shadow-2xl">
        <div className="flex items-center justify-between border-b border-sh-border px-5 py-4">
          <h3 className="text-base font-semibold text-sh-heading">编辑书籍元数据与封面</h3>
          <button type="button" onClick={onClose} className="cursor-pointer text-sh-secondary hover:text-sh-heading">
            <X className="h-5 w-5" />
          </button>
        </div>

        <div className="sh-scroll space-y-3 p-5 text-sm">
          <div className="grid grid-cols-2 gap-3">
            <label className="block">
              <span className="mb-1 block text-xs text-sh-secondary">书名</span>
              <input
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                className="w-full rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs text-sh-secondary">作者</span>
              <input
                value={author}
                onChange={(e) => setAuthor(e.target.value)}
                className="w-full rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs text-sh-secondary">演播者 / 主播</span>
              <input
                value={narrator}
                onChange={(e) => setNarrator(e.target.value)}
                className="w-full rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs text-sh-secondary">分类 / 题材</span>
              <input
                value={genre}
                onChange={(e) => setGenre(e.target.value)}
                className="w-full rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs text-sh-secondary">系列</span>
              <input
                value={series}
                onChange={(e) => setSeries(e.target.value)}
                className="w-full rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs text-sh-secondary">年份</span>
              <input
                type="number"
                value={year || ''}
                onChange={(e) => setYear(Number(e.target.value) || 0)}
                className="w-full rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs text-sh-secondary">跳过片头（秒）</span>
              <input
                type="number"
                min={0}
                value={skipIntroSec}
                onChange={(e) => setSkipIntroSec(Number(e.target.value) || 0)}
                className="w-full rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs text-sh-secondary">跳过片尾（秒）</span>
              <input
                type="number"
                min={0}
                value={skipOutroSec}
                onChange={(e) => setSkipOutroSec(Number(e.target.value) || 0)}
                className="w-full rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
              />
            </label>
          </div>

          <label className="block">
            <span className="mb-1 block text-xs text-sh-secondary">简介</span>
            <textarea
              rows={3}
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              className="w-full rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
            />
          </label>

          <div className="rounded-xl border border-sh-border bg-sh-recessed p-3 space-y-1.5">
            <label className="flex cursor-pointer items-center gap-2 text-xs text-sh-fg">
              <input
                type="checkbox"
                checked={renameDir}
                onChange={(e) => setRenameDir(e.target.checked)}
                className="accent-amber-500"
              />
              <span>保存时同步重命名书库磁盘目录</span>
            </label>
            <div className="truncate font-mono text-[11px] text-sh-tertiary">当前：{book.relDir}</div>
            {targetRelDir === book.relDir ? (
              <div className="text-[11px] text-sh-success-text/80">当前目录已与演播者/书名一致</div>
            ) : (
              <div className="truncate font-mono text-[11px] text-sh-accent-text">目标：{targetRelDir}</div>
            )}
          </div>

          <div className="flex items-center justify-between gap-3 rounded-xl border border-sh-border bg-sh-recessed p-3">
            <div className="flex min-w-0 items-center gap-3">
              <BookCover
                bookId={book.id}
                title={title || book.title}
                coverArtId={coverArtId}
                size={128}
                className="h-12 w-12 shrink-0 rounded-lg border border-sh-border object-cover"
              />
              <span className={`text-xs ${coverUploaded ? 'text-sh-success-text' : 'text-sh-secondary'}`}>
                {uploadingCover
                  ? '正在上传封面...'
                  : coverUploaded
                    ? '封面已更新'
                    : '上传自定义封面（JPG / PNG / WebP）'}
              </span>
            </div>
            <label
              className={`flex shrink-0 items-center gap-1.5 rounded-lg bg-sh-tint px-3 py-1.5 text-xs text-sh-heading ${
                uploadingCover ? 'pointer-events-none opacity-60' : 'cursor-pointer hover:bg-sh-tint-hover'
              }`}
            >
              <Upload className="h-3.5 w-3.5" />
              <span>{uploadingCover ? '上传中...' : '选择图片'}</span>
              <input
                type="file"
                accept="image/*"
                disabled={uploadingCover}
                className="hidden"
                onChange={(e) => {
                  const file = e.target.files?.[0]
                  e.target.value = ''
                  void handleCoverUpload(file)
                }}
              />
            </label>
          </div>

          {err && <div className="text-xs text-sh-danger-text">{err}</div>}
        </div>

        <div className="flex justify-end gap-2 border-t border-sh-border px-5 py-3">
          <button
            type="button"
            onClick={onClose}
            className="cursor-pointer rounded-lg border border-sh-border px-4 py-2 text-xs text-sh-fg hover:bg-sh-tint"
          >
            取消
          </button>
          <button
            type="button"
            disabled={saving || uploadingCover}
            onClick={() => void save()}
            className="cursor-pointer rounded-lg bg-sh-accent px-4 py-2 text-xs font-semibold text-sh-on-accent hover:bg-sh-accent-hover disabled:opacity-60"
          >
            {saving ? '保存中...' : '保存修改'}
          </button>
        </div>
      </div>
    </div>
  )
}

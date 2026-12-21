import type { PlaybackScheduler, TimerHandle } from '../playback/types'

const defaultScheduler: PlaybackScheduler = {
  setTimeout: (fn, delayMs) => setTimeout(fn, delayMs),
  clearTimeout: (handle) => clearTimeout(handle as ReturnType<typeof setTimeout>),
}

export function startConditionalPoller(
  intervalMs: number,
  task: () => void | Promise<void>,
  scheduler: PlaybackScheduler = defaultScheduler,
): () => void {
  let stopped = false
  let timer: TimerHandle | null = null

  const scheduleNext = () => {
    if (stopped) return
    timer = scheduler.setTimeout(() => {
      timer = null
      void runOnce()
    }, intervalMs)
  }

  const runOnce = async () => {
    if (stopped) return
    try {
      await task()
    } catch {
      // Transient failure should not terminate subsequent polling ticks.
    } finally {
      scheduleNext()
    }
  }

  scheduleNext()

  return () => {
    stopped = true
    if (timer !== null) {
      scheduler.clearTimeout(timer)
      timer = null
    }
  }
}

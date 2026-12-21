import { afterEach, describe, expect, it, vi } from 'vitest'
import { startConditionalPoller } from '../poller'

afterEach(() => {
  vi.useRealTimers()
})

describe('startConditionalPoller', () => {
  it('runs single-flight without overlapping slow async tasks', async () => {
    vi.useFakeTimers()
    let inFlight = 0
    let maxInFlight = 0
    let calls = 0
    let resolveFirst!: () => void

    const stop = startConditionalPoller(2000, async () => {
      calls += 1
      inFlight += 1
      maxInFlight = Math.max(maxInFlight, inFlight)
      if (calls === 1) {
        await new Promise<void>((resolve) => {
          resolveFirst = resolve
        })
      }
      inFlight -= 1
    })

    // First tick fires at 2000ms and stays pending.
    await vi.advanceTimersByTimeAsync(2000)
    expect(calls).toBe(1)
    expect(inFlight).toBe(1)

    // Even after 10s more, no second overlapping call starts.
    await vi.advanceTimersByTimeAsync(10000)
    expect(calls).toBe(1)
    expect(maxInFlight).toBe(1)

    // Once the first settles, the next tick is scheduled 2000ms later.
    resolveFirst()
    await Promise.resolve()
    await Promise.resolve()
    await vi.advanceTimersByTimeAsync(1999)
    expect(calls).toBe(1)
    await vi.advanceTimersByTimeAsync(1)
    expect(calls).toBe(2)

    stop()
  })

  it('cancels subsequent scheduling when stopped while a request is in flight', async () => {
    vi.useFakeTimers()
    let calls = 0
    let resolveTask!: () => void

    const stop = startConditionalPoller(1000, async () => {
      calls += 1
      await new Promise<void>((resolve) => {
        resolveTask = resolve
      })
    })

    await vi.advanceTimersByTimeAsync(1000)
    expect(calls).toBe(1)

    stop()
    resolveTask()
    await vi.advanceTimersByTimeAsync(10000)
    expect(calls).toBe(1)
  })

  it('keeps polling after a transient error', async () => {
    vi.useFakeTimers()
    let calls = 0

    const stop = startConditionalPoller(1000, async () => {
      calls += 1
      if (calls === 1) {
        throw new Error('network hiccup')
      }
    })

    await vi.advanceTimersByTimeAsync(1000)
    expect(calls).toBe(1)
    await vi.advanceTimersByTimeAsync(1000)
    expect(calls).toBe(2)

    stop()
  })
})

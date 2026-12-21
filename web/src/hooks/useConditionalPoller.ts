import { useEffect, useRef } from 'react'
import { startConditionalPoller } from './poller'

export function useConditionalPoller(
  enabled: boolean,
  intervalMs: number,
  task: () => void | Promise<void>,
) {
  const taskRef = useRef(task)
  taskRef.current = task

  useEffect(() => {
    if (!enabled) return
    return startConditionalPoller(intervalMs, () => taskRef.current())
  }, [enabled, intervalMs])
}

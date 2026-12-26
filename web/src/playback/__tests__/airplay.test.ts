import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  getAirPlaySnapshot,
  registerAirPlayPicker,
  setAirPlayState,
  showAirPlayPicker,
  subscribeAirPlay,
} from '../airplay'

afterEach(() => {
  registerAirPlayPicker(null)
  setAirPlayState({ available: false, active: false })
})

describe('airplay state', () => {
  it('notifies subscribers only when values actually change and keeps snapshot identity stable', () => {
    const listener = vi.fn()
    const unsubscribe = subscribeAirPlay(listener)
    const initial = getAirPlaySnapshot()

    // No-op update keeps identical snapshot reference and skips notification.
    setAirPlayState({ available: false, active: false })
    expect(getAirPlaySnapshot()).toBe(initial)
    expect(listener).not.toHaveBeenCalled()

    setAirPlayState({ available: true })
    const availableSnap = getAirPlaySnapshot()
    expect(availableSnap).toEqual({ available: true, active: false })
    expect(availableSnap).not.toBe(initial)
    expect(listener).toHaveBeenCalledTimes(1)

    // Same partial value again is a no-op.
    setAirPlayState({ available: true })
    expect(getAirPlaySnapshot()).toBe(availableSnap)
    expect(listener).toHaveBeenCalledTimes(1)

    setAirPlayState({ active: true })
    expect(getAirPlaySnapshot()).toEqual({ available: true, active: true })
    expect(listener).toHaveBeenCalledTimes(2)

    unsubscribe()
    setAirPlayState({ available: false, active: false })
    expect(listener).toHaveBeenCalledTimes(2)
  })

  it('registers, invokes, and clears the AirPlay picker handler', () => {
    const picker = vi.fn()
    showAirPlayPicker()
    expect(picker).not.toHaveBeenCalled()

    registerAirPlayPicker(picker)
    showAirPlayPicker()
    expect(picker).toHaveBeenCalledTimes(1)

    registerAirPlayPicker(null)
    showAirPlayPicker()
    expect(picker).toHaveBeenCalledTimes(1)
  })
})

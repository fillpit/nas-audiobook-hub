export interface AirPlayState {
  available: boolean
  active: boolean
}

let state: AirPlayState = { available: false, active: false }
const listeners = new Set<() => void>()
let pickerHandler: (() => void) | null = null

export function getAirPlaySnapshot(): AirPlayState {
  return state
}

export function subscribeAirPlay(listener: () => void): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export function setAirPlayState(partial: Partial<AirPlayState>): void {
  const nextAvailable = partial.available ?? state.available
  const nextActive = partial.active ?? state.active
  if (nextAvailable === state.available && nextActive === state.active) {
    return
  }
  state = { available: nextAvailable, active: nextActive }
  for (const listener of listeners) {
    listener()
  }
}

export function registerAirPlayPicker(fn: (() => void) | null): void {
  pickerHandler = fn
}

export function showAirPlayPicker(): void {
  pickerHandler?.()
}

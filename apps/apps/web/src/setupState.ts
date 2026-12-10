import { useSyncExternalStore } from "react"

// Whether ~/apps is installed in the open repository: until it is, the
// link opens over no kind, since listing a kind the repository does not
// declare is refused.
let installed = false
const listeners = new Set<() => void>()

export function setPackageInstalled(value: boolean): void {
  if (installed === value) return
  installed = value
  for (const fn of listeners) fn()
}

export function usePackageInstalled(): boolean {
  return useSyncExternalStore(
    (fn) => {
      listeners.add(fn)
      return () => listeners.delete(fn)
    },
    () => installed
  )
}

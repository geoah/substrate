import { type RefObject, useEffect, useState } from "react"

/** Measures an element's rendered CSS width via ResizeObserver so layouts and
 * tables adapt to real pane space inside `<SidebarInset>` rather than `window`
 * alone. Returns `null` before measurement or when `ResizeObserver` is absent. */
export function useContainerWidth(
  ref: RefObject<HTMLElement | null>
): number | null {
  const [width, setWidth] = useState<number | null>(null)
  useEffect(() => {
    const el = ref.current
    if (!el || typeof ResizeObserver === "undefined") return
    const measure = () => {
      const w = el.getBoundingClientRect().width
      if (w > 0) setWidth(Math.round(w))
    }
    measure()
    const ro = new ResizeObserver((entries) => {
      const w = entries[0]?.contentRect.width
      if (typeof w === "number" && w > 0) setWidth(Math.round(w))
    })
    ro.observe(el)
    return () => ro.disconnect()
  }, [ref])
  return width
}

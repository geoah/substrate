/** Whether an element has come near the screen: a long table or text asks for
 * a picture's bytes only then. */

import { useCallback, useState } from "react"

export function useSeen(): [
  ref: (el: HTMLElement | null) => (() => void) | undefined,
  seen: boolean,
] {
  const [seen, setSeen] = useState(typeof IntersectionObserver === "undefined")
  const ref = useCallback((el: HTMLElement | null) => {
    if (!el || typeof IntersectionObserver === "undefined") return undefined
    const watch = new IntersectionObserver(
      (entries) => {
        if (!entries.some((e) => e.isIntersecting)) return
        setSeen(true)
        watch.disconnect()
      },
      { rootMargin: "300px" }
    )
    watch.observe(el)
    return () => watch.disconnect()
  }, [])
  return [ref, seen]
}

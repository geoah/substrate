/** An `<img>` drawn from bytes in memory. Reading a blob takes the session's
 * token, which an `<img src>` cannot carry, so the bytes are fetched first,
 * and their address lives as long as the element does. */

import { useCallback, type ComponentProps } from "react"

export function BytesImage({
  bytes,
  alt,
  ...rest
}: { bytes: Blob; alt: string } & Omit<
  ComponentProps<"img">,
  "src" | "ref" | "alt"
>) {
  const draw = useCallback(
    (img: HTMLImageElement | null) => {
      if (!img) return undefined
      const url = URL.createObjectURL(bytes)
      img.src = url
      return () => URL.revokeObjectURL(url)
    },
    [bytes]
  )
  return <img ref={draw} alt={alt} {...rest} />
}

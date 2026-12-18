import type { SubstrateClient } from "@substrate/client"
import { defineComponent } from "@openuidev/react-lang"
import { ImageOff } from "lucide-react"
import { useEffect, useRef, useState, type RefObject } from "react"
import { z } from "zod/v4"
import { useAppRuntime } from "./shared"

const radius = z.union([z.enum(["sm", "md", "lg", "xl", "full"]), z.number()])

// The page library's own Image, key for key, so a program written for it
// reads the same: a program's arguments are positional.
const ImageSchema = z.object({
  // A record without a picture holds null here, and draws the placeholder.
  src: z.string().nullable(),
  alt: z.string(),
  aspectRatio: z.number().optional(),
  radius: radius.optional(),
  fit: z.enum(["cover", "contain"]).optional(),
})

const RADIUS: Readonly<Record<string, string>> = {
  sm: "6px",
  md: "10px",
  lg: "12px",
  xl: "14px",
  full: "9999px",
}

// One fetch per address for as long as the page lives: a list draws the
// same cover in its row and in its details, and a rerender must not ask
// again. The object URLs are the page's to keep.
const fetched = new WeakMap<SubstrateClient, Map<string, Promise<string>>>()

// A browser opens six connections to one server, and a picture's fetch
// holds one for as long as the substrate takes to get it from the other
// site. A list of a hundred covers asked for at once left none for the
// save of the program that drew it, which then waited ten seconds. So
// pictures are fetched a few at a time, and only once they are near the
// screen (useNear).
const AT_ONCE = 3
let running = 0
const waiting: (() => void)[] = []

function turn<T>(work: () => Promise<T>): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const start = () => {
      running++
      work()
        .then(resolve, reject)
        .finally(() => {
          running--
          waiting.shift()?.()
        })
    }
    if (running < AT_ONCE) start()
    else waiting.push(start)
  })
}

/** An image on another site, fetched by the owner's substrate
 * (`GET /api/v1/images?url=`), so that site sees the substrate and never
 * the owner's browser. Rejects for an address the substrate does not
 * answer an image for. */
export function proxied(client: SubstrateClient, url: string): Promise<string> {
  let mine = fetched.get(client)
  if (!mine) {
    mine = new Map<string, Promise<string>>()
    fetched.set(client, mine)
  }
  const kept = mine
  let got = kept.get(url)
  if (!got) {
    got = turn(() =>
      client
        .send("GET", "api/v1/images", { query: { url } })
        .then((res) => res.blob())
        .then((blob) => URL.createObjectURL(blob))
    )
    kept.set(url, got)
    // A failure is not kept: the next draw asks again.
    got.catch(() => kept.delete(url))
  }
  return got
}

/** Whether an element has come within a screen's reach of the window, and
 * true from then on. Where the browser cannot say, it has. */
function useNear(ref: RefObject<Element | null>): boolean {
  const [near, setNear] = useState(
    () => typeof IntersectionObserver === "undefined"
  )
  useEffect(() => {
    const el = ref.current
    if (near || !el) return
    const seen = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) setNear(true)
      },
      { rootMargin: "600px 0px" }
    )
    seen.observe(el)
    return () => seen.disconnect()
  }, [near, ref])
  return near
}

/** What to hand an `<img>` for an address a record holds, or null while
 * it loads and when there is nothing to draw. */
export function useImageSource(
  src: string | null | undefined,
  /** Whether to ask for it yet: a picture far below the screen waits. */
  wanted = true
): string | null {
  const { client, allowRemoteImages = true, isRecordImageUrl } = useAppRuntime()
  const address = typeof src === "string" ? src.trim() : ""
  const inline = /^(data:image\/|blob:)/i.test(address)
  const remote = /^https:\/\//i.test(address)
  const canProxyRemote =
    remote &&
    Boolean(client) &&
    allowRemoteImages &&
    Boolean(isRecordImageUrl?.(address))
  // With no substrate (the gallery) there is no one to fetch it but the
  // browser; with one, the browser never asks another site.
  const direct = inline || (remote && !client && allowRemoteImages)
  const [loaded, setLoaded] = useState<{ for: string; url: string } | null>(
    null
  )
  useEffect(() => {
    if (!client || !canProxyRemote || direct || !wanted) return
    let live = true
    proxied(client, address).then(
      (url) => live && setLoaded({ for: address, url }),
      () => live && setLoaded(null)
    )
    return () => {
      live = false
    }
  }, [client, address, canProxyRemote, direct, wanted])
  if (direct) return address
  if (!canProxyRemote) return null
  return loaded?.for === address ? loaded.url : null
}

export const Image = defineComponent({
  name: "Image",
  props: ImageSchema,
  description:
    "A picture at an address a record holds, fetched through the owner's substrate. Never invent an address; an absent or failing one draws a placeholder. aspectRatio is width over height (default 1.5): 0.66 for a cover or a poster, 1 for a square.",
  component: function ImageView({ props }) {
    const frame = useRef<HTMLSpanElement>(null)
    const source = useImageSource(props.src, useNear(frame))
    const [failed, setFailed] = useState<string | null>(null)
    const ratio = Math.min(5, Math.max(0.2, props.aspectRatio ?? 1.5))
    const round =
      typeof props.radius === "number"
        ? `${props.radius}px`
        : RADIUS[props.radius ?? "md"]
    const shown = source !== null && failed !== source
    return (
      <span
        ref={frame}
        className="sa-image"
        style={{ aspectRatio: String(ratio), borderRadius: round }}
        role={shown ? undefined : "img"}
        aria-label={shown ? undefined : props.alt}
      >
        {shown ? (
          <img
            src={source}
            alt={props.alt}
            loading="lazy"
            decoding="async"
            style={{ objectFit: props.fit ?? "cover" }}
            onError={() => setFailed(source)}
          />
        ) : (
          <ImageOff className="sa-image-empty" size={18} aria-hidden />
        )}
      </span>
    )
  },
})

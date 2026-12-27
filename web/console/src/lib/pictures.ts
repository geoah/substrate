/** Which stored files the console draws as pictures, and their bytes. The
 * bytes decide, never the name or the media type an upload claimed: only the
 * five raster formats below are drawn, the ones the image proxy serves
 * (`imageTypes` in internal/api/images.go). An SVG can carry script and is a
 * file like any other, shown by name and downloaded. */

import { queryOptions } from "@tanstack/react-query"

import { fetchBlob, fetchWebPicture, heldBlobBytes } from "@/lib/api/blobs"
import { essence } from "@/lib/media-types"

export const PICTURE_TYPES = [
  "image/png",
  "image/jpeg",
  "image/gif",
  "image/webp",
  "image/avif",
]

/** The media type of a picture the console draws, or undefined. */
export function pictureType(bytes: ArrayBuffer): string | undefined {
  const head = new Uint8Array(bytes, 0, Math.min(bytes.byteLength, 64))
  const text = (from: number, to: number) =>
    String.fromCharCode(...head.subarray(from, to))
  if (head[0] === 0x89 && text(1, 8) === "PNG\r\n\x1a\n") return "image/png"
  if (head[0] === 0xff && head[1] === 0xd8 && head[2] === 0xff)
    return "image/jpeg"
  if (/^GIF8[79]a$/.test(text(0, 6))) return "image/gif"
  if (text(0, 4) === "RIFF" && text(8, 12) === "WEBP") return "image/webp"
  if (text(4, 8) === "ftyp") {
    // The box opens with its own size; the brands fill the rest of it.
    const brands = text(8, Math.min(head[3], 64))
    if (/^(?:.{4})*?avi[fs]/s.test(brands)) return "image/avif"
  }
  return undefined
}

/** Whether a manifest may name a picture: its type is one of the five, or it
 * says none and only the bytes can tell. */
export function maybePicture(blob: { mediaType?: string }): boolean {
  const type = essence(blob.mediaType)
  return (
    !type || type === "application/octet-stream" || PICTURE_TYPES.includes(type)
  )
}

async function pictureBytes(
  digest: string,
  signal?: AbortSignal
): Promise<Blob | null> {
  const held = heldBlobBytes(digest)
  const bytes = held
    ? await held.arrayBuffer()
    : await fetchBlob(digest, signal)
  const type = pictureType(bytes)
  return type ? new Blob([bytes], { type }) : null
}

/** A stored picture's bytes under the type they really are, or null when the
 * file is not one the console draws. */
export function pictureQueryOptions(digest: string) {
  return queryOptions({
    queryKey: ["picture", digest],
    queryFn: ({ signal }) => pictureBytes(digest, signal),
    staleTime: Infinity,
    gcTime: 5 * 60_000,
  })
}

export type Picture = { alt: string } & ({ digest: string } | { href: string })

export function sourceQueryOptions(source: Picture) {
  if ("digest" in source) return pictureQueryOptions(source.digest)
  return queryOptions({
    queryKey: ["web-picture", source.href],
    queryFn: async ({ signal }) => {
      const bytes = await fetchWebPicture(source.href, signal)
      const type = pictureType(bytes)
      return type ? new Blob([bytes], { type }) : null
    },
    staleTime: 5 * 60_000,
    gcTime: 60_000,
  })
}

/** The largest file a thumbnail is made from: a table of pictures reads every
 * one of them whole. */
export const THUMBNAIL_SOURCE_BYTES = 16 << 20
/** The long side of a thumbnail, twice the largest it is drawn at. */
const THUMBNAIL_PX = 256
const THUMBNAILS_AT_ONCE = 4

let running = 0
const queued: (() => void)[] = []

async function inTurn<T>(work: () => Promise<T>): Promise<T> {
  if (running >= THUMBNAILS_AT_ONCE)
    await new Promise<void>((go) => queued.push(go))
  else running++
  try {
    return await work()
  } finally {
    const next = queued.shift()
    if (next) next()
    else running--
  }
}

/** A stored picture made small, so a page of them keeps kilobytes in memory
 * and not the photographs. Null when the file is not a picture. */
export function thumbnailQueryOptions(digest: string) {
  return queryOptions({
    queryKey: ["thumbnail", digest],
    queryFn: ({ signal }) =>
      inTurn(async () => {
        signal.throwIfAborted()
        const picture = await pictureBytes(digest, signal)
        return picture && smaller(picture)
      }),
    staleTime: Infinity,
    gcTime: 10 * 60_000,
  })
}

async function smaller(picture: Blob): Promise<Blob> {
  let bitmap: ImageBitmap
  try {
    bitmap = await createImageBitmap(picture)
  } catch {
    // The browser draws what it can, or says the picture is broken.
    return picture
  }
  try {
    const scale = THUMBNAIL_PX / Math.max(bitmap.width, bitmap.height)
    if (scale >= 1) return picture
    const canvas = document.createElement("canvas")
    canvas.width = Math.max(1, Math.round(bitmap.width * scale))
    canvas.height = Math.max(1, Math.round(bitmap.height * scale))
    canvas
      .getContext("2d")
      ?.drawImage(bitmap, 0, 0, canvas.width, canvas.height)
    return await new Promise((resolve) =>
      canvas.toBlob((small) => resolve(small ?? picture), "image/webp", 0.85)
    )
  } finally {
    bitmap.close()
  }
}

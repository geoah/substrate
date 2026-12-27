import { useEffect, useRef, useState, type ClipboardEvent } from "react"

// Check the file signature before showing a stored image. Never render SVG.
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

export const chatPictureLimit = 4
export const chatPictureBytes = 4 << 20

// A camera photo can exceed the model's limits. Keep small screenshots
// lossless and let the browser downsample large photos before uploading.
export async function prepareChatPicture(file: File): Promise<Blob> {
  const type = pictureType(await file.slice(0, 64).arrayBuffer())
  if (!type && !/^image\/hei[cf]$/.test(file.type))
    throw new Error("Choose a photo or screenshot.")
  if (
    file.size <= chatPictureBytes &&
    (type === "image/png" || type === "image/jpeg" || type === "image/gif")
  )
    return file
  const bitmap = await createImageBitmap(file)
  try {
    const scale = Math.min(1, 2048 / Math.max(bitmap.width, bitmap.height))
    const canvas = document.createElement("canvas")
    canvas.width = Math.max(1, Math.round(bitmap.width * scale))
    canvas.height = Math.max(1, Math.round(bitmap.height * scale))
    const ctx = canvas.getContext("2d")
    if (!ctx) throw new Error("Couldn’t resize this photo.")
    ctx.fillStyle = "white"
    ctx.fillRect(0, 0, canvas.width, canvas.height)
    ctx.drawImage(bitmap, 0, 0, canvas.width, canvas.height)
    return await new Promise<Blob>((resolve, reject) =>
      canvas.toBlob(
        (blob) =>
          blob && blob.size <= chatPictureBytes
            ? resolve(blob)
            : reject(new Error("Choose a smaller photo.")),
        "image/jpeg",
        0.86
      )
    )
  } finally {
    bitmap.close()
  }
}

export const chatPictureAccept =
  "image/png,image/jpeg,image/gif,image/webp,image/avif,image/heic,image/heif"

// The host owns the draft and chooses when to upload. A change of
// conversation must not commit a late result into another draft.
export function useChatPictures<T>({
  images,
  change,
  store,
  keyOf,
  scope,
  discard,
}: {
  images: readonly T[]
  change?: (images: T[]) => void
  store: (bytes: Blob, name: string, type: string) => Promise<T>
  keyOf: (item: T) => string
  scope?: string
  discard?: (newItems: T[]) => void
}) {
  const input = useRef<HTMLInputElement>(null)
  const active = useRef<symbol | undefined>(undefined)
  const [uploading, setUploading] = useState(false)
  const [error, setError] = useState("")
  const [draft, setDraft] = useState(scope)
  if (draft !== scope) {
    setDraft(scope)
    setError("")
    setUploading(false)
  }
  useEffect(() => {
    return () => {
      active.current = undefined
    }
  }, [scope])
  async function add(files: File[]) {
    if (!change || active.current || !files.length) return
    setError("")
    if (images.length + files.length > chatPictureLimit) {
      setError("Send up to four pictures at a time.")
      return
    }
    const token = Symbol()
    active.current = token
    setUploading(true)
    const next = [...images]
    try {
      for (const file of files) {
        const bytes = await prepareChatPicture(file)
        const type = pictureType(await bytes.slice(0, 64).arrayBuffer())
        if (!type) throw new Error("Choose a photo or screenshot.")
        if (active.current !== token) return
        const item = await store(
          bytes,
          bytes === file ? file.name : "Photo.jpg",
          type
        )
        if (!next.some((prior) => keyOf(prior) === keyOf(item))) next.push(item)
        if (active.current !== token) return
      }
    } catch (cause) {
      if (active.current === token)
        setError(
          cause instanceof Error
            ? cause.message
            : "Couldn’t attach this picture. Try again."
        )
    } finally {
      if (active.current !== token) discard?.(next.slice(images.length))
      else {
        active.current = undefined
        setUploading(false)
        if (next.length !== images.length) change(next)
      }
    }
  }
  return {
    uploading,
    error,
    disabled: !change || uploading || images.length >= chatPictureLimit,
    pick: () => input.current?.click(),
    remove: (i: number) => {
      if (!change || active.current) return
      change(images.filter((_, index) => index !== i))
      discard?.([images[i]])
      setError("")
    },
    onPaste: (e: ClipboardEvent) => {
      const files = Array.from(e.clipboardData.files).filter((f) =>
        f.type.startsWith("image/")
      )
      if (!change || !files.length) return
      e.preventDefault()
      void add(files)
    },
    input: change && (
      <input
        ref={input}
        type="file"
        multiple
        accept={chatPictureAccept}
        hidden
        onChange={(e) => {
          void add(Array.from(e.target.files ?? []))
          e.target.value = ""
        }}
      />
    ),
  }
}

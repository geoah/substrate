import { useEffect, useRef, useState } from "react"
import { ImagePlusIcon, XIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { StoredPicture } from "@/components/media/picture"
import { holdBlob, putBlob, releaseHeldBlobs } from "@/lib/api/blobs"
import { sessionRequest } from "@/lib/api/session"
import { pictureType } from "@/lib/pictures"

const MAX_IMAGES = 4
const MAX_BYTES = 4 << 20

// A camera photo can exceed the model's limits. Keep small screenshots
// lossless and let the browser downsample large photos before uploading.
async function prepare(file: File): Promise<Blob> {
  const type = pictureType(await file.slice(0, 64).arrayBuffer())
  if (!type && !/^image\/hei[cf]$/.test(file.type))
    throw new Error("Choose a photo or screenshot.")
  if (
    file.size <= MAX_BYTES &&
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
          blob && blob.size <= MAX_BYTES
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

export function useChatImages(
  images: string[],
  change?: (images: string[]) => void
) {
  const input = useRef<HTMLInputElement>(null)
  const mounted = useRef(false)
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])
  const [uploading, setUploading] = useState(false)
  const [error, setError] = useState("")
  async function add(files: File[]) {
    if (!change || uploading || !files.length) return
    setError("")
    if (images.length + files.length > MAX_IMAGES) {
      setError("Send up to four pictures at a time.")
      return
    }
    const session = sessionRequest()
    setUploading(true)
    const next = [...images]
    try {
      for (const file of files) {
        const bytes = await prepare(file)
        session.check()
        const meta = {
          name: bytes === file ? file.name : "Photo.jpg",
          mediaType: pictureType(await bytes.slice(0, 64).arrayBuffer()),
        }
        session.check()
        const { digest } = await putBlob(bytes, meta)
        session.check()
        if (!mounted.current) return
        holdBlob(digest, bytes, meta)
        if (!next.includes(digest)) next.push(digest)
      }
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : "Couldn’t attach this picture. Try again."
      )
    } finally {
      if (!mounted.current)
        releaseHeldBlobs({ images: next.slice(images.length) })
      else if (session.active()) {
        change(next)
        setUploading(false)
      }
    }
  }
  return {
    uploading,
    add,
    picker: change && (
      <>
        <input
          ref={input}
          type="file"
          multiple
          accept="image/png,image/jpeg,image/gif,image/webp,image/avif,image/heic,image/heif"
          hidden
          onChange={(e) => {
            void add(Array.from(e.target.files ?? []))
            e.target.value = ""
          }}
        />
        <Button
          variant="ghost"
          size="icon-sm"
          className="rounded-xl [@media(pointer:coarse)]:size-10"
          aria-label="Attach pictures"
          title="Attach pictures"
          disabled={uploading || images.length >= MAX_IMAGES}
          onClick={() => input.current?.click()}
        >
          <ImagePlusIcon />
        </Button>
      </>
    ),
    previews: (
      <>
        {images.length > 0 && (
          <div className="flex flex-wrap gap-2">
            {images.map((digest, i) => (
              <div
                key={digest}
                className="relative size-16 overflow-hidden rounded-lg border bg-panel [&_img]:size-16 [&_img]:object-cover"
              >
                <StoredPicture
                  digest={digest}
                  alt={`Attachment ${i + 1}`}
                  opens={false}
                />
                <Button
                  variant="outline"
                  size="icon-sm"
                  className="absolute top-0 right-0 rounded-full bg-background"
                  aria-label={`Remove picture ${i + 1}`}
                  disabled={uploading || !change}
                  onClick={() => {
                    change?.(images.filter((id) => id !== digest))
                    releaseHeldBlobs({ digest })
                    setError("")
                  }}
                >
                  <XIcon />
                </Button>
              </div>
            ))}
          </div>
        )}
        {uploading && (
          <span role="status" className="text-sm text-muted-foreground">
            Attaching pictures…
          </span>
        )}
        {error && (
          <span role="alert" className="text-sm text-destructive">
            {error}
          </span>
        )}
      </>
    ),
  }
}

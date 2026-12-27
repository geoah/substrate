import { useChatPictures } from "@substrate/chat"
import { ImagePlusIcon, XIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { StoredPicture } from "@/components/media/picture"
import { holdBlob, putBlob, releaseHeldBlobs } from "@/lib/api/blobs"
import { sessionRequest } from "@/lib/api/session"
export function useChatImages(
  images: string[],
  change?: (images: string[]) => void
) {
  const session = sessionRequest()
  const pictures = useChatPictures({
    images,
    change:
      change &&
      ((next: string[]) => {
        if (session.active()) change(next)
      }),
    keyOf: (digest) => digest,
    store: async (bytes, name, mediaType) => {
      session.check()
      const meta = { name, mediaType }
      const { digest } = await putBlob(bytes, meta)
      session.check()
      holdBlob(digest, bytes, meta)
      return digest
    },
    discard: (images) => releaseHeldBlobs({ images }),
  })
  const { error, uploading } = pictures
  return {
    uploading,
    onPaste: pictures.onPaste,
    picker: change && (
      <>
        {pictures.input}
        <Button
          variant="ghost"
          size="icon-sm"
          className="rounded-xl [@media(pointer:coarse)]:size-10"
          aria-label="Attach pictures"
          title="Attach pictures"
          disabled={pictures.disabled}
          onClick={pictures.pick}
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
                  onClick={() => pictures.remove(i)}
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

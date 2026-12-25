/** A stored picture, drawn: whole inside text (`StoredPicture`), small in a
 * table or a list (`Thumbnail`), and full size in a dialog either one opens.
 * A file the console does not draw (lib/pictures.ts) reads as its name with a
 * download, wherever it is named. */

import { useState, type ReactNode } from "react"
import { useQuery } from "@tanstack/react-query"
import { FileIcon, ImageOffIcon } from "lucide-react"

import { BlobChip } from "@/components/ink/blob-chip"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { ApiError, type BlobInfo } from "@/lib/api/types"
import { byteSize } from "@/lib/ink-record"
import {
  THUMBNAIL_SOURCE_BYTES,
  maybePicture,
  pictureQueryOptions,
  thumbnailQueryOptions,
} from "@/lib/pictures"
import { cn } from "@/lib/utils"
import { BytesImage } from "./bytes-image"
import { useBlobInfo } from "./use-blob-info"
import { useSeen } from "./use-seen"

/** A stored file named by its digest: its chip, under the name its manifest
 * says, or `name` while that is unknown. */
export function StoredFile({
  digest,
  name,
}: {
  digest: string
  name?: string
}) {
  const { info, missing } = useBlobInfo(digest)
  if (missing) {
    return (
      <span className="inline-flex items-center gap-1.5 text-sm text-muted-foreground">
        <FileIcon aria-hidden className="size-4 shrink-0" />
        {name || "A file"} (no longer stored)
      </span>
    )
  }
  return <BlobChip blob={info ?? { digest, status: "stored" }} label={name} />
}

/** A picture as text shows it: its own size up to the column's width. */
export function StoredPicture({
  digest,
  alt,
  opens = true,
}: {
  digest: string
  alt: string
  /** Whether a click opens it full size. Not while its text is edited. */
  opens?: boolean
}) {
  const [ref, seen] = useSeen()
  const [large, setLarge] = useState(false)
  const picture = useQuery({ ...pictureQueryOptions(digest), enabled: seen })
  const [broken, setBroken] = useState(false)

  if (picture.data === null) return <StoredFile digest={digest} name={alt} />
  if (picture.isError || broken) {
    const gone =
      picture.error instanceof ApiError && picture.error.status === 404
    return (
      <span
        role="img"
        aria-label={alt || "Picture"}
        className="inline-flex max-w-full items-center gap-2 rounded-md border border-dashed px-3 py-2 text-sm text-muted-foreground"
      >
        <ImageOffIcon aria-hidden className="size-4 shrink-0" />
        <span className="min-w-0">
          {alt && <span className="font-medium">{alt}: </span>}
          {gone
            ? "this picture is no longer stored"
            : broken
              ? "this picture could not be drawn"
              : "this picture did not load"}
        </span>
      </span>
    )
  }
  if (!picture.data) {
    return (
      <span
        ref={ref}
        role="img"
        aria-label={alt || "Picture"}
        className="inline-block h-40 w-64 max-w-full animate-pulse rounded-md bg-hover"
      />
    )
  }
  const img = (
    <BytesImage
      bytes={picture.data}
      alt={alt}
      draggable={false}
      onError={() => setBroken(true)}
      className="block max-h-96 max-w-full rounded-md"
    />
  )
  if (!opens) return img
  return (
    <>
      <OpenButton label={alt} onOpen={() => setLarge(true)}>
        {img}
      </OpenButton>
      <PictureDialog
        digest={digest}
        name={alt || "Picture"}
        open={large}
        onOpenChange={setLarge}
      />
    </>
  )
}

/** The button around a picture that opens it. The row or the text it sits in
 * opens its editor on a click, so the click stops here. */
function OpenButton({
  label,
  onOpen,
  className,
  children,
}: {
  label: string
  onOpen: () => void
  className?: string
  children: ReactNode
}) {
  return (
    <button
      type="button"
      aria-label={`Open ${label || "picture"} full size`}
      className={cn(
        "inline-block max-w-full cursor-zoom-in rounded-md outline-none focus-visible:ring-2 focus-visible:ring-ring",
        className
      )}
      onClick={(e) => {
        e.stopPropagation()
        onOpen()
      }}
    >
      {children}
    </button>
  )
}

function PictureDialog({
  digest,
  name,
  open,
  onOpenChange,
}: {
  digest: string
  name: string
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  return (
    // React hands a dialog's clicks and keys to the row that rendered it.
    <span
      className="contents"
      onClick={(e) => e.stopPropagation()}
      onKeyDown={(e) => e.stopPropagation()}
    >
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent className="w-auto sm:max-w-[min(72rem,calc(100%-2rem))]">
          <DialogHeader className="pr-8">
            <DialogTitle className="break-words">{name}</DialogTitle>
            <DialogDescription render={<div />}>
              <StoredFile digest={digest} />
            </DialogDescription>
          </DialogHeader>
          {open && <LargePicture digest={digest} alt={name} />}
        </DialogContent>
      </Dialog>
    </span>
  )
}

function LargePicture({ digest, alt }: { digest: string; alt: string }) {
  const picture = useQuery(pictureQueryOptions(digest))
  if (picture.isError)
    return <p className="text-destructive">This picture did not load.</p>
  return picture.data ? (
    <BytesImage
      bytes={picture.data}
      alt={alt}
      className="mx-auto max-h-[calc(100dvh-10rem)] max-w-full rounded-md object-contain"
    />
  ) : (
    <div className="h-64 w-96 max-w-full animate-pulse rounded-md bg-hover" />
  )
}

/** A picture made small and cropped to a square, or, for a file that is none,
 * `fallback`. */
export function Thumbnail({
  blob,
  opens = false,
  className,
  fallback,
}: {
  blob: BlobInfo
  opens?: boolean
  className?: string
  fallback: ReactNode
}) {
  const [ref, seen] = useSeen()
  const [large, setLarge] = useState(false)
  const [broken, setBroken] = useState(false)
  const drawn =
    blob.status === "stored" &&
    maybePicture(blob) &&
    blob.size <= THUMBNAIL_SOURCE_BYTES
  const thumbnail = useQuery({
    ...thumbnailQueryOptions(blob.digest),
    enabled: drawn && seen,
  })
  if (!drawn || broken || thumbnail.isError || thumbnail.data === null)
    return fallback
  const name = blob.name ?? "Picture"
  const box = cn("size-8 shrink-0 rounded border object-cover", className)
  const picture = thumbnail.data ? (
    <BytesImage
      bytes={thumbnail.data}
      alt={name}
      title={opens ? undefined : `${name}, ${byteSize(blob.size)}`}
      draggable={false}
      onError={() => setBroken(true)}
      className={cn("bg-panel", box)}
    />
  ) : (
    <span
      ref={ref}
      role="img"
      aria-label={name}
      className={cn("inline-block animate-pulse bg-hover", box)}
    />
  )
  if (!opens) return picture
  return (
    <>
      <OpenButton label={name} onOpen={() => setLarge(true)}>
        {picture}
      </OpenButton>
      <PictureDialog
        digest={blob.digest}
        name={name}
        open={large}
        onOpenChange={setLarge}
      />
    </>
  )
}

/** A stored picture, drawn: whole inside text (`StoredPicture`), small in a
 * table or a list (`Thumbnail`), and full size in a dialog either one opens.
 * A file the console does not draw (lib/pictures.ts) reads as its name with a
 * download, wherever it is named. */

import {
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
  type TouchList,
} from "react"
import { useQuery } from "@tanstack/react-query"
import {
  FileIcon,
  ImageOffIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  ZoomInIcon,
  ZoomOutIcon,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { ExternalLink } from "@/components/external-link"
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
  type Picture,
  sourceQueryOptions,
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
  return <PictureGallery pictures={[{ digest, alt }]} opens={opens} />
}

export function PictureGallery({
  pictures,
  opens = true,
}: {
  pictures: Picture[]
  opens?: boolean
}) {
  const [index, setIndex] = useState<number | null>(null)
  const many = pictures.length > 1
  const selected = index === null ? undefined : pictures[index]
  return (
    <>
      <span
        className={
          many
            ? cn(
                "my-1 grid w-full min-w-0 grid-cols-2 gap-1.5",
                pictures.length > 2 && "sm:grid-cols-3"
              )
            : "inline-block max-w-full align-middle"
        }
      >
        {pictures.map((picture, i) => (
          <GalleryItem
            key={("href" in picture ? picture.href : picture.digest) + i}
            picture={picture}
            many={many}
            onOpen={opens ? () => setIndex(i) : undefined}
          />
        ))}
      </span>
      {selected && index !== null && (
        <PictureDialog
          picture={selected}
          index={index}
          count={pictures.length}
          onPick={setIndex}
        />
      )}
    </>
  )
}

function GalleryItem({
  picture,
  many,
  onOpen,
}: {
  picture: Picture
  many: boolean
  onOpen?: () => void
}) {
  const [ref, seen] = useSeen()
  const [broken, setBroken] = useState(false)
  const query = useQuery({ ...sourceQueryOptions(picture), enabled: seen })
  const alt = picture.alt || "Picture"
  if (query.data === null && "digest" in picture)
    return <StoredFile digest={picture.digest} name={picture.alt} />
  if (query.isError || broken || query.data === null) {
    const gone =
      query.error instanceof ApiError &&
      query.error.status === 404 &&
      "digest" in picture
    return (
      <span className="inline-flex min-w-0 items-center gap-2 rounded-md border border-dashed p-2 text-sm text-muted-foreground">
        <ImageOffIcon aria-hidden className="size-4 shrink-0" />
        <span>
          {alt} {gone ? "is no longer stored" : "couldn’t load"}.{" "}
          {"href" in picture ? (
            <ExternalLink href={picture.href} nofollow className="underline">
              Open source
            </ExternalLink>
          ) : (
            !gone && (
              <button
                type="button"
                className="underline"
                onClick={() => {
                  setBroken(false)
                  void query.refetch()
                }}
              >
                Retry
              </button>
            )
          )}
        </span>
      </span>
    )
  }
  const box = many
    ? "aspect-[4/3] w-full object-cover"
    : "max-h-96 max-w-full object-contain"
  if (!query.data)
    return (
      <span
        ref={ref}
        role="img"
        aria-label={alt}
        className={cn(
          "inline-block animate-pulse rounded-md bg-hover",
          many ? box : "h-40 w-64 max-w-full"
        )}
      />
    )
  const img = (
    <BytesImage
      bytes={query.data}
      alt={picture.alt}
      draggable={false}
      onError={() => setBroken(true)}
      className={cn("block rounded-md", box)}
    />
  )
  if (!onOpen) return img
  return (
    <OpenButton
      className={many ? "w-full min-w-0 self-start" : undefined}
      label={picture.alt}
      onOpen={onOpen}
    >
      {img}
    </OpenButton>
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

function fingerDistance(touches: TouchList) {
  if (touches.length !== 2) return 0
  const [a, b] = [touches[0], touches[1]]
  return Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY)
}

function PictureDialog({
  picture,
  index,
  count,
  onPick,
}: {
  picture: Picture
  index: number
  count: number
  onPick: (i: number | null) => void
}) {
  const [zoom, setZoom] = useState(1)
  const viewport = useRef<HTMLDivElement>(null)
  const previousZoom = useRef(1)
  const pinch = useRef<{ scale: number; x: number; y: number } | null>(null)
  // Anchor the picture at the pinch midpoint, or the centre for the buttons.
  useLayoutEffect(() => {
    const el = viewport.current
    if (!el) return
    const ratio = zoom / previousZoom.current
    previousZoom.current = zoom
    const x = pinch.current?.x ?? el.clientWidth / 2
    const y = pinch.current?.y ?? el.clientHeight / 2
    el.scrollLeft = (el.scrollLeft + x) * ratio - x
    el.scrollTop = (el.scrollTop + y) * ratio - y
  }, [zoom])
  const query = useQuery(sourceQueryOptions(picture))
  const name = picture.alt || "Picture"
  function move(step: number) {
    setZoom(1)
    onPick((index + count + step) % count)
  }
  return (
    <span
      className="contents"
      onClick={(e) => e.stopPropagation()}
      onKeyDown={(e) => {
        e.stopPropagation()
        if (count > 1 && e.key === "ArrowRight") move(1)
        if (count > 1 && e.key === "ArrowLeft") move(-1)
      }}
    >
      <Dialog
        open
        onOpenChange={(open) => {
          if (!open) onPick(null)
        }}
      >
        <DialogContent className="flex h-[min(90dvh,60rem)] flex-col gap-3 sm:max-w-[min(72rem,calc(100%-2rem))]">
          <DialogHeader className="pr-9">
            <DialogTitle className="line-clamp-2 wrap-anywhere">
              {name}
            </DialogTitle>
            <DialogDescription render={<div />}>
              {"digest" in picture ? (
                <StoredFile digest={picture.digest} />
              ) : (
                <ExternalLink
                  href={picture.href}
                  nofollow
                  className="underline"
                >
                  {new URL(picture.href).hostname}
                </ExternalLink>
              )}
            </DialogDescription>
          </DialogHeader>
          <div
            key={index}
            ref={viewport}
            style={{ touchAction: "pan-x pan-y" }}
            onTouchStart={({ touches, currentTarget }) => {
              const distance = fingerDistance(touches)
              if (!distance) return
              const rect = currentTarget.getBoundingClientRect()
              pinch.current = {
                scale: zoom / distance,
                x: (touches[0].clientX + touches[1].clientX) / 2 - rect.left,
                y: (touches[0].clientY + touches[1].clientY) / 2 - rect.top,
              }
            }}
            onTouchMove={({ touches }) => {
              const distance = fingerDistance(touches)
              if (pinch.current && distance)
                setZoom(
                  Math.min(8, Math.max(1, pinch.current.scale * distance))
                )
            }}
            onTouchEnd={() => {
              pinch.current = null
            }}
            onTouchCancel={() => {
              pinch.current = null
            }}
            className="min-h-0 flex-1 overflow-auto overscroll-contain rounded-md bg-panel"
          >
            {query.data ? (
              <BytesImage
                bytes={query.data}
                alt={name}
                style={{ width: zoom * 100 + "%", height: zoom * 100 + "%" }}
                className="max-w-none object-contain"
              />
            ) : (
              <p role="status">
                {query.isPending
                  ? "Loading picture…"
                  : "This picture could not load."}
              </p>
            )}
          </div>
          <div className="flex items-center justify-center gap-1">
            {count > 1 && (
              <>
                <Button
                  size="icon"
                  variant="ghost"
                  aria-label="Previous picture"
                  onClick={() => move(-1)}
                >
                  <ChevronLeftIcon />
                </Button>
                <span className="text-sm tabular-nums" aria-live="polite">
                  {index + 1} of {count}
                </span>
                <Button
                  size="icon"
                  variant="ghost"
                  aria-label="Next picture"
                  onClick={() => move(1)}
                >
                  <ChevronRightIcon />
                </Button>
                <span className="mx-1 h-5 border-l" />
              </>
            )}
            <Button
              size="icon"
              variant="ghost"
              aria-label="Zoom out"
              disabled={zoom === 1}
              onClick={() => setZoom(Math.max(1, zoom / 2))}
            >
              <ZoomOutIcon />
            </Button>
            <Button
              variant="ghost"
              aria-label="Fit picture"
              onClick={() => setZoom(1)}
            >
              {zoom === 1 ? "Fit" : Number(zoom.toFixed(1)) + "×"}
            </Button>
            <Button
              size="icon"
              variant="ghost"
              aria-label="Zoom in"
              disabled={zoom === 8}
              onClick={() => setZoom(Math.min(8, zoom * 2))}
            >
              <ZoomInIcon />
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </span>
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
      {large && (
        <PictureDialog
          picture={{ digest: blob.digest, alt: name }}
          index={0}
          count={1}
          onPick={() => setLarge(false)}
        />
      )}
    </>
  )
}

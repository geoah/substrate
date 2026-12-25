/** Several stored files, read: on a record page (`BlobList`), each picture a
 * tile that opens and every other file its name and a download, in the order
 * the property holds them; and in a table cell (`BlobCell`), the first few
 * pictures or the first file's name. */

import { FileIcon } from "lucide-react"

import { BlobChip } from "@/components/ink/blob-chip"
import type { BlobInfo } from "@/lib/api/types"
import { byteSize } from "@/lib/ink-record"
import { maybePicture } from "@/lib/pictures"
import { Thumbnail } from "./picture"

export function BlobTile({ blob }: { blob: BlobInfo }) {
  return (
    <Thumbnail
      blob={blob}
      opens
      className="size-24 rounded-md"
      fallback={<BlobChip blob={blob} />}
    />
  )
}

export function BlobList({ blobs }: { blobs: BlobInfo[] }) {
  return (
    <ul
      data-layout="files"
      className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2 py-1"
    >
      {blobs.map((blob, i) => (
        <li key={i} className="flex max-w-full min-w-0">
          <BlobTile blob={blob} />
        </li>
      ))}
    </ul>
  )
}

/** How many pictures a cell draws before it counts the rest. */
const CELL_PICTURES = 3

function FileName({ blob }: { blob: BlobInfo }) {
  return (
    <span
      className="inline-flex max-w-full min-w-0 items-center gap-1.5 rounded-[5px] bg-hover px-1.5 py-px"
      title={`${blob.name ?? "Unnamed file"}, ${byteSize(blob.size)}`}
    >
      <FileIcon aria-hidden className="size-3.5 shrink-0 text-faint" />
      <span className="min-w-0 truncate">{blob.name ?? "Unnamed file"}</span>
    </span>
  )
}

export function BlobCell({ blobs }: { blobs: BlobInfo[] }) {
  const pictures = blobs.filter((b) => b.mediaType && maybePicture(b))
  const shown = pictures.length
    ? pictures.slice(0, CELL_PICTURES)
    : blobs.slice(0, 1)
  const more = blobs.length - shown.length
  return (
    <span
      className="flex min-w-0 items-center gap-1"
      title={blobs.map((b) => b.name ?? "Unnamed file").join(", ")}
    >
      {shown.map((blob, i) => (
        <Thumbnail
          key={i}
          blob={blob}
          className="size-6"
          fallback={<FileName blob={blob} />}
        />
      ))}
      {more > 0 && (
        <span className="ml-0.5 shrink-0 text-xs text-faint">+{more}</span>
      )}
    </span>
  )
}

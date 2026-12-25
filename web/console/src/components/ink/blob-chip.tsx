/** A stored file in one line: its name, size and media type, and a button
 * that downloads its bytes. What a `blobref` reads as wherever no richer
 * view of it exists. Inside text (`label`) it is one unbroken piece of the
 * line: the name, the size and the button as an icon. */

import { useState } from "react"
import { DownloadIcon, FileIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { fetchBlob, saveBytes } from "@/lib/api/blobs"
import type { BlobInfo } from "@/lib/api/types"
import { byteSize } from "@/lib/ink-record"
import { cn } from "@/lib/utils"

export function BlobChip({
  blob,
  label,
}: {
  /** The manifest, its size absent while only the digest is known. */
  blob: Omit<BlobInfo, "size"> & { size?: number }
  /** What the text around it calls the file; the download keeps the file's
   * own name. */
  label?: string
}) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | undefined>()
  const inText = label !== undefined
  return (
    <span
      className={cn(
        "inline-flex min-w-0 items-center text-sm",
        inText ? "gap-x-1.5" : "flex-wrap gap-x-2 gap-y-1"
      )}
    >
      <FileIcon className="size-4 shrink-0 text-muted-foreground" />
      <span className="min-w-0 truncate">
        {label || blob.name || "Unnamed file"}
      </span>
      {blob.size !== undefined && (
        <span className="shrink-0 text-muted-foreground">
          {byteSize(blob.size)}
          {!inText && blob.mediaType ? ` · ${blob.mediaType}` : ""}
        </span>
      )}
      {blob.status === "stored" && (
        <Button
          type="button"
          variant="ghost"
          size={inText ? "icon-xs" : "xs"}
          aria-label={
            inText ? `Download ${label || blob.name || "file"}` : undefined
          }
          title={inText ? "Download" : undefined}
          disabled={busy}
          onClick={(e) => {
            // The row it sits in opens its editor on a click.
            e.stopPropagation()
            setBusy(true)
            setError(undefined)
            fetchBlob(blob.digest)
              .then((bytes) =>
                saveBytes(bytes, blob.name ?? blob.digest, blob.mediaType)
              )
              .catch((e: unknown) =>
                setError(e instanceof Error ? e.message : String(e))
              )
              .finally(() => setBusy(false))
          }}
        >
          <DownloadIcon data-icon={inText ? undefined : "inline-start"} />
          {!inText && "Download"}
        </Button>
      )}
      {blob.status !== "stored" && (
        <span className="text-muted-foreground">({blob.status})</span>
      )}
      {error && <span className="text-xs text-destructive">{error}</span>}
    </span>
  )
}

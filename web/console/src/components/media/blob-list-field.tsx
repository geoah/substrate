/** The form control for several files on one property: each file a row with
 * its picture, name and size, moved up or down and removed; files are added
 * from the picker, several at once, or dropped on the list. The form holds
 * the digests, one per line, in the order the property stores. */

import { useEffect, useRef, useState } from "react"
import {
  ArrowDownIcon,
  ArrowUpIcon,
  FileIcon,
  RotateCcwIcon,
  UploadIcon,
  XIcon,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { Spinner } from "@/components/ui/spinner"
import { holdBlob, putBlob } from "@/lib/api/blobs"
import { byteSize } from "@/lib/ink-record"
import { acceptFor, mediaTypeMatches } from "@/lib/media-types"
import type { PropSpec } from "@/lib/record-schema"
import { beginUpload, pickFiles, type Upload } from "@/lib/uploads"
import { cn } from "@/lib/utils"
import { Thumbnail } from "./picture"
import { useBlobInfo } from "./use-blob-info"

interface Sending {
  id: number
  file: File
  error?: string
  /** Refused before it was sent, so trying again changes nothing. */
  refused?: boolean
  upload?: Upload
}

const ROW =
  "flex min-h-11 items-center gap-2.5 rounded-md border border-input bg-background px-2 py-1.5 text-sm"

let ids = 0

/** Why a declaration does not take a file, by the type the browser gives it.
 * A file the browser has no type for is let through: the extension is no
 * better evidence. */
function refusal(spec: PropSpec, file: File): string | undefined {
  const declared = spec.mediaTypes ?? []
  if (!declared.length || !file.type) return undefined
  if (declared.some((d) => mediaTypeMatches(d, file.type))) return undefined
  return `This property takes ${declared.join(", ")}, and this file is ${file.type}.`
}

export function BlobListField({
  id,
  label,
  spec,
  value,
  onChange,
  invalid,
}: {
  id: string
  label: string
  spec: PropSpec
  /** The digests the form holds, one per line. */
  value: string
  onChange: (digests: string) => void
  invalid?: boolean
}) {
  const digests = value.split("\n").filter(Boolean)
  // An upload finishes after the render that started it: it adds to the list
  // as it then stands.
  const latest = useRef(digests)
  useEffect(() => {
    latest.current = value.split("\n").filter(Boolean)
  }, [value])
  const [sending, setSending] = useState<Sending[]>([])
  const [over, setOver] = useState(false)
  // A form closed under an upload no longer waits for it.
  const uploads = useRef(new Set<Upload>())
  useEffect(() => {
    const held = uploads.current
    return () => {
      held.forEach((upload) => upload.close())
      held.clear()
    }
  }, [])

  const write = (next: string[]) => {
    latest.current = next
    onChange(next.join("\n"))
  }
  const drop = (row: Sending) => {
    if (row.upload) {
      row.upload.close()
      uploads.current.delete(row.upload)
    }
    setSending((rows) => rows.filter((r) => r.id !== row.id))
  }
  const send = async (row: Sending) => {
    const mark = (error?: string) =>
      setSending((rows) =>
        rows.map((r) => (r.id === row.id ? { ...r, error } : r))
      )
    mark(undefined)
    const meta = { name: row.file.name, mediaType: row.file.type || undefined }
    try {
      const info = await putBlob(row.file, meta)
      holdBlob(info.digest, row.file, meta)
      if (!uploads.current.has(row.upload!)) return
      if (!latest.current.includes(info.digest))
        write([...latest.current, info.digest])
      drop(row)
    } catch (e) {
      row.upload!.failed()
      mark(e instanceof Error ? e.message : String(e))
    }
  }
  const add = async (files: File[]) => {
    const rows = files.map((file): Sending => {
      const error = refusal(spec, file)
      if (error) return { id: ++ids, file, error, refused: true }
      const upload = beginUpload()
      uploads.current.add(upload)
      return { id: ++ids, file, upload }
    })
    setSending((prev) => [...prev, ...rows])
    // One after another, so they land in the order they were chosen.
    for (const row of rows) if (row.upload) await send(row)
  }
  const move = (from: number, to: number) => {
    const next = [...digests]
    next.splice(to, 0, ...next.splice(from, 1))
    write(next)
  }

  return (
    <div
      id={id}
      data-slot="blob-list-field"
      role="group"
      aria-label={label}
      className={cn(
        "flex flex-col gap-1.5 rounded-lg",
        over && "ring-2 ring-primary ring-offset-4 ring-offset-background"
      )}
      onDragOver={(e) => {
        if (!e.dataTransfer.types.includes("Files")) return
        e.preventDefault()
        setOver(true)
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null))
          setOver(false)
      }}
      onDrop={(e) => {
        setOver(false)
        if (!e.dataTransfer.files.length) return
        e.preventDefault()
        void add([...e.dataTransfer.files])
      }}
    >
      {digests.length > 0 && (
        <ol className="flex flex-col gap-1.5">
          {digests.map((digest, i) => (
            <StoredRow
              key={`${digest}-${i}`}
              digest={digest}
              invalid={invalid}
              onUp={i > 0 ? () => move(i, i - 1) : undefined}
              onDown={i < digests.length - 1 ? () => move(i, i + 1) : undefined}
              onRemove={() => write(digests.filter((_, at) => at !== i))}
            />
          ))}
        </ol>
      )}
      {sending.map((row) => (
        <div
          key={row.id}
          role={row.error ? "alert" : "status"}
          className={cn(ROW, row.error && "border-destructive")}
        >
          {row.error ? (
            <FileIcon aria-hidden className="size-4 shrink-0 text-faint" />
          ) : (
            <Spinner role={undefined} aria-hidden />
          )}
          <span className="min-w-0 flex-1">
            <span className="block truncate">{row.file.name}</span>
            <span
              className={cn(
                "block text-xs",
                row.error ? "text-destructive" : "text-muted-foreground"
              )}
            >
              {row.error ?? `Uploading ${byteSize(row.file.size)}…`}
            </span>
          </span>
          {row.error && !row.refused && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => {
                row.upload!.again()
                void send(row)
              }}
            >
              <RotateCcwIcon data-icon="inline-start" />
              Try again
            </Button>
          )}
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={`Remove ${row.file.name}`}
            onClick={() => drop(row)}
          >
            <XIcon />
          </Button>
        </div>
      ))}
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => void pickFiles(acceptFor(spec)).then(add)}
        >
          <UploadIcon data-icon="inline-start" />
          Add files
        </Button>
        <span className="text-xs text-muted-foreground max-sm:hidden">
          or drop them here
        </span>
      </div>
    </div>
  )
}

function StoredRow({
  digest,
  invalid,
  onUp,
  onDown,
  onRemove,
}: {
  digest: string
  invalid?: boolean
  onUp?: () => void
  onDown?: () => void
  onRemove: () => void
}) {
  const { info, missing } = useBlobInfo(digest)
  const name = info?.name ?? (missing ? "File no longer stored" : "File")
  const icon = (
    <span className="flex size-8 shrink-0 items-center justify-center rounded border bg-panel">
      <FileIcon aria-hidden className="size-4 text-faint" />
    </span>
  )
  return (
    <li className={cn(ROW, (invalid || missing) && "border-destructive")}>
      {info ? <Thumbnail blob={info} fallback={icon} /> : icon}
      <span className="min-w-0 flex-1">
        <span className="block truncate" title={name}>
          {name}
        </span>
        <span className="block text-xs text-muted-foreground">
          {info ? byteSize(info.size) : missing ? digest.slice(0, 20) : " "}
        </span>
      </span>
      <span className="flex shrink-0">
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          disabled={!onUp}
          aria-label={`Move ${name} up`}
          onClick={onUp}
        >
          <ArrowUpIcon />
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          disabled={!onDown}
          aria-label={`Move ${name} down`}
          onClick={onDown}
        >
          <ArrowDownIcon />
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label={`Remove ${name}`}
          onClick={onRemove}
        >
          <XIcon />
        </Button>
      </span>
    </li>
  )
}

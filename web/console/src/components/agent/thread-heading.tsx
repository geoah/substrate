/** A conversation's heading, and its rename. A rename is an ordinary patch of
 * the thread's `subject` under the console's actor; the server never writes a
 * generated title over it (decision record 0170). Enter saves, Escape
 * cancels. A new chat has no thread yet, so it has nothing to rename. */

import { useState } from "react"
import { useQueryClient } from "@tanstack/react-query"
import {
  CheckIcon,
  ExternalLinkIcon,
  GitBranchIcon,
  PencilIcon,
  XIcon,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { CORE_AUTHORITY, LLM_PACKAGE_NAME } from "@/lib/api/http"
import { patchRecord } from "@/lib/api/records"

export interface ThreadHeadingExternal {
  environmentLabel?: string
  branch?: string
  waitingLabel?: string
  url?: string
  harness?: string
}

function safeExternalUrl(raw?: string): string | undefined {
  if (!raw) return undefined
  try {
    const parsed = new URL(raw)
    return parsed.protocol === "https:" ? parsed.toString() : undefined
  } catch {
    return undefined
  }
}

export function ThreadHeading({
  title,
  subject,
  thread,
  external,
}: {
  /** The heading as displayed, which may be cut short. */
  title: string
  /** The thread's full `subject`, what a rename starts from; the title when
   * the thread has none. */
  subject?: string
  /** The thread's id; empty for a new chat. */
  thread: string
  /** Optional external runtime metadata shown as compact badges. */
  external?: ThreadHeadingExternal
}) {
  const full = subject ?? title
  const extUrl = safeExternalUrl(external?.url)
  const client = useQueryClient()
  const [draft, setDraft] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function save() {
    const next = (draft ?? "").trim()
    if (!next || next === full) {
      setDraft(null)
      return
    }
    setSaving(true)
    setError(null)
    try {
      await patchRecord(CORE_AUTHORITY, LLM_PACKAGE_NAME, "thread", thread, {
        properties: { subject: next },
      })
      setDraft(null)
      void client.invalidateQueries({ queryKey: ["records"] })
      void client.invalidateQueries({ queryKey: ["record"] })
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setSaving(false)
    }
  }

  const failure = error && (
    <p role="alert" className="text-[12.5px] text-destructive">
      The chat wasn’t renamed: {error}
    </p>
  )
  const badges = external && (
    <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-[11.5px] text-muted-foreground">
      {external.environmentLabel && (
        <span className="truncate rounded bg-muted px-1.5 py-0.5 font-medium">
          {external.environmentLabel}
        </span>
      )}
      {external.branch && (
        <span className="inline-flex min-w-0 items-center gap-1 truncate rounded bg-muted px-1.5 py-0.5 font-mono text-[11.5px]">
          <GitBranchIcon className="size-3 shrink-0" />
          <span className="truncate">{external.branch}</span>
        </span>
      )}
      {external.waitingLabel && (
        <span className="truncate rounded bg-amber-500/15 px-1.5 py-0.5 font-medium text-amber-700 dark:text-amber-300">
          {external.waitingLabel}
        </span>
      )}
      {extUrl && (
        <a
          href={extUrl}
          target="_blank"
          rel="noopener noreferrer"
          className="inline-flex items-center gap-0.5 font-medium hover:underline"
        >
          Open in {external.harness ?? "app"}
          <ExternalLinkIcon className="size-3 shrink-0" />
        </a>
      )}
    </div>
  )
  if (draft === null) {
    return (
      <div className="flex min-w-0 flex-col">
        <div className="group/heading flex min-w-0 items-center gap-1">
          <h1 className="truncate text-[16px] leading-snug font-semibold tracking-[-0.01em]">
            {title}
          </h1>
          {thread && (
            <Button
              size="icon-xs"
              variant="ghost"
              aria-label="Rename this chat"
              className="text-muted-foreground opacity-0 transition-opacity group-hover/heading:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-60"
              onClick={() => {
                setError(null)
                setDraft(full)
              }}
            >
              <PencilIcon />
            </Button>
          )}
        </div>
        {badges}
        {failure}
      </div>
    )
  }
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <div className="flex min-w-0 items-center gap-1">
        <Input
          autoFocus
          aria-label="Chat name"
          value={draft}
          disabled={saving}
          maxLength={200}
          className="h-8 text-base md:h-7 md:text-sm"
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault()
              void save()
            } else if (e.key === "Escape") {
              e.preventDefault()
              setDraft(null)
              setError(null)
            }
          }}
          onBlur={() => {
            if (!saving) setDraft(null)
          }}
        />
        <Button
          size="icon-xs"
          variant="ghost"
          aria-label="Save name"
          disabled={saving}
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => void save()}
        >
          <CheckIcon />
        </Button>
        <Button
          size="icon-xs"
          variant="ghost"
          aria-label="Cancel rename"
          disabled={saving}
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => {
            setDraft(null)
            setError(null)
          }}
        >
          <XIcon />
        </Button>
      </div>
      {failure}
    </div>
  )
}

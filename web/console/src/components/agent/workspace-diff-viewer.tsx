import { useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { ChevronRightIcon } from "lucide-react"
import { parseAsString, useQueryState } from "nuqs"

import { MessageText } from "@/components/agent/message-text"
import { TokenSpan } from "@/components/code-block"
import { CopyButton } from "@/components/identity/copy-button"
import { Pill, type PillTone } from "@/components/identity/pill"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Segmented } from "@/components/ui/segmented"
import { githubCloneUrl } from "@/lib/sandbox-catalog"
import type { CodeToken } from "@/lib/shiki"
import { cn } from "@/lib/utils"
import type {
  DiffFile,
  DiffFileStatus,
  DiffHunk,
  DiffLine,
  ParsedWorkspaceReview,
} from "@/lib/workspace-diff"

type DiffLayout = "unified" | "split"
type BodyView = "preview" | "raw"

interface IndexedLine {
  line: DiffLine
  oldTokenIdx: number | null
  newTokenIdx: number | null
}

interface SplitRow {
  left: IndexedLine | null
  right: IndexedLine | null
}

interface HighlightState {
  key: string
  oldTokens: CodeToken[][] | null
  newTokens: CodeToken[][] | null
}

const MAX_HIGHLIGHT_LINES = 1500
/** A change with more lines than this opens with its files folded. */
const MAX_OPEN_LINES = 1500
/** A phone has no width for a line of code: it wraps there. */
const CODE_CELL =
  "whitespace-pre text-foreground max-sm:[overflow-wrap:anywhere] max-sm:whitespace-pre-wrap"

function indexHunkLines(hunks: DiffHunk[]): {
  oldLines: string[]
  newLines: string[]
  hunks: Array<{ header: string; lines: IndexedLine[] }>
} {
  const oldLines: string[] = []
  const newLines: string[] = []
  const indexed = hunks.map((hunk) => ({
    header: hunk.header,
    lines: hunk.lines.map((line) => {
      let oldTokenIdx: number | null = null
      let newTokenIdx: number | null = null
      if (line.kind !== "add") {
        oldTokenIdx = oldLines.length
        oldLines.push(line.text)
      }
      if (line.kind !== "del") {
        newTokenIdx = newLines.length
        newLines.push(line.text)
      }
      return { line, oldTokenIdx, newTokenIdx }
    }),
  }))
  return { oldLines, newLines, hunks: indexed }
}

function pairSplitRows(lines: IndexedLine[]): SplitRow[] {
  const rows: SplitRow[] = []
  let i = 0
  while (i < lines.length) {
    const cur = lines[i]
    if (cur.line.kind === "context") {
      rows.push({ left: cur, right: cur })
      i++
      continue
    }
    const dels: IndexedLine[] = []
    while (i < lines.length && lines[i].line.kind === "del") {
      dels.push(lines[i])
      i++
    }
    const adds: IndexedLine[] = []
    while (i < lines.length && lines[i].line.kind === "add") {
      adds.push(lines[i])
      i++
    }
    const count = Math.max(dels.length, adds.length)
    for (let k = 0; k < count; k++) {
      rows.push({
        left: k < dels.length ? dels[k] : null,
        right: k < adds.length ? adds[k] : null,
      })
    }
  }
  return rows
}

function useDiffFileHighlight(
  filePath: string,
  oldLines: string[],
  newLines: string[],
  enabled: boolean
): { oldTokens: CodeToken[][] | null; newTokens: CodeToken[][] | null } {
  const key = `${filePath}\0${oldLines.length}\0${newLines.length}\0${oldLines[0] ?? ""}\0${newLines[0] ?? ""}`
  const [state, setState] = useState<HighlightState | null>(null)
  const eligible =
    enabled && oldLines.length + newLines.length <= MAX_HIGHLIGHT_LINES

  useEffect(() => {
    if (!eligible) return undefined
    let cancelled = false
    void (async () => {
      try {
        const { highlightLines } = await import("@/lib/shiki")
        const [oldTokens, newTokens] = await Promise.all([
          oldLines.length ? highlightLines(oldLines, filePath) : null,
          newLines.length ? highlightLines(newLines, filePath) : null,
        ])
        if (!cancelled) {
          setState({ key, oldTokens, newTokens })
        }
      } catch {
        // Leave plain text untouched if highlighting fails cleanly.
      }
    })()
    return () => {
      cancelled = true
    }
  }, [eligible, key, filePath, oldLines, newLines])

  if (!eligible || state?.key !== key) {
    return { oldTokens: null, newTokens: null }
  }
  return { oldTokens: state.oldTokens, newTokens: state.newTokens }
}

function fileStatusMeta(status: DiffFileStatus): [string, PillTone] {
  switch (status) {
    case "added":
      return ["Added", "ok"]
    case "deleted":
      return ["Deleted", "bad"]
    default:
      return ["Modified", "neutral"]
  }
}

function TokenizedLine({
  text,
  tokens,
}: {
  text: string
  tokens?: CodeToken[]
}) {
  if (!tokens) return <>{text}</>
  return (
    <>
      {tokens.map((tok, idx) => (
        <TokenSpan key={idx} token={tok} />
      ))}
    </>
  )
}

function DiffFileCard({
  file,
  expanded,
  onToggle,
  layout,
}: {
  file: DiffFile
  expanded: boolean
  onToggle: () => void
  layout: DiffLayout
}) {
  const [statusLabel, statusTone] = fileStatusMeta(file.status)
  const indexed = useMemo(() => indexHunkLines(file.hunks), [file.hunks])
  const { oldTokens, newTokens } = useDiffFileHighlight(
    file.path,
    indexed.oldLines,
    indexed.newLines,
    expanded
  )
  const modeChanged =
    file.oldMode !== "absent" &&
    file.newMode !== "absent" &&
    file.oldMode !== file.newMode

  return (
    <div className="shrink-0 rounded-lg border border-border-strong bg-background">
      <div
        className={cn(
          "sticky top-0 z-10 flex items-center justify-between gap-2 bg-panel pr-2.5",
          expanded ? "rounded-t-lg border-b border-border" : "rounded-lg"
        )}
      >
        <button
          type="button"
          onClick={onToggle}
          aria-expanded={expanded}
          className="flex min-w-0 flex-1 cursor-pointer items-center gap-1.5 py-1.5 pl-2.5 text-left [@media(pointer:coarse)]:min-h-11"
        >
          <ChevronRightIcon
            aria-hidden
            className={cn(
              "size-3.5 shrink-0 text-muted-foreground transition-transform",
              expanded && "rotate-90"
            )}
          />
          <span className="min-w-0 font-mono text-xs [overflow-wrap:anywhere] text-foreground">
            {file.path}
          </span>
        </button>
        <div className="flex shrink-0 items-center gap-2 text-xs">
          {modeChanged && (
            <span className="font-mono text-xs text-muted-foreground">
              {file.oldMode} → {file.newMode}
            </span>
          )}
          <Pill
            tone={statusTone}
            dot={false}
            className={file.status === "modified" ? "max-sm:hidden" : undefined}
          >
            {statusLabel}
          </Pill>
          <span className="font-mono text-xs text-ok">+{file.additions}</span>
          <span className="font-mono text-xs text-destructive">
            -{file.deletions}
          </span>
        </div>
      </div>

      {expanded && (
        <div className="overflow-x-auto rounded-b-lg">
          {indexed.hunks.length === 0 ? (
            <p className="px-3 py-2 text-xs text-muted-foreground">
              {modeChanged
                ? `File permissions changed (${file.oldMode} → ${file.newMode}).`
                : "Empty file change."}
            </p>
          ) : layout === "unified" ? (
            <table className="w-full border-collapse font-mono text-xs leading-relaxed">
              <tbody>
                {indexed.hunks.map((hunk, hIdx) => (
                  <UnifiedHunkRows
                    key={hIdx}
                    hunk={hunk}
                    oldTokens={oldTokens}
                    newTokens={newTokens}
                  />
                ))}
              </tbody>
            </table>
          ) : (
            <table className="w-full border-collapse font-mono text-xs leading-relaxed">
              <tbody>
                {indexed.hunks.map((hunk, hIdx) => (
                  <SplitHunkRows
                    key={hIdx}
                    hunk={hunk}
                    oldTokens={oldTokens}
                    newTokens={newTokens}
                  />
                ))}
              </tbody>
            </table>
          )}
        </div>
      )}
    </div>
  )
}

function UnifiedHunkRows({
  hunk,
  oldTokens,
  newTokens,
}: {
  hunk: { header: string; lines: IndexedLine[] }
  oldTokens: CodeToken[][] | null
  newTokens: CodeToken[][] | null
}) {
  return (
    <>
      <tr className="bg-panel text-muted-foreground">
        <td
          colSpan={4}
          className="border-y border-border px-2.5 py-0.5 text-xs select-none first:border-t-0"
        >
          {hunk.header}
        </td>
      </tr>
      {hunk.lines.map((entry, idx) => {
        const { line, oldTokenIdx, newTokenIdx } = entry
        const rowTone =
          line.kind === "add"
            ? "bg-ok-soft"
            : line.kind === "del"
              ? "bg-bad-soft"
              : ""
        const tokens =
          line.kind === "del"
            ? oldTokenIdx !== null
              ? oldTokens?.[oldTokenIdx]
              : undefined
            : newTokenIdx !== null
              ? newTokens?.[newTokenIdx]
              : undefined
        const marker =
          line.kind === "add" ? "+" : line.kind === "del" ? "-" : " "
        return (
          <tr key={idx} className={rowTone}>
            <td className="text-faint-text w-9 px-1.5 text-right align-top select-none max-sm:hidden">
              {line.oldLine ?? ""}
            </td>
            <td className="text-faint-text w-9 border-r border-border px-1.5 text-right align-top select-none">
              {line.newLine ?? ""}
            </td>
            <td className="w-5 px-1 text-center align-top text-muted-foreground select-none">
              {marker}
            </td>
            <td className={cn("pr-3", CODE_CELL)}>
              <TokenizedLine text={line.text} tokens={tokens} />
            </td>
          </tr>
        )
      })}
    </>
  )
}

function SplitHunkRows({
  hunk,
  oldTokens,
  newTokens,
}: {
  hunk: { header: string; lines: IndexedLine[] }
  oldTokens: CodeToken[][] | null
  newTokens: CodeToken[][] | null
}) {
  const rows = useMemo(() => pairSplitRows(hunk.lines), [hunk.lines])
  return (
    <>
      <tr className="bg-panel text-muted-foreground">
        <td
          colSpan={4}
          className="border-y border-border px-2.5 py-0.5 text-xs select-none first:border-t-0"
        >
          {hunk.header}
        </td>
      </tr>
      {rows.map((row, idx) => {
        const leftTone =
          row.left?.line.kind === "del"
            ? "bg-bad-soft"
            : row.left
              ? ""
              : "bg-panel/40"
        const rightTone =
          row.right?.line.kind === "add"
            ? "bg-ok-soft"
            : row.right
              ? ""
              : "bg-panel/40"
        const leftTokens =
          row.left && row.left.oldTokenIdx !== null
            ? oldTokens?.[row.left.oldTokenIdx]
            : undefined
        const rightTokens =
          row.right && row.right.newTokenIdx !== null
            ? newTokens?.[row.right.newTokenIdx]
            : undefined
        return (
          <tr key={idx}>
            <td
              className={cn(
                "text-faint-text w-9 px-1.5 text-right select-none",
                leftTone
              )}
            >
              {row.left?.line.oldLine ?? ""}
            </td>
            <td
              className={cn(
                "w-1/2 border-r border-border pr-2 pl-1.5 whitespace-pre text-foreground",
                leftTone
              )}
            >
              {row.left ? (
                <TokenizedLine text={row.left.line.text} tokens={leftTokens} />
              ) : (
                ""
              )}
            </td>
            <td
              className={cn(
                "text-faint-text w-9 px-1.5 text-right select-none",
                rightTone
              )}
            >
              {row.right?.line.newLine ?? ""}
            </td>
            <td
              className={cn(
                "w-1/2 pr-2 pl-1.5 whitespace-pre text-foreground",
                rightTone
              )}
            >
              {row.right ? (
                <TokenizedLine
                  text={row.right.line.text}
                  tokens={rightTokens}
                />
              ) : (
                ""
              )}
            </td>
          </tr>
        )
      })}
    </>
  )
}

function ReviewCounts({ review }: { review: ParsedWorkspaceReview }) {
  return (
    <>
      <span className="text-muted-foreground">
        {review.files.length} {review.files.length === 1 ? "file" : "files"}
      </span>
      <span className="font-mono text-ok">+{review.totalAdditions}</span>
      <span className="font-mono text-destructive">
        -{review.totalDeletions}
      </span>
      {review.verified === true && <Pill tone="ok">Checks verified</Pill>}
      {review.verified === false && <Pill tone="warn">Unverified</Pill>}
    </>
  )
}

function repositoryUrl(review: ParsedWorkspaceReview): string {
  return githubCloneUrl(review.repository) || review.repository
}

/** The whole change on one page: what the pull request will say, then every
 * file. Nothing in it scrolls but the page, so a thumb is never caught. */
function ReviewPage({
  review,
  rawReview,
  title,
  body,
}: {
  review: ParsedWorkspaceReview
  rawReview: string
  title?: string
  body?: string
}) {
  const [layout, setLayout] = useState<DiffLayout>("unified")
  const [bodyView, setBodyView] = useState<BodyView>("preview")
  const [expandedFiles, setExpandedFiles] = useState<Set<number>>(
    () =>
      new Set(
        review.totalAdditions + review.totalDeletions <= MAX_OPEN_LINES
          ? review.files.map((_, idx) => idx)
          : []
      )
  )

  const allExpanded = expandedFiles.size === review.files.length
  const shortSha = review.baseSha.slice(0, 7)

  function toggleFile(idx: number) {
    setExpandedFiles((prev) => {
      const next = new Set(prev)
      if (next.has(idx)) next.delete(idx)
      else next.add(idx)
      return next
    })
  }

  function toggleAll() {
    if (allExpanded) {
      setExpandedFiles(new Set())
    } else {
      setExpandedFiles(new Set(review.files.map((_, idx) => idx)))
    }
  }

  return (
    <div className="flex min-w-0 flex-col gap-3">
      {title && (
        <h3 className="text-base font-medium [overflow-wrap:anywhere] text-foreground">
          {title}
        </h3>
      )}
      <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-xs">
        <span className="min-w-0 font-mono font-medium [overflow-wrap:anywhere] text-foreground">
          {repositoryUrl(review)}
        </span>
        <span className="min-w-0 font-mono [overflow-wrap:anywhere] text-muted-foreground">
          {shortSha ? `${review.base}@${shortSha}` : review.base} →{" "}
          {review.branch}
        </span>
        {review.revision !== null && (
          <Pill tone="neutral" dot={false}>
            Revision {review.revision}
          </Pill>
        )}
        <ReviewCounts review={review} />
      </div>
      {review.baseUpdate && (
        <p className="text-sm [overflow-wrap:anywhere]">
          Update PR #{review.baseUpdate.number} at{" "}
          <code title={review.baseUpdate.head}>
            {review.baseUpdate.head.slice(0, 9)}
          </code>{" "}
          by merging {review.base} from{" "}
          <code title={review.baseUpdate.previousBase}>
            {review.baseUpdate.previousBase.slice(0, 9)}
          </code>{" "}
          to <code title={review.baseSha}>{review.baseSha.slice(0, 9)}</code>.
          The diff shows your changes against the new base.
        </p>
      )}
      {body && (
        <section
          aria-label="Pull request description"
          className="flex flex-col gap-2 border-t border-border pt-3"
        >
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-medium text-muted-foreground">
              Description
            </span>
            <Segmented
              value={bodyView}
              options={[
                { value: "preview", label: "Preview" },
                { value: "raw", label: "Raw" },
              ]}
              onChange={setBodyView}
              label="Pull request description format"
            />
          </div>
          {bodyView === "preview" ? (
            <div className="text-[13px]">
              <MessageText text={body} />
            </div>
          ) : (
            <pre className="rounded-md bg-panel p-2 font-mono text-xs [overflow-wrap:anywhere] whitespace-pre-wrap text-foreground">
              {body}
            </pre>
          )}
        </section>
      )}
      <section
        aria-label="Files"
        className="flex flex-col gap-2 border-t border-border pt-3"
      >
        <div className="flex flex-wrap items-center gap-1.5">
          <Segmented
            value={layout}
            options={[
              { value: "unified", label: "Unified" },
              { value: "split", label: "Split" },
            ]}
            onChange={setLayout}
            label="Diff layout"
            className="max-sm:hidden"
          />
          <Button size="sm" variant="ghost" onClick={toggleAll}>
            {allExpanded ? "Collapse all" : "Expand all"}
          </Button>
          <CopyButton value={rawReview} label="Copy diff" />
        </div>
        {review.files.map((file, idx) => (
          <DiffFileCard
            key={file.path}
            file={file}
            expanded={expandedFiles.has(idx)}
            onToggle={() => toggleFile(idx)}
            layout={layout}
          />
        ))}
      </section>
    </div>
  )
}

/** The review page's place in the address, `?review=<id>`: Back closes it,
 * and a link opens it. */
function useReviewPage(id: string) {
  const [shown, setShown] = useQueryState(
    "review",
    parseAsString.withOptions({ history: "push" })
  )
  const openedHere = useRef(false)
  return {
    open: shown === id,
    show: () => {
      openedHere.current = true
      void setShown(id)
    },
    close: () => {
      // Opening it added a step to the history, and closing takes it back.
      // A page that a link opened has no such step.
      if (openedHere.current) window.history.back()
      else void setShown(null, { history: "replace" })
      openedHere.current = false
    },
  }
}

/** A proposed pull request: what it is called, where it goes and how big it
 * is, with the change itself on a page of its own. That page fills a phone's
 * screen and keeps the decision, while there is one to make, in view. */
export function WorkspaceDiffViewer({
  id,
  review,
  rawReview,
  title,
  body,
  account,
  decision,
}: {
  /** The approval that proposes it. */
  id: string
  review: ParsedWorkspaceReview
  rawReview: string
  title?: string
  body?: string
  /** The GitHub account that opens the pull request. */
  account?: string
  /** What decides, given how to close the page. */
  decision?: (close: () => void) => ReactNode
}) {
  const { open, show, close } = useReviewPage(id)
  return (
    <div className="flex min-w-0 flex-col items-start gap-1.5">
      {title && (
        <h4 className="text-sm font-medium [overflow-wrap:anywhere] text-foreground">
          {title}
        </h4>
      )}
      <p className="text-xs [overflow-wrap:anywhere] text-muted-foreground">
        <span className="font-mono text-foreground">
          {repositoryUrl(review)}
        </span>{" "}
        into <span className="font-mono text-foreground">{review.base}</span>
      </p>
      {account && (
        <p className="text-xs [overflow-wrap:anywhere] text-muted-foreground">
          GitHub account{" "}
          <span className="font-mono text-foreground">{account}</span>
        </p>
      )}
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs">
        <ReviewCounts review={review} />
      </div>
      <Button size="sm" variant="outline" className="mt-1" onClick={show}>
        {decision ? "Review the change" : "See the change"}
      </Button>
      <Dialog
        open={open}
        onOpenChange={(next) => {
          if (!next) close()
        }}
      >
        <DialogContent className="flex h-[88dvh] flex-col gap-0 overflow-hidden p-0 max-sm:inset-0 max-sm:h-dvh max-sm:max-h-none max-sm:max-w-none max-sm:translate-x-0 max-sm:translate-y-0 max-sm:rounded-none sm:max-w-[min(92vw,72rem)]">
          <DialogHeader className="shrink-0 border-b border-border py-3.5 pr-12 pl-4">
            <DialogTitle>
              {decision ? "Review the change" : "The change"}
            </DialogTitle>
          </DialogHeader>
          <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 py-3">
            <ReviewPage
              review={review}
              rawReview={rawReview}
              title={title}
              body={body}
            />
          </div>
          {decision && (
            <div className="flex shrink-0 flex-col gap-2 border-t border-border px-4 pt-3 pb-[max(0.75rem,env(safe-area-inset-bottom))]">
              {decision(close)}
            </div>
          )}
        </DialogContent>
      </Dialog>
    </div>
  )
}

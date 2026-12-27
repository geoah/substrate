import { Fragment, memo } from "react"

import { ExternalLink } from "@/components/external-link"
import { CopyButton } from "@/components/identity/copy-button"
import { RecordRef } from "@/components/identity/record-ref"
import { StoredFile, PictureGallery } from "@/components/media/picture"
import type { AgentMention } from "@/lib/api/agents"
import { chatBlocks, type Block, type Inline } from "@/lib/chat-text"
import { BLOB_KIND } from "@/lib/core-kinds"

/** The `kind/id` paths of the mentions the engine found no record for. */
function missingPaths(mentions: AgentMention[] | undefined): Set<string> {
  return new Set(
    (mentions ?? []).filter((m) => m.missing).map((m) => `${m.kind}/${m.id}`)
  )
}

function Runs({ runs, missing }: { runs: Inline[]; missing: Set<string> }) {
  return (
    <>
      {runs.map((run, i) => {
        switch (run.type) {
          case "strong":
            return (
              <strong key={i} className="font-semibold">
                <Runs runs={run.runs} missing={missing} />
              </strong>
            )
          case "emphasis":
            return (
              <em key={i}>
                <Runs runs={run.runs} missing={missing} />
              </em>
            )
          case "strike":
            return (
              <del key={i}>
                <Runs runs={run.runs} missing={missing} />
              </del>
            )
          case "code":
            return (
              <code
                key={i}
                className="rounded bg-secondary px-1.5 py-0.5 font-mono text-[12.5px]"
              >
                {run.text}
              </code>
            )
          case "record":
            if (missing.has(`${run.kind}/${run.id}`)) {
              return <Fragment key={i}>{run.text}</Fragment>
            }
            if (run.kind === BLOB_KIND)
              return <StoredFile key={i} digest={run.id} name={run.text} />
            return <RecordRef key={i} kind={run.kind} id={run.id} />
          case "picture":
          case "webPicture":
            return <PictureGallery key={i} pictures={[run]} />
          case "link":
            // A page outside the console: a new tab in a browser, the system
            // browser in the Apple shell, marked as one. Nofollow, because
            // the address is the model's choice.
            return (
              <ExternalLink
                key={i}
                href={run.href}
                title={run.href}
                nofollow
                className="text-primary-text underline underline-offset-2"
              >
                {run.text}
              </ExternalLink>
            )
          default:
            return <Fragment key={i}>{run.text}</Fragment>
        }
      })}
    </>
  )
}

// A run of image-only lines is one gallery, including when a model
// separates pictures with blank lines or spaces.
function paragraphs(blocks: Block[]) {
  const out: (
    | Block
    | {
        type: "gallery"
        pictures: Extract<Inline, { type: "picture" | "webPicture" }>[]
      }
  )[] = []
  let gallery: Extract<Inline, { type: "picture" | "webPicture" }>[] = []
  function flush() {
    if (gallery.length) {
      out.push({ type: "gallery", pictures: gallery })
      gallery = []
    }
  }
  for (const block of blocks) {
    if (block.type !== "paragraph") {
      flush()
      out.push(block)
      continue
    }
    let prose: Inline[][] = []
    for (const line of block.lines) {
      const runs = line.filter((r) => r.type !== "text" || r.text.trim())
      if (
        runs.length &&
        runs.every((r) => r.type === "picture" || r.type === "webPicture")
      ) {
        if (prose.length) out.push({ type: "paragraph", lines: prose })
        prose = []
        gallery.push(...runs)
      } else {
        flush()
        prose.push(line)
      }
    }
    if (prose.length) out.push({ type: "paragraph", lines: prose })
  }
  flush()
  return out
}

const HEADINGS = ["h1", "h2", "h3", "h4", "h5", "h6"] as const

function Blocks({
  blocks,
  missing,
}: {
  blocks: Block[]
  missing: Set<string>
}) {
  return paragraphs(blocks).map((block, i) => {
    switch (block.type) {
      case "gallery":
        return <PictureGallery key={i} pictures={block.pictures} />
      case "heading": {
        const Heading = HEADINGS[block.level - 1]
        return (
          <Heading
            key={i}
            className="mt-2 text-[15px] font-semibold tracking-[-0.01em] text-foreground first:mt-0"
          >
            <Runs runs={block.runs} missing={missing} />
          </Heading>
        )
      }
      case "code":
        return (
          <div key={i} className="group/code relative min-w-0">
            {block.language && (
              <div className="rounded-t-xl border border-b-0 bg-panel px-3.5 py-1.5 pr-9 font-mono text-xs text-muted-foreground">
                {block.language}
              </div>
            )}
            <pre
              className={`overflow-x-auto border bg-panel px-3.5 py-2.5 pr-9 font-mono text-[12.5px] leading-relaxed ${block.language ? "rounded-b-xl" : "rounded-xl"}`}
            >
              <code>{block.text}</code>
            </pre>
            <CopyButton
              value={block.text}
              label="Copy code"
              className="absolute top-1.5 right-1.5 bg-panel opacity-0 transition-opacity group-hover/code:opacity-100 focus-within:opacity-100 [@media(hover:none)]:opacity-80"
            />
          </div>
        )
      case "quote":
        return (
          <blockquote
            key={i}
            className="flex min-w-0 flex-col gap-2.5 border-s-2 ps-3 text-muted-foreground"
          >
            <Blocks blocks={block.blocks} missing={missing} />
          </blockquote>
        )
      case "thematicBreak":
        return <hr key={i} className="my-1 border-border" />
      case "list": {
        const List = block.ordered ? "ol" : "ul"
        return (
          <List
            key={i}
            start={block.ordered ? block.start : undefined}
            className={`flex min-w-0 flex-col gap-1.5 ps-5 ${block.ordered ? "list-decimal" : "list-disc"}`}
          >
            {block.items.map((item, j) => (
              <li
                key={j}
                className={item.checked === undefined ? undefined : "list-none"}
              >
                <div className="flex items-start gap-2">
                  {item.checked !== undefined && (
                    <input
                      className="-ms-4 mt-1 size-3 shrink-0 accent-primary"
                      type="checkbox"
                      checked={item.checked}
                      disabled
                      aria-label={
                        item.checked ? "Completed task" : "Incomplete task"
                      }
                    />
                  )}
                  <div className="flex min-w-0 flex-1 flex-col gap-1.5">
                    <Blocks blocks={item.blocks} missing={missing} />
                  </div>
                </div>
              </li>
            ))}
          </List>
        )
      }
      case "table":
        return (
          <div
            key={i}
            role="region"
            aria-label="Markdown table"
            tabIndex={0}
            className="max-w-full min-w-0 self-start overflow-x-auto rounded-lg border"
          >
            <table className="border-collapse text-sm">
              <thead className="bg-secondary">
                <tr>
                  {block.header.map((cell, column) => (
                    <th
                      key={column}
                      scope="col"
                      style={{ textAlign: block.align[column] }}
                      className="border-e px-3 py-2 align-top font-semibold last:border-e-0"
                    >
                      <Runs runs={cell} missing={missing} />
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {block.rows.map((row, rowIndex) => (
                  <tr key={rowIndex} className="border-t even:bg-secondary/40">
                    {row.map((cell, column) => (
                      <td
                        key={column}
                        style={{ textAlign: block.align[column] }}
                        className="border-e px-3 py-2 align-top last:border-e-0"
                      >
                        <Runs runs={cell} missing={missing} />
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )
      case "paragraph":
        return (
          <p key={i}>
            {block.lines.map((line, j) => (
              <Fragment key={j}>
                {j > 0 && <br />}
                <Runs runs={line} missing={missing} />
              </Fragment>
            ))}
          </p>
        )
    }
  })
}

/** Memoized: a long reply is many texts, and only its last one grows. */
export const MessageText = memo(function MessageText({
  text,
  mentions,
  streaming,
}: {
  text: string
  mentions?: AgentMention[]
  streaming?: boolean
}) {
  return (
    <div className="flex min-w-0 flex-col gap-2.5 wrap-anywhere">
      <Blocks
        blocks={chatBlocks(text, streaming)}
        missing={missingPaths(mentions)}
      />
    </div>
  )
})

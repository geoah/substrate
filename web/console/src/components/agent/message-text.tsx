import { memo } from "react"

import { ExternalLink } from "@/components/external-link"
import { CopyButton } from "@/components/identity/copy-button"
import { RecordRef } from "@/components/identity/record-ref"
import { StoredFile, StoredPicture } from "@/components/media/picture"
import type { AgentMention } from "@/lib/api/agents"
import { ChatMessage } from "@substrate/chat"
import { BLOB_KIND } from "@/lib/core-kinds"

/** The `kind/id` paths of the mentions the engine found no record for. */
function missingPaths(mentions: AgentMention[] | undefined): Set<string> {
  return new Set(
    (mentions ?? []).filter((m) => m.missing).map((m) => `${m.kind}/${m.id}`)
  )
}

const styles = {
  strong: "font-semibold",
  inlineCode: "rounded bg-secondary px-1.5 py-0.5 font-mono text-[12.5px]",
  heading:
    "mt-2 text-[15px] font-semibold tracking-[-0.01em] text-foreground first:mt-0",
  codeBlock: "group/code relative min-w-0",
  language:
    "rounded-t-xl border border-b-0 bg-panel px-3.5 py-1.5 pr-9 font-mono text-xs text-muted-foreground",
  quote: "flex min-w-0 flex-col gap-2.5 border-s-2 ps-3 text-muted-foreground",
  rule: "my-1 border-border",
  itemLine: "flex items-start gap-2",
  checkbox: "-ms-4 mt-1 size-3 shrink-0 accent-primary",
  itemBody: "flex min-w-0 flex-1 flex-col gap-1.5",
  scroll: "max-w-full min-w-0 self-start overflow-x-auto rounded-lg border",
  table: "border-collapse text-sm",
  head: "bg-secondary",
  th: "border-e px-3 py-2 align-top font-semibold last:border-e-0",
  row: "border-t even:bg-secondary/40",
  td: "border-e px-3 py-2 align-top last:border-e-0",
  pre: "overflow-x-auto border bg-panel px-3.5 py-2.5 pr-9 font-mono text-[12.5px] leading-relaxed rounded-xl",
  preWithLanguage:
    "overflow-x-auto border bg-panel px-3.5 py-2.5 pr-9 font-mono text-[12.5px] leading-relaxed rounded-b-xl",
  ordered: "flex min-w-0 flex-col gap-1.5 ps-5 list-decimal",
  unordered: "flex min-w-0 flex-col gap-1.5 ps-5 list-disc",
  checkItem: "list-none",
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
  const missing = missingPaths(mentions)
  return (
    <div className="flex min-w-0 flex-col gap-2.5 wrap-anywhere">
      <ChatMessage
        text={text}
        streaming={streaming}
        styles={styles}
        record={({ kind, id, text }) =>
          missing.has(`${kind}/${id}`) ? (
            text
          ) : kind === BLOB_KIND ? (
            <StoredFile digest={id} name={text} />
          ) : (
            <RecordRef kind={kind} id={id} />
          )
        }
        picture={({ digest, alt }) => (
          <StoredPicture digest={digest} alt={alt} />
        )}
        link={({ href, text }) => (
          <ExternalLink
            href={href}
            title={href}
            nofollow
            className="text-primary-text underline underline-offset-2"
          >
            {text}
          </ExternalLink>
        )}
        copyCode={(text) => (
          <CopyButton
            value={text}
            label="Copy code"
            className="absolute top-1.5 right-1.5 bg-panel opacity-0 transition-opacity group-hover/code:opacity-100 focus-within:opacity-100 [@media(hover:none)]:opacity-80"
          />
        )}
      />
    </div>
  )
})

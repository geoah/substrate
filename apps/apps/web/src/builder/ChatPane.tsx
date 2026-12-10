import { Spinner, cx } from "@substrate/react"
import {
  ArrowUp,
  Check,
  CircleAlert,
  Code2,
  ExternalLink,
  PencilLine,
  Square,
  Wrench,
} from "lucide-react"
import { useEffect, useRef, useState, type FormEvent } from "react"
import type { BuildPhase, ChatItem } from "./turn"

/** Requests an empty chat offers, to start from. */
export const STARTERS = [
  "An app for the books I read, with a rating for each",
  "A habit tracker with a streak for each habit",
  "A log of what I spend, with a chart by category",
  "A list of the films I want to watch",
]

const phaseWords: Partial<Record<BuildPhase, string>> = {
  loading: "Loading the chat",
  sending: "Sending",
  streaming: "The builder is answering",
  checking: "Checking the app",
  saving: "Saving",
  stopping: "Stopping",
}

/** The chat with the builder: what was said, what it did, and the box to
 * say more. */
export function ChatPane(props: {
  items: readonly ChatItem[]
  phase: BuildPhase
  /** The words the box starts with: a starter the owner picked. */
  onSend: (text: string) => void
  onStop: () => void
  onContinue: () => void
  onRepair: () => void
  onShowCode: () => void
  /** The next message carries the owner's own edits to the program. */
  edited: boolean
  className?: string
}) {
  const [draft, setDraft] = useState("")
  const end = useRef<HTMLDivElement>(null)
  const box = useRef<HTMLTextAreaElement>(null)
  const busy = props.phase !== "idle"
  const running =
    props.phase === "sending" ||
    props.phase === "streaming" ||
    props.phase === "stopping"
  const last = props.items[props.items.length - 1]
  const lastLength = last?.type === "reply" ? last.text.length : 0

  useEffect(() => {
    end.current?.scrollIntoView({ block: "end" })
  }, [props.items.length, lastLength, props.phase])

  const send = (e?: FormEvent) => {
    e?.preventDefault()
    const text = draft.trim()
    if (!text || busy) return
    props.onSend(text)
    setDraft("")
  }

  return (
    <section
      aria-label="Chat"
      className={cx(
        "flex min-h-0 flex-col overflow-hidden rounded-[14px] bg-card",
        props.className
      )}
    >
      <div
        className="min-h-0 flex-1 overflow-y-auto px-4 pt-4 pb-2"
        aria-live="polite"
        aria-busy={running}
      >
        {props.items.length === 0 && props.phase === "idle" ? (
          <Starters
            onPick={(s) => {
              setDraft(s)
              box.current?.focus()
            }}
          />
        ) : (
          <ol className="flex flex-col gap-3">
            {props.items.map((item) => (
              <li key={item.id} className="flex flex-col">
                <Item
                  item={item}
                  busy={busy}
                  onContinue={props.onContinue}
                  onRepair={props.onRepair}
                  onShowCode={props.onShowCode}
                />
              </li>
            ))}
          </ol>
        )}
        {busy && phaseWords[props.phase] && (
          <p
            role="status"
            className="mt-3 flex items-center gap-2 text-[13px] text-secondary"
          >
            <Spinner className="size-3.5 border-[1.5px]" />
            {phaseWords[props.phase]}
          </p>
        )}
        <div ref={end} />
      </div>
      <form onSubmit={send} className="border-t border-separator/60 p-3">
        {props.edited && (
          <p className="mb-2 flex items-center gap-1.5 px-1 text-[13px] text-secondary">
            <PencilLine className="size-3.5" aria-hidden />
            You changed the program by hand. Your next message shows the builder
            your version.
          </p>
        )}
        <label htmlFor="build-message" className="sr-only">
          Message to the builder
        </label>
        <div className="flex items-end gap-2">
          <textarea
            id="build-message"
            ref={box}
            rows={2}
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={(e) => {
              if (
                e.key === "Enter" &&
                !e.shiftKey &&
                !e.nativeEvent.isComposing
              ) {
                e.preventDefault()
                send()
              }
            }}
            placeholder={
              props.items.length
                ? "Ask for a change"
                : "Describe the app you want"
            }
            className="max-h-40 min-h-11 flex-1 resize-none rounded-[10px] bg-fill px-3 py-2.5 text-[16px] outline-none placeholder:text-tertiary focus-visible:ring-2 focus-visible:ring-accent"
          />
          {running ? (
            <button
              type="button"
              onClick={props.onStop}
              disabled={props.phase === "stopping"}
              aria-label="Stop"
              title="Stop"
              className="flex size-11 shrink-0 items-center justify-center rounded-full bg-label text-canvas disabled:opacity-40"
            >
              <Square className="size-4 fill-current" aria-hidden />
            </button>
          ) : (
            <button
              type="submit"
              disabled={!draft.trim() || busy}
              aria-label="Send"
              title="Send"
              className="flex size-11 shrink-0 items-center justify-center rounded-full bg-accent text-white disabled:opacity-40"
            >
              <ArrowUp className="size-5" aria-hidden />
            </button>
          )}
        </div>
      </form>
    </section>
  )
}

function Starters(props: { onPick: (text: string) => void }) {
  return (
    <div className="flex h-full flex-col justify-end gap-3 pb-2">
      <div className="px-1">
        <p className="text-[17px] font-semibold">What should this app do?</p>
        <p className="mt-1 text-[15px] text-secondary">
          Say it in your own words. The builder reads your collections, makes
          the ones the app needs, and writes the app beside this chat.
        </p>
      </div>
      <ul className="flex flex-col gap-2" aria-label="Ideas to start from">
        {STARTERS.map((s) => (
          <li key={s}>
            <button
              type="button"
              onClick={() => props.onPick(s)}
              className="w-full rounded-[10px] bg-fill px-3 py-2.5 text-left text-[15px] hover:bg-selected focus-visible:ring-2 focus-visible:ring-accent focus-visible:outline-none"
            >
              {s}
            </button>
          </li>
        ))}
      </ul>
    </div>
  )
}

function Item(props: {
  item: ChatItem
  busy: boolean
  onContinue: () => void
  onRepair: () => void
  onShowCode: () => void
}) {
  const { item } = props
  switch (item.type) {
    case "user":
      return (
        <div className="flex max-w-[85%] flex-col items-end self-end">
          <p className="rounded-[16px] rounded-br-[6px] bg-accent px-3.5 py-2 text-[15px] break-words whitespace-pre-wrap text-white">
            {item.text}
          </p>
          {item.withEdits && (
            <p className="mt-1 flex items-center gap-1 text-[12px] text-secondary">
              <PencilLine className="size-3" aria-hidden />
              Sent with your edits to the program
            </p>
          )}
        </div>
      )
    case "repair":
      return (
        <p className="flex items-center gap-2 self-start text-[13px] text-secondary">
          <Wrench className="size-3.5 shrink-0 text-warn" aria-hidden />
          {item.attempt > 0
            ? `The app had ${plural(item.problems, "problem")}. Asked the builder to fix ${item.problems === 1 ? "it" : "them"} (try ${item.attempt}).`
            : `Sent ${plural(item.problems, "problem")} back to the builder to fix.`}
        </p>
      )
    case "activity":
      return (
        <p className="flex items-center gap-2 self-start text-[13px] text-secondary">
          {item.state === "running" ? (
            <Spinner className="size-3.5 border-[1.5px]" />
          ) : item.state === "ok" ? (
            <Check className="size-3.5 shrink-0 text-ok" aria-hidden />
          ) : (
            <CircleAlert
              className="size-3.5 shrink-0 text-danger"
              aria-hidden
            />
          )}
          <span className="break-words">
            {item.words}
            {item.state === "failed" && (
              <span className="sr-only"> (failed)</span>
            )}
          </span>
        </p>
      )
    case "reply":
      return <Reply item={item} onShowCode={props.onShowCode} />
    case "notice":
      return (
        <div
          role={item.tone === "error" ? "alert" : "status"}
          className={cx(
            "self-stretch rounded-[12px] border px-3.5 py-3",
            item.tone === "error"
              ? "border-danger/40 bg-danger/5"
              : item.tone === "warn"
                ? "border-warn/40 bg-warn/5"
                : "border-separator/60 bg-fill/50"
          )}
        >
          <p
            className={cx(
              "text-[15px] font-semibold",
              item.tone === "error"
                ? "text-danger"
                : item.tone === "warn"
                  ? "text-warn"
                  : "text-label"
            )}
          >
            {item.title}
          </p>
          {item.message && (
            <p className="mt-1 text-[15px] break-words">{item.message}</p>
          )}
          {item.problems && (
            <details className="mt-2">
              <summary className="cursor-pointer text-[13px] text-secondary">
                The problems
              </summary>
              <pre className="mt-1 overflow-x-auto rounded-[8px] bg-fill p-2 font-mono text-[12px] whitespace-pre-wrap">
                {item.problems}
              </pre>
            </details>
          )}
          {(item.link || item.action) && (
            <div className="mt-2 flex flex-wrap gap-x-5 gap-y-1">
              {item.link && (
                <a
                  href={item.link.href}
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex min-h-9 items-center gap-1 text-[15px] font-semibold text-accent-text"
                >
                  {item.link.label}
                  <ExternalLink className="size-3.5" aria-hidden />
                </a>
              )}
              {item.action && (
                <button
                  type="button"
                  disabled={props.busy}
                  onClick={
                    item.action === "continue"
                      ? props.onContinue
                      : props.onRepair
                  }
                  className="min-h-9 text-[15px] font-semibold text-accent-text disabled:opacity-40"
                >
                  {item.action === "continue" ? "Continue" : "Try Again"}
                </button>
              )}
            </div>
          )}
        </div>
      )
  }
}

function Reply(props: {
  item: Extract<ChatItem, { type: "reply" }>
  onShowCode: () => void
}) {
  const { parts, streaming, cut } = props.item
  const writing = parts.open && streaming
  return (
    <div className="flex max-w-[92%] flex-col gap-2 self-start">
      {parts.before && (
        <p className="text-[15px] break-words whitespace-pre-wrap">
          {parts.before}
        </p>
      )}
      {parts.program !== null && (
        <button
          type="button"
          onClick={props.onShowCode}
          className="flex items-center gap-2 self-start rounded-[10px] bg-fill px-3 py-2 text-left text-[13px] hover:bg-selected focus-visible:ring-2 focus-visible:ring-accent focus-visible:outline-none"
        >
          {writing ? (
            <Spinner className="size-3.5 border-[1.5px]" />
          ) : (
            <Code2 className="size-4 text-secondary" aria-hidden />
          )}
          <span>
            {writing
              ? "Writing the app"
              : cut || parts.open
                ? "Left the app unfinished"
                : "Wrote the app"}
            ,{" "}
            <span className="text-secondary">
              {plural(parts.lines, "line")}
            </span>
          </span>
        </button>
      )}
      {parts.after && (
        <p className="text-[15px] break-words whitespace-pre-wrap">
          {parts.after}
        </p>
      )}
    </div>
  )
}

function plural(n: number, word: string): string {
  return `${n} ${word}${n === 1 ? "" : "s"}`
}

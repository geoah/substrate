import type { ToolLineCall } from "@substrate/chat"
import type { SubstrateClient } from "@substrate/client"
import {
  describeProgramErrors,
  hasBlockingErrors,
  type ProgramError,
} from "../runtime"
import {
  extractProgram,
  readHeader,
  sameProgram,
  type ProgramHeader,
  type ReplyParts,
} from "./program"
import {
  chatPath,
  openStream,
  readChatStream,
  stopThread,
  threadVerbPath,
  type ChatEvent,
} from "./stream"
import {
  canContinue,
  causeWords,
  isEdit,
  refusalWords,
  toolWords,
  type Refusal,
} from "./words"

/** One entry of the chat, in the order it happened. */
export type ChatItem =
  | {
      type: "user"
      id: string
      text: string
      /** The message also carried the program the owner changed by hand. */
      withEdits?: boolean
    }
  | {
      /** The problems sent back to the builder, by the build itself. */
      type: "repair"
      id: string
      attempt: number
      problems: number
    }
  | {
      type: "reply"
      id: string
      turn: number
      text: string
      parts: ReplyParts
      streaming: boolean
      /** The run ended before the reply did: a stop, a failure, a limit. */
      cut?: boolean
    }
  | {
      type: "activity"
      id: string
      words: string
      state: "running" | "ok" | "failed"
    }
  | {
      type: "notice"
      id: string
      tone: "info" | "ok" | "warn" | "error"
      title: string
      message?: string
      link?: Refusal["link"]
      /** The one thing the owner can do about it from here. */
      action?: "continue" | "repair"
      /** The program's problems, one per line. */
      problems?: string
    }

export type BuildPhase =
  | "idle"
  | "loading"
  | "sending"
  | "streaming"
  | "checking"
  | "saving"
  | "stopping"

export interface BuildState {
  phase: BuildPhase
  items: readonly ChatItem[]
  thread?: string
  /** What the preview draws: the reply's program as it streams, else the
   * working one. */
  preview: string
  previewStreaming: boolean
  /** The program that last drew without blocking problems: saved, or the
   * record's. A build never replaces it with one that does not draw. */
  working: string
  /** The last check's problems, of the program the build last tried. */
  problems: readonly ProgramError[]
}

/** What a save writes: the program, what its header says, the thread. */
export interface BuildSave {
  program: string
  header: ProgramHeader
  thread?: string
}

/** The copy of the program a builder changes with its edit tool: a draft
 * record under the app's id. A turn about a program that exists names it
 * in the chat's context, so a change is a few exact replacements there and
 * not the program answered whole. */
export interface BuildDraft {
  /** Its record path, `~/apps/draft/<id>`, as a chat's context names it. */
  path: string
  /** The draft's program, or null where there is no draft. */
  read: () => Promise<string | null>
  /** Writes the program as the draft's. */
  write: (program: string) => Promise<void>
}

export interface BuildDeps {
  client: SubstrateClient
  /** The builder agent's id, `~/apps/builder`, or what answers it when a
   * message is sent: a new app's builder is picked at its first message. */
  agent: string | (() => string)
  /** Draws a program and answers its problems once they settle. */
  check: (program: string) => Promise<ProgramError[]>
  /** Writes the app record; answers whether the write was kept. */
  save: (save: BuildSave) => Promise<boolean>
  /** Where the builder changes a program that exists. Without one, and
   * wherever the draft cannot be written, a change is answered whole. */
  draft?: BuildDraft
  /** Hears the thread the first time a run names it. */
  onThread?: (thread: string) => void
  newId?: () => string
  /** How many times a build sends problems back before it gives up. */
  maxRepairs?: number
}

const REPAIR_LEAD =
  "The program you wrote has problems, so it was not saved. Fix them and answer with the whole program again."
const REPAIR_DRAFT_LEAD =
  "The program has problems as it stands in the draft, so it was not saved. Fix them there."
const EDIT_LEAD =
  "I changed the program by hand since your last answer. Build on it as it stands now:"
const DRAFT_LEAD =
  "The draft holds the program as it stands now, which is not as you left it. View it before you change it."
const REBUILD_LEAD =
  "Build this app again with the components you have now. Its program below was written for a set of components that is gone, so none of it can be kept as written: keep what it does and the records it is over, and write it anew."
/** What the chat shows for a rebuild, in place of the old program. */
const REBUILD_WORDS = "Build this app again"
const MESSAGE_KIND = "substrate.reamde.dev/llm/message"
const THREAD_KIND = "substrate.reamde.dev/llm/thread"

/** The message that sends a program's problems back to the builder: to
 * fix in the draft where the program is there, else to answer whole. */
export function repairMessage(
  errors: readonly ProgramError[],
  inDraft = false
): string {
  return `${inDraft ? REPAIR_DRAFT_LEAD : REPAIR_LEAD}\n\nProblems:\n${describeProgramErrors(errors)}`
}

/** The request to build an app again whose program is in a component
 * library this build no longer draws: the old program goes along as what
 * the app did, to be written anew. */
export function rebuildMessage(program: string): string {
  return `${REBUILD_LEAD}\n\n\`\`\`\n${program.trim()}\n\`\`\``
}

/** The owner's words, led by a note that the draft is not as the builder
 * left it: they changed the program by hand, or its last change was not
 * saved. */
export function draftedMessage(text: string): string {
  return `${DRAFT_LEAD}\n\n${text}`
}

/** The owner's words, led by the program they changed by hand. */
export function editedMessage(program: string, text: string): string {
  return `${EDIT_LEAD}\n\n\`\`\`openui-lang\n${program.trim()}\n\`\`\`\n\n${text}`
}

/** A stored user message as the chat shows it: the owner's words, a note
 * that it carried their edits, or a repair the build sent. */
export function readUserMessage(id: string, content: string): ChatItem {
  if (
    content.startsWith(REPAIR_LEAD) ||
    content.startsWith(REPAIR_DRAFT_LEAD)
  ) {
    const problems = content
      .split("\n")
      .filter((l) => l.startsWith("- [")).length
    return { type: "repair", id, attempt: 0, problems }
  }
  if (content.startsWith(EDIT_LEAD)) {
    const close = content.indexOf("\n```\n", EDIT_LEAD.length)
    const text = close >= 0 ? content.slice(close + 5).trim() : ""
    return { type: "user", id, text, withEdits: true }
  }
  if (content.startsWith(REBUILD_LEAD))
    return { type: "user", id, text: REBUILD_WORDS }
  if (content.startsWith(DRAFT_LEAD))
    return {
      type: "user",
      id,
      text: content.slice(DRAFT_LEAD.length).trim(),
      withEdits: true,
    }
  return { type: "user", id, text: content }
}

/** Whether a tool call is the builder replacing text in a draft. */
function isDraftEdit(tool: string | undefined, args?: string): boolean {
  if (!isEdit(tool)) return false
  try {
    const a = JSON.parse(args ?? "{}") as { op?: unknown }
    return a.op === "replace"
  } catch {
    return false
  }
}

/** A tool call on the chat, under its line's id. */
interface StartedCall {
  id: string
  call: ToolLineCall
}

interface RunOutcome {
  /** `ok`, `stopped`, `overbudget`, `error`, or `refused` before a run
   * started, or `lost` when the stream ended and could not be found
   * again. */
  status: string
  cause?: string
  retryAfter?: number
  /** Every turn's text of the run, in turn order. */
  text: string
}

/** One build: the chat with the builder, the program it writes, the
 * check, the repairs and the save. A screen subscribes to its state. */
export class BuildSession {
  private state: BuildState
  private listeners = new Set<() => void>()
  private deps: BuildDeps
  private ctrl: AbortController | null = null
  private seq = 0
  /** The program the builder last wrote or was last shown. When the working
   * program differs, the owner changed it by hand. */
  private told = ""
  /** The draft's program as this session last read or wrote it; null is
   * not known, and read before it is relied on. */
  private drafted: string | null = null
  /** The draft's program when the running turn began, which tells an edit
   * the builder made from none; null is a turn with no draft. */
  private base: string | null = null
  private disposed = false

  constructor(
    deps: BuildDeps,
    initial?: { working?: string; thread?: string }
  ) {
    this.deps = deps
    const working = initial?.working ?? ""
    this.told = working
    this.state = {
      phase: "idle",
      items: [],
      thread: initial?.thread,
      preview: working,
      previewStreaming: false,
      working,
      problems: [],
    }
  }

  getState = (): BuildState => this.state

  subscribe = (fn: () => void): (() => void) => {
    this.listeners.add(fn)
    return () => this.listeners.delete(fn)
  }

  private set(patch: Partial<BuildState>) {
    if (this.disposed) return
    this.state = { ...this.state, ...patch }
    for (const fn of this.listeners) fn()
  }

  private id(): string {
    return this.deps.newId?.() ?? `item-${++this.seq}`
  }

  private push(item: ChatItem) {
    this.set({ items: [...this.state.items, item] })
  }

  private update(id: string, patch: Partial<ChatItem>) {
    this.set({
      items: this.state.items.map((i) =>
        i.id === id ? ({ ...i, ...patch } as ChatItem) : i
      ),
    })
  }

  get busy(): boolean {
    return this.state.phase !== "idle"
  }

  /** The owner changed the working program by hand since the builder last
   * saw it. */
  get edited(): boolean {
    return (
      this.state.working.trim() !== "" &&
      !sameProgram(this.state.working, this.told)
    )
  }

  /** A program the owner saved from Code: it is the working one now, and
   * the builder hears of it with the next message. */
  savedByHand(program: string) {
    this.set({ working: program, preview: program, problems: [] })
  }

  /** The record changed under the build (another window, a reload of the
   * record): its program is the working one while nothing runs. */
  adoptWorking(program: string) {
    if (this.busy || sameProgram(program, this.state.working)) return
    const wasTold = sameProgram(this.state.working, this.told)
    this.set({ working: program, preview: program })
    if (wasTold) this.told = program
  }

  /** Reads an earlier chat back, and attaches to its turn if one runs. */
  async resume(thread: string): Promise<void> {
    this.set({ phase: "loading", thread })
    try {
      const page = await this.deps.client.list({
        kinds: [MESSAGE_KIND],
        properties: { thread: { eq: thread } },
        orderBy: "turn:asc,createdAt:asc",
        first: 500,
      })
      const items: ChatItem[] = []
      let told = ""
      const toolOk = new Map<string, boolean>()
      for (const r of page.records)
        if (
          r.properties.role === "tool" &&
          typeof r.properties.toolCallId === "string"
        )
          toolOk.set(r.properties.toolCallId, r.properties.ok !== false)
      for (const r of page.records) {
        const role = r.properties.role
        const content =
          typeof r.properties.content === "string" ? r.properties.content : ""
        const turn =
          typeof r.properties.turn === "number" ? r.properties.turn : 0
        if (role === "user" && content.trim()) {
          items.push(readUserMessage(r.id, content))
          if (content.startsWith(EDIT_LEAD)) {
            const m = extractProgram(content)
            if (m.program) told = m.program
          }
        } else if (role === "assistant") {
          if (content.trim()) {
            const parts = extractProgram(content)
            if (parts.program) told = parts.program
            items.push({
              type: "reply",
              id: r.id,
              turn,
              text: content,
              parts,
              streaming: false,
              cut:
                typeof r.properties.cutBy === "string" &&
                r.properties.cutBy !== "",
            })
          }
          const calls = Array.isArray(r.properties.toolCalls)
            ? (r.properties.toolCalls as Record<string, unknown>[])
            : []
          calls.forEach((c, n) => {
            const callId = typeof c.id === "string" ? c.id : ""
            const failed = toolOk.get(callId) === false
            items.push({
              type: "activity",
              id: callId ? `tool:${callId}` : `${r.id}/${n}`,
              words: toolWords(
                {
                  name: typeof c.name === "string" ? c.name : "",
                  callable:
                    typeof c.callable === "string" ? c.callable : undefined,
                  arguments:
                    typeof c.arguments === "string" ? c.arguments : undefined,
                  line: c.line,
                },
                failed ? "action" : "done"
              ),
              state: failed ? "failed" : "ok",
            })
          })
        }
      }
      // A draft is what the builder last saw or left, whatever its replies
      // held: a change made there is in no reply.
      const draft = await this.readDraft()
      if (draft !== null) told = draft
      if (told) this.told = told
      this.set({ items: [...items, ...this.state.items] })
      const row = await this.deps.client.record(THREAD_KIND, thread)
      // A chat another agent began (a builder a later build renamed or
      // dropped) is not this builder's to continue: the next message
      // starts a new one, which the record then names.
      const began = (row?.properties.agent as { ref?: unknown } | undefined)
        ?.ref
      if (typeof began === "string" && !began.endsWith(`/${this.agentId()}`)) {
        this.set({ phase: "idle", thread: undefined, items: [] })
        return
      }
      if (row?.properties.status === "running") {
        // What the turn began from is not known here: the working program
        // stands in, so a draft the turn changed is checked and saved.
        this.base = draft !== null ? this.state.working : null
        this.set({ phase: "streaming" })
        const outcome = await this.run(
          (signal) =>
            openStream(
              this.deps.client,
              "GET",
              threadVerbPath(thread, "events"),
              undefined,
              signal
            ),
          { attaching: true }
        )
        await this.settle(outcome, 0)
        return
      }
    } catch (e) {
      this.push({
        type: "notice",
        id: this.id(),
        tone: "warn",
        title: "The earlier chat did not load",
        message: refusalWords(e, this.deps.client.server).message,
      })
    }
    this.set({ phase: "idle" })
  }

  /** Sends the owner's message, and builds from the reply. */
  async send(text: string): Promise<void> {
    const words = text.trim()
    if (!words || this.busy) return
    const withEdits = this.edited
    const working = this.state.working
    this.push({ type: "user", id: this.id(), text: words, withEdits })
    this.set({ phase: "sending" })
    const drafted = await this.syncDraft(working)
    const message = !withEdits
      ? words
      : drafted
        ? draftedMessage(words)
        : editedMessage(working, words)
    if (withEdits) this.told = working
    await this.turn(message, 0, drafted ? working : null)
  }

  /** Builds again an app whose program is in a component library that is
   * gone: the old program goes to the builder as what the app did. */
  async rebuild(program: string): Promise<void> {
    if (!program.trim() || this.busy) return
    this.push({ type: "user", id: this.id(), text: REBUILD_WORDS })
    await this.turn(rebuildMessage(program), 0)
  }

  /** Continue: the builder goes on with a turn that stopped, failed or ran
   * out of budget. */
  async continueRun(): Promise<void> {
    const thread = this.state.thread
    if (!thread || this.busy) return
    this.dropAction()
    this.set({ phase: "sending" })
    // The turn it continues may have changed the draft already, so what it
    // leaves there is told from the working program.
    const draft = await this.readDraft()
    this.base = draft !== null ? this.state.working : null
    const outcome = await this.run((signal) =>
      openStream(
        this.deps.client,
        "POST",
        threadVerbPath(thread, "continue"),
        undefined,
        signal
      )
    )
    await this.settle(outcome, 0)
  }

  /** Sends the last check's problems back once more, after the build gave
   * up. */
  async repairAgain(): Promise<void> {
    if (this.busy || !hasBlockingErrors(this.state.problems)) return
    this.dropAction()
    const errors = this.state.problems
    this.push({
      type: "repair",
      id: this.id(),
      attempt: 1,
      problems: errors.length,
    })
    this.set({ phase: "sending" })
    // The problems are of the program the build last tried.
    const tried = this.told
    const drafted = await this.syncDraft(tried)
    await this.turn(repairMessage(errors, drafted), 1, drafted ? tried : null)
  }

  /** Stops the running turn. The stream then ends with the stop's `done`. */
  async stop(): Promise<void> {
    const { phase, thread } = this.state
    if (phase !== "sending" && phase !== "streaming") return
    if (!thread) {
      this.ctrl?.abort()
      return
    }
    this.set({ phase: "stopping" })
    try {
      await stopThread(this.deps.client, thread)
    } catch (e) {
      this.ctrl?.abort()
      this.push({
        type: "notice",
        id: this.id(),
        tone: "warn",
        title: "The stop did not reach your substrate",
        message: refusalWords(e, this.deps.client.server).message,
      })
    }
  }

  dispose() {
    this.ctrl?.abort()
    this.disposed = true
    this.listeners.clear()
  }

  private dropAction() {
    this.set({
      items: this.state.items.map((i) =>
        i.type === "notice" && i.action ? { ...i, action: undefined } : i
      ),
    })
  }

  private agentId(): string {
    return typeof this.deps.agent === "function"
      ? this.deps.agent()
      : this.deps.agent
  }

  /** The draft's program, or null: no draft, or one that did not read. */
  private async readDraft(): Promise<string | null> {
    const draft = this.deps.draft
    if (!draft) return null
    try {
      this.drafted = await draft.read()
    } catch {
      this.drafted = null
    }
    return this.drafted
  }

  /** Makes the draft hold a program, writing it only where it differs, so
   * the version the builder knows stays good while nothing changed.
   * Answers whether the draft holds it. */
  private async syncDraft(program: string): Promise<boolean> {
    const draft = this.deps.draft
    if (!draft || !program.trim()) return false
    if (this.drafted === null) await this.readDraft()
    if (this.drafted === program) return true
    try {
      await draft.write(program)
      this.drafted = program
      return true
    } catch {
      // A repository without the draft kind yet, or a write that was
      // refused: the builder answers whole, as it did before drafts.
      this.drafted = null
      return false
    }
  }

  /** Shows the draft as the builder's last edit left it, while it works. */
  private async showDraft(): Promise<void> {
    const now = await this.readDraft()
    if (now === null || this.state.phase !== "streaming") return
    this.set({ preview: now, previewStreaming: true })
  }

  /** One turn of the builder. `base` is the program the draft holds as the
   * turn begins, which the chat's context then names; null is a turn with
   * no draft, answered whole. */
  private async turn(
    message: string,
    repairs: number,
    base: string | null = null
  ): Promise<void> {
    const thread = this.state.thread
    const draft = this.deps.draft
    this.base = draft ? base : null
    const outcome = await this.run((signal) =>
      openStream(
        this.deps.client,
        "POST",
        chatPath(this.agentId()),
        {
          ...(thread ? { thread } : {}),
          message,
          messageId: crypto.randomUUID(),
          ...(draft && base !== null ? { context: [draft.path] } : {}),
        },
        signal
      )
    )
    await this.settle(outcome, repairs)
  }

  private endCall({ id, call }: StartedCall, ok: boolean): void {
    this.update(id, {
      words: toolWords(call, ok ? "done" : "action"),
      state: ok ? "ok" : "failed",
    })
  }

  /** Reads one run's stream into the chat: its replies, its tool calls,
   * and how it ended. A stream that ends with no `done` (a dropped
   * connection, a reader that lagged) is attached again, twice at most. */
  private async run(
    open: (signal: AbortSignal) => Promise<ReadableStream<Uint8Array>>,
    opts: { attaching?: boolean } = {}
  ): Promise<RunOutcome> {
    const ctrl = new AbortController()
    this.ctrl = ctrl
    if (!opts.attaching) this.set({ phase: "sending" })
    const texts = new Map<number, string[]>()
    const replyIds = new Map<number, string>()
    const tools = new Map<string, StartedCall>()
    /** The calls that change the draft, whose end the preview follows. */
    const edits = new Set<string>()
    let lastTurn = -1
    const end: { v: RunOutcome | null } = { v: null }
    let reasoning: string | null = null

    const runText = () =>
      [...texts.entries()]
        .sort(([a], [b]) => a - b)
        .map(([, t]) => t.join(""))
        .filter((t) => t.trim())
        .join("\n\n")

    const onEvent = (e: ChatEvent) => {
      switch (e.kind) {
        case "thread":
          if (e.thread && e.thread !== this.state.thread) {
            this.set({ thread: e.thread })
            this.deps.onThread?.(e.thread)
          }
          if (this.state.phase === "sending") this.set({ phase: "streaming" })
          return
        case "delta": {
          if (this.state.phase === "sending") this.set({ phase: "streaming" })
          const turn = e.turn ?? (lastTurn < 0 ? 0 : lastTurn)
          lastTurn = turn
          if (reasoning) {
            this.update(reasoning, { state: "ok" })
            reasoning = null
          }
          // A turn's ordinal is unique in its thread: a reply the chat
          // already shows for it (read back before an attach) is this one.
          if (!replyIds.has(turn)) {
            const shown = this.state.items.find(
              (i) => i.type === "reply" && i.turn === turn && i.turn > 0
            )
            if (shown?.type === "reply") {
              replyIds.set(turn, shown.id)
              if (!texts.has(turn)) texts.set(turn, Array.from(shown.text))
            }
          }
          const cur = texts.get(turn) ?? []
          const piece = Array.from(e.text ?? "")
          if (e.at === undefined || e.at >= cur.length) cur.push(...piece)
          else cur.splice(e.at, piece.length, ...piece)
          texts.set(turn, cur)
          const text = cur.join("")
          const parts = extractProgram(text)
          let id = replyIds.get(turn)
          if (!id) {
            id = this.id()
            replyIds.set(turn, id)
            this.push({ type: "reply", id, turn, text, parts, streaming: true })
          } else this.update(id, { text, parts })
          const whole = extractProgram(runText())
          if (whole.program !== null)
            this.set({ preview: whole.program, previewStreaming: true })
          return
        }
        case "reasoning":
          if (!reasoning) {
            reasoning = this.id()
            this.push({
              type: "activity",
              id: reasoning,
              words: "Thinking",
              state: "running",
            })
          }
          return
        case "toolStarted": {
          if (e.id && tools.has(e.id)) return
          // A call's id is unique in its thread: one the chat already shows
          // (read back, or streamed before an attach) is the same call.
          const id = e.id ? `tool:${e.id}` : this.id()
          const call = {
            name: e.tool ?? "",
            callable: e.callable,
            arguments: e.args,
            line: e.line,
          }
          if (e.id) tools.set(e.id, { id, call })
          if (e.id && isDraftEdit(e.tool ?? e.callable, e.args)) edits.add(e.id)
          if (this.state.items.some((i) => i.id === id)) return
          this.push({
            type: "activity",
            id,
            words: toolWords(call, "doing"),
            state: "running",
          })
          return
        }
        case "toolFinished": {
          const started = e.id ? tools.get(e.id) : undefined
          if (started) this.endCall(started, e.ok !== false)
          if (e.id && edits.has(e.id) && e.ok !== false) void this.showDraft()
          return
        }
        case "compacted":
          this.push({
            type: "activity",
            id: this.id(),
            words: "Summarized the older part of this chat",
            state: "ok",
          })
          return
        case "done": {
          const r = e.result
          end.v = r
            ? {
                status: r.status,
                cause: r.cause,
                retryAfter: r.retryAfter,
                text: "",
              }
            : { status: "error", text: "" }
          return
        }
        case "error":
          end.v = {
            status: e.cause ? "error" : e.code === "auth" ? "auth" : "lost",
            cause: e.cause ?? e.code,
            retryAfter: e.retryAfter,
            text: "",
          }
          return
        case "idle":
          end.v = { status: e.status ?? "ok", text: "" }
          return
        default:
          // `lagged` ends the stream to be attached again; `truncated`,
          // `messageQueued` and `messageTaken` change nothing a build
          // shows, since it sends nothing while a turn runs.
          return
      }
    }

    // An attach is tried twice at most; a send's first open is the one
    // whose failure is a refusal.
    let attempts = opts.attaching ? 1 : 0
    let opener = open
    for (;;) {
      let opened = false
      try {
        const body = await opener(ctrl.signal)
        opened = true
        await readChatStream(body, onEvent)
      } catch (e) {
        if (!ctrl.signal.aborted && !opened && attempts === 0) {
          const r = refusalWords(e, this.deps.client.server)
          this.push({
            type: "notice",
            id: this.id(),
            tone: "error",
            title: r.title,
            message: r.message,
            link: r.link,
          })
          end.v = { status: "refused", text: "" }
          break
        }
      }
      if (ctrl.signal.aborted) {
        end.v = { status: "stopped", cause: "requested", text: "" }
        break
      }
      // An `error` event with no cause is the stream's own end, not the
      // turn's: the turn may still run, so it is attached again.
      if (end.v && end.v.status !== "lost") break
      const thread = this.state.thread
      if (!thread || attempts >= 2) {
        end.v = { status: "lost", text: "" }
        break
      }
      attempts++
      end.v = null
      opener = (signal) =>
        openStream(
          this.deps.client,
          "GET",
          threadVerbPath(thread, "events"),
          undefined,
          signal
        )
    }
    const ended: RunOutcome = end.v ?? { status: "lost", text: "" }
    if (reasoning) this.update(reasoning, { state: "ok" })
    for (const started of tools.values()) {
      const item = this.state.items.find((i) => i.id === started.id)
      if (item?.type === "activity" && item.state === "running")
        this.endCall(started, ended.status === "ok")
    }
    for (const id of replyIds.values())
      this.update(id, { streaming: false, cut: ended.status !== "ok" })
    if (this.ctrl === ctrl) this.ctrl = null
    let text = runText()
    // An attach that found the turn already settled streamed nothing of it:
    // the reply is the thread's newest assistant row.
    if (!text && ended.status === "ok" && this.state.thread)
      text = await this.lastReply(this.state.thread, (t) => {
        const id = this.id()
        this.push({
          type: "reply",
          id,
          turn: 0,
          text: t,
          parts: extractProgram(t),
          streaming: false,
        })
      })
    return { ...ended, text }
  }

  private async lastReply(
    thread: string,
    show: (text: string) => void
  ): Promise<string> {
    try {
      const page = await this.deps.client.list({
        kinds: [MESSAGE_KIND],
        properties: { thread: { eq: thread } },
        orderBy: "turn:desc,createdAt:desc",
        first: 1,
      })
      const r = page.records[0]
      const content =
        r && r.properties.role === "assistant" ? r.properties.content : ""
      if (typeof content !== "string" || !content) return ""
      if (!this.state.items.some((i) => i.id === r.id)) show(content)
      return content
    } catch {
      return ""
    }
  }

  /** What a run's end means for the app: check and save, repair, or say
   * why nothing was saved. */
  private async settle(outcome: RunOutcome, repairs: number): Promise<void> {
    const parts = extractProgram(outcome.text)
    const back = () =>
      this.set({ preview: this.state.working, previewStreaming: false })
    // What the builder left in the draft, where the turn had one and it is
    // not as the turn found it.
    const base = this.base
    this.base = null
    let edited: string | null = null
    if (base !== null && outcome.status !== "refused") {
      const now = await this.readDraft()
      if (this.disposed) return
      if (now !== null && now !== base) edited = now
    }

    if (outcome.status === "refused") {
      back()
      this.set({ phase: "idle" })
      return
    }
    if (outcome.status !== "ok") {
      back()
      // A turn that ended early may have left the draft half changed: the
      // builder hears of it with the next message, which puts it back.
      if (edited !== null) this.told = edited
      const stopped = outcome.status === "stopped"
      const lost = outcome.status === "lost"
      const auth = outcome.status === "auth"
      this.push({
        type: "notice",
        id: this.id(),
        tone: stopped ? "info" : "error",
        title: stopped
          ? "Stopped"
          : lost
            ? "The answer was cut off"
            : auth
              ? "Signed out"
              : "The builder did not finish",
        message: lost
          ? "The connection to your substrate ended before the answer did. Continue picks the chat up again."
          : auth
            ? "Your access to the substrate ended. Sign in again from Settings."
            : stopped
              ? parts.program !== null || edited !== null
                ? "Nothing was saved. Continue lets the builder go on."
                : undefined
              : causeWords(outcome.cause, outcome.status, outcome.retryAfter),
        action:
          this.state.thread &&
          (lost || canContinue(outcome.cause, outcome.status))
            ? "continue"
            : undefined,
      })
      this.set({ phase: "idle" })
      return
    }
    // A program answered whole wins over the draft: the builder wrote it
    // last, and the draft is made to hold it before the next turn.
    const answered =
      parts.program !== null && parts.program.trim() ? parts.program : null
    const program = answered ?? edited
    if (program === null || !program.trim()) {
      back()
      this.set({ phase: "idle" })
      return
    }

    this.told = program
    this.set({ phase: "checking", preview: program, previewStreaming: false })
    const errors = await this.deps.check(program)
    if (this.disposed) return
    this.set({ problems: errors })
    if (hasBlockingErrors(errors)) {
      const max = this.deps.maxRepairs ?? 2
      if (repairs < max) {
        this.push({
          type: "repair",
          id: this.id(),
          attempt: repairs + 1,
          problems: errors.filter((e) => e.severity !== "warning").length,
        })
        this.set({ phase: "sending" })
        const drafted = await this.syncDraft(program)
        await this.turn(
          repairMessage(errors, drafted),
          repairs + 1,
          drafted ? program : null
        )
        return
      }
      back()
      const kept = this.state.working.trim() !== ""
      if (!kept) this.set({ preview: program })
      this.push({
        type: "notice",
        id: this.id(),
        tone: "error",
        title: "The builder could not fix the app",
        message: kept
          ? `It tried ${max} times. Nothing was saved, and the preview keeps the last version that worked. Ask for a change, or let it try again.`
          : `It tried ${max} times, and nothing was saved. Ask for a change, or let it try again.`,
        problems: describeProgramErrors(errors),
        action: "repair",
      })
      this.set({ phase: "idle" })
      return
    }

    this.set({ phase: "saving" })
    const header = readHeader(program)
    const saved = await this.deps.save({
      program,
      header,
      thread: this.state.thread,
    })
    if (this.disposed) return
    if (saved) {
      this.set({ working: program, preview: program })
      this.push({
        type: "activity",
        id: this.id(),
        words: header.name ? `Saved ${header.name}` : "Saved the app",
        state: "ok",
      })
    } else {
      back()
      this.push({
        type: "notice",
        id: this.id(),
        tone: "error",
        title: "The app was not saved",
        message:
          "This browser could not keep the write. The preview keeps the last saved version.",
      })
    }
    this.set({ phase: "idle" })
  }
}

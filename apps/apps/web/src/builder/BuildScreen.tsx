import {
  BarButton,
  Spinner,
  cx,
  useMediaQuery,
  useRecord,
  useSubstrate,
  useWrites,
  useWriteState,
} from "@substrate/react"
import { ChevronLeft } from "lucide-react"
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from "react"
import {
  APP_KIND,
  AppKind,
  BUILDER_AGENTS,
  DRAFT_KIND,
  appTitle,
  hasProgram,
  type App,
  type AppDraft,
} from "../package"
import {
  createToolProvider,
  DEFAULT_LIBRARY,
  isLibraryId,
  libraryMetaOf,
  type LibraryId,
} from "../runtime"
import { ChatPane } from "./ChatPane"
import { chooseLibrary } from "./choose"
import { CodePane } from "./CodePane"
import { PreviewPane } from "./PreviewPane"
import { useProgramCheck } from "./ProgramCheck"
import { readHeader, sameProgram } from "./program"
import { BuildSession, type BuildSave, type BuildState } from "./turn"

export interface BuildScreenProps {
  /** The app being built: an app record's id, or a new id no record has
   * yet, which the build's first save creates. */
  appId: string
  /** The owner's first message, from the Apps screen's prompt box. */
  prompt?: string
  /** Called once the initial in-memory prompt is consumed by the session. */
  onPromptConsumed?: () => void
  /** The library the owner picked for a new app; absent, the chooser
   * picks at the first message. */
  library?: string
  onBack: () => void
  /** Leaves the build for the app's own page. */
  onOpen: () => void
}

const THREAD_KIND = "substrate.reamde.dev/llm/thread"

/** A new app's chat, kept in this browser until the first save writes it
 * on the record, so a reload before then finds the chat again. */
const threadKey = (appId: string) => `substrate-apps:build-thread:${appId}`
function rememberedThread(appId: string): string | undefined {
  try {
    return localStorage.getItem(threadKey(appId)) ?? undefined
  } catch {
    return undefined
  }
}
function rememberThread(appId: string, thread: string | null) {
  try {
    if (thread) localStorage.setItem(threadKey(appId), thread)
    else localStorage.removeItem(threadKey(appId))
  } catch {
    // A browser that keeps nothing loses the chat on a reload, no more.
  }
}

/** A new app's library, kept in this browser until the first save writes
 * it on the record, for the same reason. */
const libraryKey = (appId: string) => `substrate-apps:build-library:${appId}`
function rememberedLibrary(appId: string): LibraryId | undefined {
  try {
    const id = localStorage.getItem(libraryKey(appId))
    return isLibraryId(id) ? id : undefined
  } catch {
    return undefined
  }
}
function rememberLibrary(appId: string, library: LibraryId | null) {
  try {
    if (library) localStorage.setItem(libraryKey(appId), library)
    else localStorage.removeItem(libraryKey(appId))
  } catch {
    // As for the thread.
  }
}

type View = "chat" | "preview" | "code"

/** Whether an app's program is in a component library this build does
 * not draw: one an earlier build saved in OpenUI's default library. */
function builtElsewhere(app: App): boolean {
  return hasProgram(app.program) && !isLibraryId(app.library)
}

const idle: BuildState = {
  phase: "loading",
  items: [],
  preview: "",
  previewStreaming: false,
  working: "",
  problems: [],
}

/** A build: the chat with the builder beside Preview and Code, side by
 * side on a wide window and one at a time on a narrow one. */
export function BuildScreen(props: BuildScreenProps) {
  const read = useRecord(AppKind, props.appId)
  const { client } = useSubstrate()
  const writes = useWrites()
  const writeState = useWriteState(AppKind, props.appId)
  const wide = useMediaQuery("(min-width: 900px)")
  const tools = useMemo(() => createToolProvider(client), [client])
  // The library the app is drawn with and built in. A built app's record
  // names it; a new app's is the owner's pick, or the chooser's at the
  // first message, and undefined until then.
  const [library, setLibrary] = useState<LibraryId | undefined>(undefined)
  const libraryRef = useRef<LibraryId | undefined>(undefined)
  const [choosing, setChoosing] = useState(false)
  const pick = useCallback((id: LibraryId) => {
    libraryRef.current = id
    setLibrary(id)
  }, [])
  const checker = useProgramCheck(tools, library)

  const app = read.value
  const appRef = useRef<App | undefined>(app)
  useLayoutEffect(() => {
    appRef.current = app
  })
  const ready = read.state !== "loading"

  const save = useCallback(
    async (s: BuildSave): Promise<boolean> => {
      const current = appRef.current
      const thread = s.thread ? `${THREAD_KIND}/${s.thread}` : undefined
      const drawn = libraryMetaOf(libraryRef.current)
      const draft: Partial<AppDraft> = {
        program: s.program,
        library: drawn.id,
        libraryVersion: drawn.version,
      }
      if (s.header.name) draft.name = s.header.name
      if (s.header.description) draft.description = s.header.description
      if (s.header.icon) draft.icon = s.header.icon
      if (thread && current?.thread?.id !== s.thread) draft.thread = thread
      if (current) {
        const r = await writes.change(
          APP_KIND,
          props.appId,
          AppKind.write(draft)
        )
        return r.kept
      }
      draft.name = s.header.name || "Untitled app"
      const r = await writes.create(APP_KIND, props.appId, AppKind.write(draft))
      if (r.kept && thread) rememberThread(props.appId, null)
      if (r.kept) rememberLibrary(props.appId, null)
      return r.kept
    },
    [writes, props.appId]
  )

  // The session reads its check and save through refs, so it is made once.
  const deps = useRef({ check: checker.check, save })
  useLayoutEffect(() => {
    deps.current = { check: checker.check, save }
  })
  const [session, setSession] = useState<BuildSession | null>(null)
  const promptSent = useRef(false)

  /** Sends a message, first picking the library a new app is built in:
   * the builder is that library's, so it is settled before any message. */
  const sendWith = useCallback(
    async (s: BuildSession, text: string) => {
      if (!libraryRef.current) {
        setChoosing(true)
        const chosen = await chooseLibrary(client, text)
        setChoosing(false)
        // The owner may have left, or a save may have named it meanwhile.
        if (!libraryRef.current) {
          pick(chosen)
          if (!appRef.current) rememberLibrary(props.appId, chosen)
        }
      }
      await s.send(text)
    },
    [client, pick, props.appId]
  )

  useEffect(() => {
    if (!ready) return
    const current = appRef.current
    // An app saved in a component library this build no longer draws has
    // no program it can show or change: it is built again, in a new chat,
    // in the library apps are built in now.
    const gone = !!current && builtElsewhere(current)
    const working =
      current && hasProgram(current.program) && !gone ? current.program : ""
    const thread = gone
      ? undefined
      : (current?.thread?.id ?? rememberedThread(props.appId))
    // An app with a program or a chat is in the library its record names.
    // One with neither has not been built: its library is still open.
    const known = gone
      ? DEFAULT_LIBRARY
      : current && (working || current.thread)
        ? libraryMetaOf(current.library).id
        : isLibraryId(props.library)
          ? props.library
          : rememberedLibrary(props.appId)
    if (known) pick(known)
    const s = new BuildSession(
      {
        client,
        agent: () => BUILDER_AGENTS[libraryRef.current ?? DEFAULT_LIBRARY],
        check: (p) => deps.current.check(p),
        save: (x) => deps.current.save(x),
        // The draft is under the app's own id, so it is there before the
        // app's record is: a first build that does not draw is repaired
        // in it. Written straight to the server, since a build is online.
        draft: {
          path: `${DRAFT_KIND}/${props.appId}`,
          read: async () => {
            const r = await client.record(DRAFT_KIND, props.appId)
            const program = r?.properties.program
            return typeof program === "string" ? program : null
          },
          write: async (program) => {
            await client.put(DRAFT_KIND, props.appId, { program })
          },
        },
        newId: () => crypto.randomUUID(),
        onThread: (thread) => {
          const now = appRef.current
          if (!now) rememberThread(props.appId, thread)
          else if (now.thread?.id !== thread)
            void writes.change(APP_KIND, props.appId, {
              thread: `${THREAD_KIND}/${thread}`,
            })
        },
      },
      { working, thread }
    )
    setSession(s)
    // Deferred, so a development double mount starts it once.
    const start = setTimeout(() => {
      void (async () => {
        if (thread) await s.resume(thread)
        if (props.prompt && !promptSent.current) {
          promptSent.current = true
          props.onPromptConsumed?.()
          await sendWith(s, props.prompt)
        }
      })()
    }, 0)
    return () => {
      clearTimeout(start)
      s.dispose()
    }
    // A build is opened once per app: later changes to the record reach the
    // session through `adoptWorking`, and the prompt is sent once.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ready, client, props.appId])

  const state = useSyncExternalStore(
    session?.subscribe ?? noSubscribe,
    session?.getState ?? (() => idle)
  )

  const stale = !!app && builtElsewhere(app)
  const recordProgram =
    app && hasProgram(app.program) && !stale ? app.program : ""
  useEffect(() => {
    if (session && recordProgram) session.adoptWorking(recordProgram)
  }, [session, recordProgram])

  const [view, setView] = useState<View>("chat")
  const [tab, setTab] = useState<"preview" | "code">("preview")
  const shown: View = wide ? tab : view
  const showCode = () => (wide ? setTab("code") : setView("code"))

  // The Code box follows the working program until the owner types: null
  // is no edit of their own.
  const [edit, setEdit] = useState<string | null>(null)
  const draft = edit ?? state.working
  const writing = state.phase !== "idle" && state.phase !== "loading"
  const codeText = writing && state.previewStreaming ? state.preview : draft

  const saveByHand = async (program: string) => {
    const ok = await save({
      program,
      header: readHeader(program),
      thread: state.thread,
    })
    if (!ok) return
    session?.savedByHand(program)
    setEdit(null)
  }

  const header = readHeader(state.preview)
  const title = app ? appTitle(app) : header.name || "New App"
  const saveWords = saveState({
    exists: !!app,
    writeState,
    phase: state.phase,
    unsaved: edit !== null && !sameProgram(edit, state.working),
  })

  const chat = session ? (
    <ChatPane
      items={state.items}
      phase={state.phase}
      edited={session.edited}
      onSend={(t) => void sendWith(session, t)}
      onStop={() => void session.stop()}
      onContinue={() => void session.continueRun()}
      onRepair={() => void session.repairAgain()}
      onShowCode={showCode}
      className={cx("min-h-0", wide ? "flex-1" : "h-full")}
    />
  ) : (
    <div className="flex flex-1 items-center justify-center rounded-[14px] bg-card text-secondary">
      <Spinner />
    </div>
  )

  const preview = (
    <PreviewPane
      program={state.preview}
      streaming={state.previewStreaming}
      building={
        choosing || state.phase === "sending" || state.phase === "streaming"
      }
      toolProvider={tools}
      library={library}
      empty={
        read.state === "failed"
          ? { title: "Couldn't read this app", words: read.words }
          : {
              title: "Nothing built yet",
              words:
                "Say what you want in the chat, and the app takes shape here.",
            }
      }
    />
  )

  const code = (
    <CodePane
      draft={codeText}
      onDraft={(t) => {
        setEdit(sameProgram(t, state.working) ? null : t)
      }}
      working={state.working}
      streaming={state.previewStreaming}
      readOnly={writing}
      toolProvider={tools}
      library={library}
      onSave={(p) => void saveByHand(p)}
    />
  )

  const workTabs = (
    <div
      role="tablist"
      aria-label="Preview or code"
      className="flex gap-1 rounded-full bg-fill p-1"
    >
      {(["preview", "code"] as const).map((p) => (
        <button
          key={p}
          type="button"
          role="tab"
          aria-selected={tab === p}
          onClick={() => setTab(p)}
          className={cx(
            "rounded-full px-3 py-1 text-[15px]",
            tab === p ? "bg-card font-semibold shadow-sm" : "text-secondary"
          )}
        >
          {p === "preview" ? "Preview" : "Code"}
        </button>
      ))}
    </div>
  )

  return (
    <div
      className="flex h-dvh flex-col bg-grouped"
      data-screen="build"
      data-phase={state.phase}
    >
      <header className="flex shrink-0 items-center gap-3 px-4 pt-2 pb-2">
        <BarButton onClick={props.onBack} aria-label="Apps">
          <ChevronLeft className="size-6" aria-hidden />
        </BarButton>
        <div className="min-w-0 flex-1">
          <h1 className="flex items-center gap-2 text-[17px] font-semibold">
            <span className="truncate">{title}</span>
            {library && (
              <span
                className="shrink-0 rounded-full bg-fill px-2 py-0.5 text-[12px] font-medium text-secondary"
                data-library={library}
                title={libraryMetaOf(library).blurb}
              >
                {libraryMetaOf(library).label}
              </span>
            )}
          </h1>
          <p
            className={cx("truncate text-[13px]", saveWords.tone)}
            data-save-state={choosing ? "choosing" : saveWords.key}
          >
            {choosing ? "Choosing how to draw it" : saveWords.words}
          </p>
        </div>
        <BarButton onClick={props.onOpen} disabled={!app}>
          Open
        </BarButton>
      </header>
      {stale && app && session && (
        <div
          className="mx-4 mb-2 flex flex-wrap items-center gap-3 rounded-[14px] bg-card px-4 py-3"
          data-rebuild=""
        >
          <p className="min-w-0 flex-1 basis-64 text-[15px]">
            This app was built with a set of components Substrate Apps no longer
            draws. Building it again keeps its records and writes its screens
            anew.
          </p>
          <button
            type="button"
            className="min-h-9 rounded-full bg-accent px-4 text-[15px] font-semibold text-white disabled:opacity-50"
            disabled={state.phase !== "idle"}
            onClick={() => void session.rebuild(app.program)}
          >
            Build It Again
          </button>
        </div>
      )}

      {!wide && (
        <div
          role="tablist"
          aria-label="Chat, preview or code"
          className="mx-4 mb-2 grid shrink-0 grid-cols-3 gap-1 rounded-full bg-fill p-1"
        >
          {(["chat", "preview", "code"] as const).map((v) => (
            <button
              key={v}
              type="button"
              role="tab"
              aria-selected={view === v}
              onClick={() => setView(v)}
              className={cx(
                "relative rounded-full py-1.5 text-[15px]",
                view === v
                  ? "bg-card font-semibold shadow-sm"
                  : "text-secondary"
              )}
            >
              {v === "chat" ? "Chat" : v === "preview" ? "Preview" : "Code"}
              {v === "preview" &&
                state.previewStreaming &&
                view !== "preview" && (
                  <span
                    className="absolute top-1.5 ml-1 inline-block size-1.5 rounded-full bg-accent motion-safe:animate-pulse"
                    aria-label="drawing"
                  />
                )}
            </button>
          ))}
        </div>
      )}

      <div
        className={cx(
          "min-h-0 flex-1 px-4 pb-4",
          wide && "grid grid-cols-[minmax(340px,2fr)_3fr] gap-4"
        )}
      >
        {(wide || shown === "chat") && (
          <div className={cx("flex min-h-0 flex-col", !wide && "h-full")}>
            {chat}
          </div>
        )}
        {(wide || shown !== "chat") && (
          <section
            aria-label={shown === "code" ? "Code" : "Preview"}
            className={cx(
              "flex min-h-0 flex-col gap-3 rounded-[14px] bg-card p-3",
              !wide && "h-full"
            )}
          >
            {wide && (
              <div className="flex items-center justify-between gap-3">
                {workTabs}
                {state.previewStreaming && (
                  <span className="flex items-center gap-2 text-[13px] text-secondary">
                    <Spinner className="size-3.5 border-[1.5px]" />
                    Drawing as it arrives
                  </span>
                )}
              </div>
            )}
            {shown === "code" ? code : preview}
          </section>
        )}
      </div>
      {checker.element}
    </div>
  )
}

function noSubscribe() {
  return () => {}
}

/** The header's line on where the app stands with the substrate. */
function saveState(s: {
  exists: boolean
  writeState: "pending" | "parked" | undefined
  phase: BuildState["phase"]
  unsaved: boolean
}): { key: string; words: string; tone: string } {
  if (s.writeState === "parked")
    return {
      key: "refused",
      words: "Not saved: your substrate refused the change. See Settings.",
      tone: "text-danger",
    }
  if (s.phase === "saving" || s.writeState === "pending")
    return { key: "saving", words: "Saving…", tone: "text-secondary" }
  if (s.unsaved)
    return {
      key: "unsaved",
      words: "Unsaved changes in Code",
      tone: "text-warn",
    }
  if (s.phase === "streaming" || s.phase === "sending")
    return { key: "building", words: "Building…", tone: "text-secondary" }
  if (s.phase === "checking")
    return { key: "checking", words: "Checking…", tone: "text-secondary" }
  if (!s.exists)
    return { key: "new", words: "Not saved yet", tone: "text-secondary" }
  return { key: "saved", words: "Saved", tone: "text-secondary" }
}

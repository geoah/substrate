import {
  Renderer,
  useRendererQuery,
  type ActionEvent,
  type RendererQueryState,
} from "@openuidev/react-lang"
import { ProblemBox, Spinner, useMediaQuery } from "@substrate/react"
import "./styles.css"
import {
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type RefObject,
} from "react"
import { createPortal } from "react-dom"
import { handleAction } from "./actions"
import {
  AppRuntimeContext,
  type AppRuntime,
  type Refusals,
} from "./components/context"
import { isFatal, type ProgramError } from "./errors"
import {
  ThemeScopeContext,
  isLibraryId,
  libraryMetaOf,
  useLibraryState,
} from "./libraries"
import { Provenance } from "./Provenance"
import { useLiveRefresh } from "./refresh"
import { toolActivity, type ToolProvider } from "./tools"

export interface AppRendererProps {
  /** The OpenUI Lang program: a stored app's, or a reply as it streams. */
  program: string
  initialState?: Record<string, unknown>
  onStateUpdate?: (state: Record<string, unknown>) => void
  /** Which component library the program is written in, as the app's
   * record names it; the app library when absent. One this build does not
   * draw (an app an earlier build saved) is said so, and nothing is
   * drawn. */
  library?: string
  /** While true the program is still arriving: the renderer draws what has
   * arrived and holds its forms. */
  isStreaming?: boolean
  /** The tools the program's `Query` and `Mutation` statements call. A
   * provider `createToolProvider` made also refreshes the program's queries
   * when a kind they read changes. */
  toolProvider?: ToolProvider
  /** Every problem as it stands, `[]` once none is left. Called only when
   * the set changes. */
  onErrors?: (errors: ProgramError[]) => void
  /** Every event the runtime does not handle itself: a
   * `continue_conversation` (`@ToAssistant`, or a button with no action),
   * which a built app ignores, and a library action. `@OpenUrl` is handled
   * here and never reaches it. */
  onAction?: (event: ActionEvent) => void
  /** Shows the dashboard Data Provenance inspector panel and enables
   * clicking components to trace their queries and formulas. */
  inspectSources?: boolean
  onInspectSourcesChange?: (open: boolean) => void
  /** Fires once the target OpenUI component library finishes loading. */
  onReady?: () => void
  /** Disables remote image fetching (used during streaming/offscreen checks). */
  allowRemoteImages?: boolean
  className?: string
}

/** The words of a tool's refusal, without OpenUI's `Query "x" failed:`
 * frame around them. */
function refusalWords(error: ProgramError): string {
  return error.message.replace(/^(Query|Mutation) "[^"]*" failed: /, "")
}

function at(error: ProgramError): string {
  return error.statementId ? `${error.statementId}: ` : ""
}

/** One program, drawn with the component library it is written in, in the
 * system's light or dark. A query the server refused hides the program
 * behind a notice with its words and Try Again, so a refusal never reads
 * as no rows; a refused mutation is said in the dock, which stays in the
 * window, and in an open Dialog; a program that draws nothing says so.
 * After a write the program's queries read again without being asked. */
export function AppRenderer(props: AppRendererProps) {
  const mode = useMediaQuery("(prefers-color-scheme: dark)") ? "dark" : "light"
  const meta = libraryMetaOf(props.library)
  const {
    library: loaded,
    error: libraryError,
    retry: retryLibrary,
  } = useLibraryState(props.library)
  const scopedLibrary = useContext(ThemeScopeContext)
  const {
    onErrors,
    onAction,
    onReady,
    toolProvider,
    isStreaming = false,
  } = props
  useEffect(() => {
    if (loaded) onReady?.()
  }, [loaded, onReady])
  const [dock, setDock] = useState<HTMLElement | null>(null)
  const [body, setBody] = useState<HTMLDivElement | null>(null)
  const [frame, setFrame] = useState<HTMLElement | null>(null)
  const wide = useWide(frame)
  // The renderer's element again, as something an effect may write to.
  const frameRef = useRef<HTMLElement | null>(null)
  const mountFrame = useCallback((el: HTMLElement | null) => {
    frameRef.current = el
    setFrame(el)
  }, [])
  useFill(frameRef, dock)
  const last = useRef("[]")
  const [errors, setErrors] = useState<ProgramError[]>([])
  // The renderer reports on every parse; a caller hears a change alone.
  const report = useCallback(
    (next: ProgramError[]) => {
      const key = JSON.stringify(next)
      if (key === last.current) return
      last.current = key
      setErrors(next)
      onErrors?.(next)
    },
    [onErrors]
  )

  const query = useRef<RendererQueryState | null>(null)
  const pending = useRef(false)
  // OpenUI gives a host no call that runs every query again; its retry
  // does, when no query has failed (it then invalidates them all). With a
  // failure standing, it retries the failed ones, and the rest run again
  // once the failure clears.
  const refresh = useCallback(() => {
    const q = query.current
    if (!q) return
    if (q.errors.length) pending.current = true
    q.retry()
  }, [])
  const onQuery = useCallback((q: RendererQueryState) => {
    query.current = q
    if (pending.current && !q.errors.length && !q.isLoading) {
      pending.current = false
      q.retry()
    }
  }, [])
  useLiveRefresh(toolProvider, refresh)
  const [dismissed, setDismissed] = useState("[]")
  // What the program's writes go through. A program never runs its
  // queries again after one: tools createToolProvider made say when they
  // wrote (useLiveRefresh), and any others (rows in memory, a test's) are
  // heard here. And a write tried again is a refusal not yet dismissed,
  // though the server may refuse it in the same words.
  const live = toolActivity(toolProvider) !== undefined
  const forget = useCallback(() => setDismissed("[]"), [])
  const readAgain = useCallback(() => {
    setTimeout(refresh, 0)
  }, [refresh])
  const tools = useHeardWrites(
    toolProvider,
    forget,
    live ? undefined : readAgain
  )

  const act = useCallback(
    (event: ActionEvent) => handleAction(event, onAction),
    [onAction]
  )

  const fatal = isStreaming ? [] : errors.filter(isFatal)
  // The writes the server refused, as text: dismissing it holds until a
  // write is tried again or another is refused.
  const refused = JSON.stringify(
    errors
      .filter((e) => e.source === "mutation")
      .map((e) => [at(e), refusalWords(e)])
  )
  const refusals = useMemo<Refusals | undefined>(() => {
    if (refused === "[]" || refused === dismissed) return undefined
    const each = JSON.parse(refused) as [string, string][]
    return {
      words: each.map(([who, why]) => who + why),
      reasons: each.map(([, why]) => why),
      dismiss: () => setDismissed(refused),
    }
  }, [refused, dismissed])
  // What Substrate Apps' own components reach beyond the program: the
  // owner's substrate, where the tools were made over one, the dock, and
  // what the server refused.
  const activity = toolActivity(toolProvider)
  const client = activity?.client
  const allowRemoteImages = !isStreaming && props.allowRemoteImages !== false
  const isRecordImageUrl = useMemo(
    () => (activity ? (url: string) => activity.hasImageUrl(url) : undefined),
    [activity]
  )
  const runtime = useMemo<AppRuntime>(
    () => ({
      client,
      dock,
      wide,
      refusals,
      allowRemoteImages,
      isRecordImageUrl,
    }),
    [client, dock, wide, refusals, allowRemoteImages, isRecordImageUrl]
  )

  if (props.library && !isLibraryId(props.library))
    return (
      <div
        className={props.className}
        data-app-renderer=""
        data-app-notice="library"
      >
        <div className="overflow-hidden rounded-[10px] bg-grouped">
          <ProblemBox
            title="This app needs building again"
            message={`It was built with a set of components (${props.library}) that Substrate Apps no longer draws. Build it again and it comes back in the set apps are built with now, over the same records.`}
          />
        </div>
      </div>
    )

  if (!loaded)
    return libraryError ? (
      <div
        className={props.className}
        data-app-renderer=""
        data-app-library={meta.id}
        data-app-notice="library-error"
      >
        <div className="overflow-hidden rounded-[10px] bg-grouped">
          <ProblemBox
            title="Could not load component library"
            message={libraryError.message}
            action={{ title: "Retry", onClick: retryLibrary }}
          />
        </div>
      </div>
    ) : (
      <div
        className={props.className}
        data-app-renderer=""
        data-app-library={meta.id}
        data-app-loading=""
      >
        <div className="flex justify-center py-12 text-secondary">
          <Spinner />
        </div>
      </div>
    )

  const { library, Theme } = loaded
  const content = (
    <AppRuntimeContext.Provider value={runtime}>
      <div
        ref={mountFrame}
        className={props.className}
        data-app-renderer=""
        data-app-library={loaded.id}
        data-app-inspect={props.inspectSources ? "sources" : undefined}
      >
        {/* First in the document and last on the screen (components.css
         * orders it): what moves between screens comes before the screen
         * it moves to, for a keyboard and for a screen reader. */}
        <div className="sa-dock" ref={setDock} data-app-dock="" />
        {refusals &&
          dock &&
          createPortal(
            <div
              className="sa-dock-notice overflow-hidden rounded-[10px] bg-grouped"
              data-app-notice="mutation"
            >
              <ProblemBox
                role="alert"
                title="That change wasn't saved"
                message={
                  <ul className="space-y-1">
                    {refusals.words.map((words, i) => (
                      <li key={i}>{words}</li>
                    ))}
                  </ul>
                }
                action={{ title: "Dismiss", onClick: refusals.dismiss }}
              />
            </div>,
            dock
          )}
        {fatal.length > 0 && (
          <div
            className="overflow-hidden rounded-[10px] bg-grouped"
            data-app-notice="fatal"
          >
            <ProblemBox
              title="This app draws nothing"
              message={
                <ul className="list-disc space-y-1 pl-5">
                  {fatal.map((e, i) => (
                    <li key={i}>{e.message}</li>
                  ))}
                </ul>
              }
            />
          </div>
        )}
        <Renderer.Root
          response={props.program}
          initialState={props.initialState}
          onStateUpdate={props.onStateUpdate}
          library={library}
          isStreaming={isStreaming}
          toolProvider={tools ?? null}
          onError={report}
          onAction={act}
        >
          <QueryBridge onQuery={onQuery} />
          <Renderer.QueryError>
            <QueryProblem />
          </Renderer.QueryError>
          {props.inspectSources && (
            <Provenance
              surface={body}
              onClose={
                props.onInspectSourcesChange
                  ? () => props.onInspectSourcesChange?.(false)
                  : undefined
              }
            />
          )}
          <div className="sa-app-body" ref={setBody}>
            {/* OpenUI's own mark is a ring in the corner, where an app
             * has its head's icons: a line along the top instead. */}
            <Renderer.QueryLoading>
              <span
                className="sa-loading"
                role="status"
                aria-label="Reading the records"
              />
            </Renderer.QueryLoading>
            <Renderer.Content />
          </div>
        </Renderer.Root>
      </div>
    </AppRuntimeContext.Provider>
  )

  return scopedLibrary === loaded.id ? (
    content
  ) : (
    <Theme mode={mode}>{content}</Theme>
  )
}

// The width a program is drawn for a desk at. components.css lays its
// components out for the same width, in its container queries.
const WIDE = 640

/** Whether the renderer is at least a desk's width, measured before the
 * first paint and again whenever it changes. */
function useWide(frame: HTMLElement | null): boolean {
  const [wide, setWide] = useState(false)
  useLayoutEffect(() => {
    if (!frame) return
    const measure = () => setWide(frame.getBoundingClientRect().width >= WIDE)
    measure()
    if (typeof ResizeObserver === "undefined") return
    const observer = new ResizeObserver(measure)
    observer.observe(frame)
    return () => observer.disconnect()
  }, [frame])
  return wide
}

const WRITES: readonly string[] = [
  "create_record",
  "update_record",
  "delete_record",
]

/** A provider whose writes say when they begin and when they have
 * landed in the program. */
function useHeardWrites(
  provider: ToolProvider | null | undefined,
  began: () => void,
  landed: (() => void) | undefined
): ToolProvider | null | undefined {
  return useMemo(() => {
    if (!provider) return provider
    const heard: ToolProvider = { ...provider }
    for (const name of WRITES) {
      const write = provider[name]
      if (!write) continue
      heard[name] = async (args) => {
        began()
        const result = await write(args)
        landed?.()
        return result
      }
    }
    return heard
  }, [provider, began, landed])
}

/** What scrolls an element: the nearest thing around it that scrolls
 * down, or null for the window. */
function scrollerOf(el: HTMLElement): HTMLElement | null {
  for (
    let p = el.parentElement;
    p && p !== document.body && p !== document.documentElement;
    p = p.parentElement
  ) {
    const overflow = getComputedStyle(p).overflowY
    if (overflow === "auto" || overflow === "scroll") return p
  }
  return null
}

/** While something floats in the dock, tells the stylesheet two lengths,
 * as --sa-fill and --sa-tail on the renderer: how tall the renderer is
 * when it reaches the foot of what scrolls it, and how much of the page
 * stands under it there (a surface's padding, the page's). With them a
 * screen of two rows is as tall as the window, and the dock rests at the
 * window's foot there and holds that one place as a long screen scrolls:
 * a bar of screens does not move when a person goes from one to another.
 * Both are measured, since each host frames a program its own way. */
function useFill(
  frameRef: RefObject<HTMLElement | null>,
  dock: HTMLElement | null
): void {
  useLayoutEffect(() => {
    // The dock is drawn inside the renderer, so when there is one there
    // is the other.
    const frame = frameRef.current
    if (!frame || !dock) return
    let said = ""
    const fit = () => {
      if (dock.childElementCount === 0 || frame.offsetParent === null) return
      const port = scrollerOf(frame)
      const view = (port ?? document.documentElement).clientHeight
      // Made taller than the window for the measure, so that the page
      // must scroll and what follows the renderer in it can be read off.
      frame.style.minHeight = `${view * 3}px`
      const box = frame.getBoundingClientRect()
      const top = port
        ? box.top - port.getBoundingClientRect().top + port.scrollTop
        : box.top + window.scrollY
      const whole = (port ?? document.documentElement).scrollHeight
      const tail = Math.max(0, Math.round(whole - top - box.height))
      frame.style.minHeight = ""
      const fill = Math.max(0, Math.floor(view - top - tail))
      const now = `${fill} ${tail}`
      if (now === said) return
      said = now
      frame.style.setProperty("--sa-fill", `${fill}px`)
      frame.style.setProperty("--sa-tail", `${tail}px`)
    }
    fit()
    // The dock fills and empties as the program draws: the first thing in
    // it is what makes the renderer fill the window.
    const filled = new MutationObserver(fit)
    filled.observe(dock, { childList: true })
    window.addEventListener("resize", fit)
    const sized =
      typeof ResizeObserver === "undefined" ? null : new ResizeObserver(fit)
    // What is around the renderer changes size when the window does, and
    // when something above it comes or goes.
    if (frame.parentElement) sized?.observe(frame.parentElement)
    const port = scrollerOf(frame)
    if (port) sized?.observe(port)
    return () => {
      filled.disconnect()
      sized?.disconnect()
      window.removeEventListener("resize", fit)
      frame.style.removeProperty("--sa-fill")
      frame.style.removeProperty("--sa-tail")
    }
  }, [frameRef, dock])
}

/** Hands the renderer's query state to the host on every change. */
function QueryBridge(props: { onQuery: (q: RendererQueryState) => void }) {
  const q = useRendererQuery()
  const { onQuery } = props
  useEffect(() => onQuery(q), [q, onQuery])
  return null
}

function QueryProblem() {
  const { errors, retry, isLoading } = useRendererQuery()
  return (
    <div
      className="overflow-hidden rounded-[10px] bg-grouped"
      data-app-notice="query"
    >
      <ProblemBox
        role="alert"
        title="Couldn't read this app's records"
        message={
          <ul className="space-y-1">
            {errors.map((e, i) => (
              <li key={i}>
                {at(e)}
                {refusalWords(e)}
              </li>
            ))}
          </ul>
        }
        action={{ title: "Try Again", onClick: retry, disabled: isLoading }}
      />
    </div>
  )
}

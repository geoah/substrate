import {
  BarButton,
  NavBar,
  ProblemBox,
  Spinner,
  useRecord,
  useSubstrate,
} from "@substrate/react"
import { Database, Pencil } from "lucide-react"
import { useEffect, useMemo, useRef, useState, type RefObject } from "react"
import { AppKind, appTitle, hasProgram } from "../package"
import {
  AppFrame,
  AppRenderer,
  createToolProvider,
  isFatal,
  isLibraryId,
  libraryMetaOf,
  SAMPLE_PROGRAM,
  useLibrary,
  type AppRendererProps,
  type ProgramError,
} from "../runtime"
import { compatible } from "../runtime/compatibility"
import { viewState } from "../runtime/view"
import { AppIcon, appIconName } from "./AppIcon"
import { InstallApp } from "./InstallApp"

// A new revision can reuse a variable for a different purpose. Mount once
// per revision, after reading preferences, so queries start with the right filters.
function SavedRenderer({
  id,
  version,
  ...props
}: AppRendererProps & { id: string; version: number }) {
  const { storage } = useSubstrate()
  const [initial, setInitial] = useState<Record<string, unknown>>()
  useEffect(() => {
    let active = true
    async function restore() {
      let values: Record<string, unknown> = {}
      try {
        const saved = await storage.readView?.(id)
        if (
          saved &&
          typeof saved === "object" &&
          "version" in saved &&
          saved.version === version &&
          "values" in saved
        )
          values = viewState(saved.values)
      } catch {
        // The repository may have closed in another tab.
      }
      if (active) setInitial(values)
    }
    void restore()
    return () => {
      active = false
    }
  }, [storage, id, version])
  if (!initial) return <Spinner />
  return (
    <AppRenderer
      {...props}
      initialState={initial}
      onStateUpdate={(state) => {
        void storage
          .writeView?.(id, { version, values: viewState(state) })
          .catch(() => {
            /* A full cache must not block interaction. */
          })
      }}
    />
  )
}

function Notice(props: {
  tone: "informative" | "caution"
  title: string
  message: React.ReactNode
}) {
  return (
    <div className="overflow-hidden rounded-[10px] bg-card">
      <ProblemBox
        tone={props.tone}
        title={props.title}
        message={props.message}
      />
    </div>
  )
}

/** How much of the window's top the bar covers: a heading under it is not
 * on the screen. */
const BAR_PX = 60

/** Whether the app draws its own name as a heading that is on the screen
 * now. An app's head is its name in large type, and the bar above would
 * say it a second time: the bar leaves its copy out while the app's own is
 * in sight, and shows it once that has scrolled away, as a large title
 * and its bar do. An app with no such heading keeps the bar's. */
function useNameOnScreen(
  screen: RefObject<HTMLElement | null>,
  name: string
): boolean {
  const [shown, setShown] = useState(false)
  useEffect(() => {
    const root = screen.current
    const want = name.trim().toLowerCase()
    if (!root || want === "" || typeof IntersectionObserver === "undefined")
      return
    let seen: IntersectionObserver | undefined
    let watched: Element | null = null
    // The program draws after its queries answer, and again as it is
    // used: the heading is looked for each time what is drawn changes.
    const look = () => {
      const heading =
        [
          ...root.querySelectorAll(
            '[data-app-renderer] [role="heading"], [data-app-renderer] :is(h1, h2)'
          ),
        ].find(
          (h) =>
            !h.closest("dialog") && h.textContent?.trim().toLowerCase() === want
        ) ?? null
      if (heading === watched) return
      seen?.disconnect()
      watched = heading
      if (!heading) {
        setShown(false)
        return
      }
      seen = new IntersectionObserver(
        (entries) => setShown(entries.some((e) => e.isIntersecting)),
        { rootMargin: `-${BAR_PX}px 0px 0px 0px` }
      )
      seen.observe(heading)
    }
    look()
    const drawn = new MutationObserver(look)
    drawn.observe(root, { childList: true, subtree: true })
    return () => {
      drawn.disconnect()
      seen?.disconnect()
    }
  }, [screen, name])
  return shown
}

/** One app, full width under a slim bar: its icon and name, Edit App (its
 * build, named so it never reads as a row's own Edit) and back. An app with no program yet draws the library's sample,
 * with a notice. Warn when a library change may affect the program. */
export function AppScreen(props: {
  id: string
  onBack: () => void
  onEdit: () => void
}) {
  const read = useRecord(AppKind, props.id)
  const { client } = useSubstrate()
  const tools = useMemo(() => createToolProvider(client), [client])
  const [errors, setErrors] = useState<ProgramError[]>([])
  const [inspectSources, setInspectSources] = useState(false)
  const screen = useRef<HTMLDivElement>(null)
  const named = useNameOnScreen(screen, read.value ? appTitle(read.value) : "")

  const app = read.value
  const loaded = useLibrary(app?.library)
  const otherLibrary = useMemo(
    () =>
      !!app &&
      hasProgram(app.program) &&
      isLibraryId(app.library) &&
      !!loaded &&
      !compatible(loaded, app.libraryVersion, app.program),
    [app, loaded]
  )
  const showSources =
    !!app &&
    hasProgram(app.program) &&
    isLibraryId(app.library) &&
    libraryMetaOf(app.library).id === "openui-dashboard"

  if (!app) {
    return (
      <div className="w-full" data-screen="app">
        <NavBar onBack={props.onBack} backLabel="Apps" />
        <div className="mx-auto max-w-2xl px-4">
          {read.state === "loading" ? (
            <div className="flex justify-center py-16 text-secondary">
              <Spinner />
            </div>
          ) : read.state === "failed" ? (
            <div className="py-8">
              <div className="overflow-hidden rounded-[10px] bg-card">
                <ProblemBox
                  title="Couldn't read this app"
                  message={read.words}
                  action={{ title: "Try Again", onClick: read.retry }}
                />
              </div>
            </div>
          ) : (
            <div className="py-16 text-center">
              <p className="text-[17px] font-semibold">No such app</p>
              <p className="mt-1 text-[15px] text-secondary">
                This app is not in your repository: it was deleted, or the
                address is wrong.
              </p>
              <button
                type="button"
                onClick={props.onBack}
                className="mt-4 min-h-11 text-[15px] font-semibold text-accent-text"
              >
                Back to Apps
              </button>
            </div>
          )}
        </div>
      </div>
    )
  }

  const built = hasProgram(app.program)
  const icon = appIconName(app.icon)
  const drawnWith = libraryMetaOf(app.library)
  // Data problems the renderer says itself, beside the program; a fatal
  // one it says in place of the program. These are what is wrong with the
  // program's text.
  const programProblems = errors.filter(
    (e) => (e.source === "parser" || e.source === "runtime") && !isFatal(e)
  )

  return (
    // Less room under an app than under the other screens: what floats in
    // an app (its bar of screens) rests this far above the window's foot.
    <div ref={screen} className="w-full pb-4" data-screen="app">
      <NavBar
        title={
          // Still the page's heading for a screen reader while the app's
          // own name is in sight: only what is seen is left out.
          <span
            className={`inline-flex max-w-full items-center gap-2 transition-opacity duration-200 ${named ? "opacity-0" : ""}`}
            data-app-title={named ? "under" : "bar"}
          >
            <AppIcon name={app.icon} />
            <span className="truncate">{appTitle(app)}</span>
          </span>
        }
        onBack={props.onBack}
        backLabel="Apps"
        actions={
          <div className="flex items-center gap-2">
            {built && (
              <InstallApp
                key={`${icon}:${appTitle(app)}`}
                icon={icon}
                id={app.id}
                name={appTitle(app)}
              />
            )}
            {showSources && (
              <BarButton
                aria-label="Sources"
                title="Sources"
                prominent={inspectSources}
                aria-pressed={inspectSources}
                onClick={() => setInspectSources((open) => !open)}
              >
                <Database className="size-5 sm:hidden" aria-hidden />
                <span className="hidden sm:inline">Sources</span>
              </BarButton>
            )}
            <BarButton
              aria-label="Edit App"
              title="Edit App"
              onClick={props.onEdit}
            >
              <Pencil className="size-5 sm:hidden" aria-hidden />
              <span className="hidden sm:inline">Edit App</span>
            </BarButton>
          </div>
        }
      />
      <AppFrame
        library={built ? app.library : undefined}
        above={
          (!built || otherLibrary) && (
            <>
              {!built && (
                <Notice
                  tone="informative"
                  title="Not built yet"
                  message="This app has no program yet, so this is a sample of what the component library draws, over no records of yours. Edit App builds it."
                />
              )}
              {otherLibrary && (
                <Notice
                  tone="caution"
                  title="Saved for another library version"
                  message={`This app uses ${drawnWith.id} ${app.libraryVersion || "(unknown version)"}. Some controls may work differently in ${drawnWith.version}. Use Edit App to rebuild it.`}
                />
              )}
            </>
          )
        }
        below={
          programProblems.length > 0 && (
            <Notice
              tone="caution"
              title="The program has problems"
              message={
                <ul className="list-disc space-y-1 pl-5">
                  {programProblems.map((e, i) => (
                    <li key={i}>
                      {e.statementId ? `${e.statementId}: ` : ""}
                      {e.message}
                    </li>
                  ))}
                </ul>
              }
            />
          )
        }
      >
        {built ? (
          <SavedRenderer
            key={JSON.stringify([app.id, app.version])}
            id={app.id}
            version={app.version}
            program={app.program}
            library={app.library || "none"}
            toolProvider={tools}
            inspectSources={showSources && inspectSources}
            onInspectSourcesChange={setInspectSources}
            onErrors={setErrors}
          />
        ) : (
          <AppRenderer program={SAMPLE_PROGRAM} onErrors={setErrors} />
        )}
      </AppFrame>
    </div>
  )
}

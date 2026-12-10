import { uuidv7 } from "@substrate/client"
import {
  AccessBanner,
  Alert,
  BarButton,
  Confirm,
  Field,
  LargeTitle,
  LinkStatus,
  NavBar,
  RefusedBanner,
  Spinner,
  useKindWrites,
  useLinkedStatus,
  useListed,
  useRecords,
  useSubstrate,
} from "@substrate/react"
import { Plus, Settings, Trash2 } from "lucide-react"
import { useMemo, useState, type FormEvent } from "react"
import { AppKind, DRAFT_KIND, appTitle, type App } from "../package"
import {
  DEFAULT_LIBRARY,
  LIBRARY_IDS,
  LIBRARY_META,
  type LibraryId,
} from "../runtime"
import { AppIcon } from "./AppIcon"
import { NoProviderKey } from "./NoProviderKey"

/** The header a new app's program starts as, before a build writes the
 * rest: the three comment lines the builder writes too. */
function starterProgram(name: string): string {
  return `# name: ${name}\n# icon: app-window\n# description:\n`
}

/** The owner's apps as cards, the box that starts a new one from a prompt,
 * and New App, which makes an empty one by name. */
export function AppsScreen(props: {
  onOpen: (id: string) => void
  onBuild: (id: string, prompt?: string, library?: LibraryId) => void
  onSettings: () => void
}) {
  const records = useRecords(AppKind)
  const listed = useListed(AppKind)
  const link = useLinkedStatus()
  const writes = useKindWrites(AppKind)
  const { client } = useSubstrate()
  const [naming, setNaming] = useState(false)
  const [name, setName] = useState("")
  const [deleting, setDeleting] = useState<App | null>(null)
  const apps = useMemo(
    () =>
      [...records].sort(
        (a, b) =>
          appTitle(a).localeCompare(appTitle(b)) || a.id.localeCompare(b.id)
      ),
    [records]
  )

  const create = async () => {
    const trimmed = name.trim()
    if (!trimmed) return
    const written = await writes.create({
      name: trimmed,
      program: starterProgram(trimmed),
      library: DEFAULT_LIBRARY,
      libraryVersion: LIBRARY_META[DEFAULT_LIBRARY].version,
    })
    if (!written.kept) return
    setNaming(false)
    setName("")
    props.onOpen(written.id)
  }

  return (
    <div className="mx-auto w-full max-w-4xl pb-16" data-screen="apps">
      <NavBar
        actions={
          <>
            <BarButton aria-label="New App" onClick={() => setNaming(true)}>
              <Plus className="size-5" aria-hidden />
            </BarButton>
            <BarButton aria-label="Settings" onClick={props.onSettings}>
              <Settings className="size-5" aria-hidden />
            </BarButton>
          </>
        }
      />
      <LargeTitle>Apps</LargeTitle>
      <LinkStatus status={link.status} words={link.words} />
      <AccessBanner className="mx-4 mb-4" />
      <RefusedBanner className="mx-4 mb-4" onOpenSettings={props.onSettings} />
      <div className="px-4">
        <NoProviderKey className="mb-4" />
        <PromptBox
          onStart={(prompt, library) =>
            props.onBuild(uuidv7(), prompt, library)
          }
        />
        {apps.length > 0 ? (
          <ul className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {apps.map((app) => (
              <li key={app.id}>
                <AppCard
                  app={app}
                  onOpen={() => props.onOpen(app.id)}
                  onDelete={() => setDeleting(app)}
                />
              </li>
            ))}
          </ul>
        ) : !listed ? (
          <div className="flex justify-center py-16 text-secondary">
            <Spinner />
          </div>
        ) : (
          <div className="py-16 text-center">
            <p className="text-[20px] font-semibold">No apps yet</p>
            <p className="mt-1 text-[15px] text-secondary">
              Say what you want above, and the builder makes it.
            </p>
          </div>
        )}
      </div>

      <Alert
        open={naming}
        title="New App"
        message="An empty app, by name. Build it from its page."
        onCancel={() => setNaming(false)}
        buttons={[
          { label: "Cancel", role: "cancel", onClick: () => setNaming(false) },
          {
            label: "Create",
            disabled: !name.trim(),
            onClick: () => void create(),
          },
        ]}
      >
        <div className="overflow-hidden rounded-[10px] bg-card">
          <Field label="Name" value={name} onChange={setName} autoFocus />
        </div>
      </Alert>

      <Confirm
        open={!!deleting}
        title={`Delete ${deleting ? appTitle(deleting) : "this app"}?`}
        message="The app is deleted from your substrate. The records it shows are not."
        confirm="Delete"
        onCancel={() => setDeleting(null)}
        onConfirm={() => {
          const app = deleting
          setDeleting(null)
          if (!app) return
          void writes.remove(app.id)
          // Its builder's draft goes with it; one that is not there, or a
          // delete that does not land, leaves nothing an owner sees.
          client.delete(DRAFT_KIND, app.id).catch(() => undefined)
        }}
      />
    </div>
  )
}

function AppCard(props: {
  app: App
  onOpen: () => void
  onDelete: () => void
}) {
  const title = appTitle(props.app)
  return (
    <div
      className="relative flex h-full flex-col rounded-[14px] bg-card p-4"
      data-app-card={props.app.id}
    >
      <button
        type="button"
        onClick={props.onOpen}
        className="flex flex-1 flex-col items-start gap-3 text-left after:absolute after:inset-0 after:rounded-[14px] focus-visible:outline-none focus-visible:after:ring-2 focus-visible:after:ring-accent"
      >
        <span
          aria-hidden
          className="flex size-11 items-center justify-center rounded-[10px] bg-accent text-white"
        >
          <AppIcon name={props.app.icon} className="size-6 shrink-0" />
        </span>
        <span className="min-w-0">
          <span className="block text-[17px] font-semibold break-words">
            {title}
          </span>
          {props.app.description && (
            <span className="mt-0.5 block text-[15px] break-words text-secondary">
              {props.app.description}
            </span>
          )}
        </span>
      </button>
      <button
        type="button"
        aria-label={`Delete ${title}`}
        onClick={props.onDelete}
        className="absolute top-3 right-3 z-10 rounded-full p-2 text-secondary hover:bg-fill hover:text-danger focus-visible:ring-2 focus-visible:ring-accent focus-visible:outline-none"
      >
        <Trash2 className="size-4" aria-hidden />
      </button>
    </div>
  )
}

/** The box that starts a new app: what the owner wants, in their words. */
/** What a new app is drawn as: the builder's own pick, or the owner's. */
const DRAWN_AS: { id: LibraryId | "auto"; label: string; blurb: string }[] = [
  {
    id: "auto",
    label: "Auto",
    blurb: "The builder picks what fits what you ask for.",
  },
  ...LIBRARY_IDS.map((id) => ({
    id,
    label: LIBRARY_META[id].label,
    blurb: LIBRARY_META[id].blurb,
  })),
]

function PromptBox(props: {
  onStart: (prompt: string, library?: LibraryId) => void
}) {
  const [prompt, setPrompt] = useState("")
  const [as, setAs] = useState<LibraryId | "auto">("auto")
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (prompt.trim())
      props.onStart(prompt.trim(), as === "auto" ? undefined : as)
  }
  return (
    <form onSubmit={submit} className="mb-7 rounded-[14px] bg-card p-3">
      <label
        htmlFor="new-app-prompt"
        className="block px-1 pb-2 text-[13px] text-secondary"
      >
        A new app
      </label>
      <textarea
        id="new-app-prompt"
        rows={3}
        value={prompt}
        onChange={(e) => setPrompt(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) submit(e)
        }}
        placeholder="An app for the books I read"
        className="w-full resize-none bg-transparent px-1 text-[17px] outline-none placeholder:text-tertiary"
      />
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2 pt-1">
        <div className="min-w-0">
          <div
            role="radiogroup"
            aria-label="Draw it as"
            className="inline-flex gap-1 rounded-full bg-fill p-1"
          >
            {DRAWN_AS.map((option) => (
              <button
                key={option.id}
                type="button"
                role="radio"
                aria-checked={as === option.id}
                onClick={() => setAs(option.id)}
                className={
                  as === option.id
                    ? "min-h-8 rounded-full bg-card px-3 text-[13px] font-semibold shadow-sm"
                    : "min-h-8 rounded-full px-3 text-[13px] text-secondary"
                }
              >
                {option.label}
              </button>
            ))}
          </div>
          <p className="px-1 pt-1 text-[12px] text-secondary">
            {DRAWN_AS.find((o) => o.id === as)?.blurb}
          </p>
        </div>
        <BarButton type="submit" prominent disabled={!prompt.trim()}>
          Build
        </BarButton>
      </div>
    </form>
  )
}

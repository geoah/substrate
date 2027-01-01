import {
  Fragment,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react"
import { useQuery } from "@tanstack/react-query"
import { Link, Outlet, useRouterState } from "@tanstack/react-router"
import { SearchIcon } from "lucide-react"

import { guideTitle } from "@/lib/guide-steps"
import { ConsolePreferencesProvider } from "@/components/console-preferences"
import { AppSidebar, type SidebarPeek } from "@/components/app-sidebar"
import { CommandMenu } from "@/components/command-menu"
import { KindGlyph } from "@/components/identity/kind-glyph"
import { SectionBoundary } from "@/components/page-error"
import { ProviderBadge } from "@/components/identity/provider-badge"
import { ReleaseNotesDialog } from "@/components/release-notes-dialog"
import { StageTag } from "@/components/nav/stage-tag"
import { Button } from "@/components/ui/button"
import { Kbd } from "@/components/ui/kbd"
import {
  SidebarInset,
  SidebarTrigger,
  useSidebar,
} from "@/components/ui/sidebar"
import { TooltipProvider } from "@/components/ui/tooltip"
import { UnitsProvider } from "@/components/units-provider"
import { useTechnicalDetails } from "@/hooks/use-console-preferences"
import { usePageScroll } from "@/hooks/use-page-scroll"
import { useVisualViewportHeight } from "@/hooks/use-visual-viewport"
import {
  actorIdentity,
  agentName,
  providerInfo,
  providerOfKind,
  PROVIDERS_AUTHORITY,
} from "@/lib/actor-identity"
import { setActorDirectory } from "@/lib/actor-directory"
import { actorsQueryOptions } from "@/lib/api/actors"
import { CR_NAME } from "@/lib/api/changerequests"
import { CORE_AUTHORITY, CORE_PACKAGE_NAME, joinKind } from "@/lib/api/http"
import { kindsQueryOptions } from "@/lib/api/kinds"
import { MR_NAME } from "@/lib/api/mergerequests"
import { SECRET_KIND } from "@/lib/api/settings"
import {
  authorityTitle,
  collectionSource,
  packageTitle,
} from "@/lib/collections"
import {
  isMachinery,
  isSeededOwnerData,
  sharedOwnerDataGroup,
} from "@/lib/core-kinds"
import { kindByIdentity } from "@/lib/definition"
import {
  displayName,
  displayPlural,
  lowerFirst,
  packageDisplayName,
  untitled,
} from "@/lib/kind-names"
import { recordTitleQueryOptions } from "@/lib/reference-titles"
import { toolName } from "@/lib/tools"
import { brandedTitle, onSite } from "@/lib/site"
import { sandboxSections } from "@/lib/sandbox-sections"
import type { Stage } from "@/lib/stage"
import { cn } from "@/lib/utils"

export interface Crumb {
  label: string
  /** A crumb with an address links back to it; label-only crumbs render
   * inert. */
  to?: string
  /** An identifier (a reference segment, an id) set in the copyable voice. */
  mono?: boolean
  /** The kind whose glyph sits beside the label. */
  kind?: string
  /** The provider whose badge sits beside the label. */
  provider?: string
  /** The crumb names a record: the renderer reads its title, and `label` is
   * what shows until it lands. */
  record?: { kind: string; id: string }
  /** The place's release stage, as a pill after the label: Agents, whose
   * page has no title of its own for one. */
  stage?: Stage
}

const decode = (s: string) => {
  try {
    return decodeURIComponent(s)
  } catch {
    return s
  }
}

/** The crumbs a collection reads as: "Training / Training sessions" or
 * "From Google / Contacts" in everyday words, the first crumb opening the
 * package (the substrate's machinery opens its authority, whose name the
 * crumb is), and the reference spelled segment by segment in technical
 * mode. */
function collectionCrumbs(
  authority: string,
  pkg: string,
  name: string,
  technical: boolean,
  linkCollection: boolean
): Crumb[] {
  const kind = joinKind(authority, pkg, name)
  const collection = `/data/${authority}/${pkg}/${name}`
  if (technical) {
    return [
      { label: authority, to: `/data/${authority}`, mono: true },
      { label: pkg, to: `/data/${authority}/${pkg}`, mono: true },
      {
        label: name,
        kind,
        mono: true,
        ...(linkCollection && { to: collection }),
      },
    ]
  }
  // An owner-data kind of a machinery package is its own group, so the
  // collection is the only crumb ("Contacts", not "Contacts / Contacts"),
  // unless it shares a named group ("Assistant / Memories"), which has no
  // page of its own to link.
  if (isSeededOwnerData(kind)) {
    const shared = sharedOwnerDataGroup(kind)
    return [
      ...(shared ? [{ label: shared }] : []),
      {
        label: displayPlural(kind),
        kind,
        ...(linkCollection && { to: collection }),
      },
    ]
  }
  const provider = providerOfKind(kind)?.key
  return [
    {
      label: collectionSource(kind),
      to: isMachinery(authority, pkg)
        ? `/data/${authority}`
        : `/data/${authority}/${pkg}`,
      ...(provider && { provider }),
    },
    {
      label: displayPlural(kind),
      kind,
      ...(linkCollection && { to: collection }),
    },
  ]
}

/** Route depth as crumbs. Pure over the path and the reader's mode, so every
 * route the router serves can be checked to read as where it sits. */
// eslint-disable-next-line react-refresh/only-export-components -- a pure route reading, exported for its test
export function crumbsFor(
  pathname: string,
  technical = false,
  guideStep?: unknown
): Crumb[] {
  const [head, ...rest] = pathname.split("/").filter(Boolean).map(decode)
  switch (head) {
    case undefined:
      return [{ label: "Home" }]
    case "getting-started":
      return [{ label: guideTitle(guideStep) }]
    case "history":
    case "changelog":
      return [{ label: "History" }]
    case "search":
      return [{ label: "Search" }]
    case "scheduled":
      return [{ label: "Scheduled", stage: "beta" }]
    case "observations":
      if (rest[0] === "timeline") {
        return [
          { label: "Observations", to: "/observations" },
          { label: "Timeline" },
        ]
      }
      return [{ label: "Observations" }]
    // A bundle's own settings, the account and its tokens all redirect: the
    // first to its provider, the others here.
    case "settings":
      if (rest[0] === "sessions")
        return [{ label: "Settings", to: "/settings" }, { label: "Sessions" }]
      if (rest[0] === "apps")
        return [{ label: "Settings", to: "/settings" }, { label: "Apps" }]
      if (rest[0] === "assistants")
        return [
          { label: "Settings", to: "/settings" },
          { label: "AI assistants" },
        ]
      if (rest[0] === "developer")
        return [{ label: "Settings", to: "/settings" }, { label: "Developer" }]
      if (rest[0] === "name")
        return [{ label: "Settings", to: "/settings" }, { label: "Your name" }]
      return [{ label: "Settings" }]
    case "account":
      return [{ label: "Settings" }]
    case "agents":
      if (!rest.length) return [{ label: "Agents", stage: "beta" }]
      return [
        { label: "Agents", to: "/agents", stage: "beta" },
        technical
          ? { label: rest.join("/"), mono: true }
          : { label: agentName(rest.join("/")) },
      ]
    case "secrets":
      if (!rest.length) return [{ label: "Secrets" }]
      return [
        { label: "Secrets", to: "/secrets" },
        { label: "Secret", record: { kind: SECRET_KIND, id: rest[0] } },
      ]
    case "sandboxes": {
      const section = sandboxSections.find(
        (item) => item.to === "/sandboxes/" + rest[0]
      )
      if (!section) return [{ label: "Sandboxes", stage: "alpha" }]
      const crumbs: Crumb[] = [
        { label: "Sandboxes", to: "/sandboxes", stage: "alpha" },
      ]
      const action = rest.at(-1)
      const label =
        action === "new" && "create" in section
          ? section.create
          : action === "edit" && "edit" in section
            ? section.edit
            : action === "access"
              ? "Agent access"
              : rest[1]
                ? section.one
                : undefined
      if (label)
        crumbs.push(
          { label: section.label, to: section.to },
          label === section.one
            ? { label, record: { kind: section.kind, id: rest[1] } }
            : { label }
        )
      else crumbs.push({ label: section.label })
      return crumbs
    }
    case "tools": {
      if (!rest.length) return [{ label: "Tools" }]
      return [
        { label: "Tools", to: "/tools" },
        technical
          ? { label: rest.join("/"), mono: true }
          : { label: toolName(rest.join("/")) },
      ]
    }
    case "providers": {
      if (!rest.length) return [{ label: "Providers" }]
      if (rest[0] === "mcp") {
        if (rest[1] === "new") {
          return [
            { label: "Providers", to: "/providers" },
            { label: "New MCP server" },
          ]
        }
        const id = rest[1] ?? "MCP server"
        return [
          { label: "Providers", to: "/providers" },
          {
            label: technical ? id : "MCP server",
            ...(technical && { mono: true }),
          },
        ]
      }
      const [authority, pkg] = rest
      if (technical || !pkg) {
        return [
          { label: "Providers", to: "/providers" },
          { label: rest.join("/"), mono: true },
        ]
      }
      if (authority !== PROVIDERS_AUTHORITY) {
        return [
          { label: "Providers", to: "/providers" },
          { label: packageDisplayName(pkg) },
        ]
      }
      const provider = providerInfo(pkg)
      return [
        { label: "Providers", to: "/providers" },
        { label: provider.name, provider: provider.key },
      ]
    }
    case "merge-requests":
    case "change-requests": {
      // The queue is the kind's own collection, so the parent crumbs walk back
      // into the data tree.
      const name = head === "merge-requests" ? MR_NAME : CR_NAME
      const id = rest[0] ?? ""
      return [
        ...collectionCrumbs(
          CORE_AUTHORITY,
          CORE_PACKAGE_NAME,
          name,
          technical,
          true
        ),
        {
          label: technical
            ? id
            : untitled(joinKind(CORE_AUTHORITY, CORE_PACKAGE_NAME, name)),
          ...(technical && { mono: true }),
          record: {
            kind: joinKind(CORE_AUTHORITY, CORE_PACKAGE_NAME, name),
            id,
          },
        },
      ]
    }
    case "actors": {
      const actor = rest.join("/")
      return [
        { label: "History", to: "/history" },
        technical
          ? { label: actor, mono: true }
          : { label: actorIdentity(actor).name },
      ]
    }
    case "data": {
      const [authority, pkg, name, id, action] = rest
      if (!authority) return [{ label: "All data" }]
      if (!pkg) {
        return [
          { label: "All data", to: "/data" },
          technical
            ? { label: authority, mono: true }
            : { label: authorityTitle(authority) },
        ]
      }
      if (!name) {
        if (technical) {
          return [
            { label: "All data", to: "/data" },
            { label: authority, to: `/data/${authority}`, mono: true },
            { label: pkg, mono: true },
          ]
        }
        const provider =
          authority === PROVIDERS_AUTHORITY ? providerInfo(pkg).key : undefined
        return [
          { label: "All data", to: "/data" },
          { label: authorityTitle(authority), to: `/data/${authority}` },
          {
            label: packageTitle(authority, pkg),
            ...(provider && { provider }),
          },
        ]
      }
      const crumbs = collectionCrumbs(
        authority,
        pkg,
        name,
        technical,
        Boolean(id)
      )
      if (!id) return crumbs
      const kind = joinKind(authority, pkg, name)
      if (id === "new") {
        return [...crumbs, { label: `New ${lowerFirst(displayName(kind))}` }]
      }
      crumbs.push({
        label: technical ? id : untitled(kind),
        ...(technical && { mono: true }),
        record: { kind, id },
        ...(action && { to: `/data/${authority}/${pkg}/${name}/${id}` }),
      })
      if (action === "edit") crumbs.push({ label: "Edit" })
      return crumbs
    }
    default:
      return []
  }
}

/** The browser tab's words for a page: where the reader is, then what it
 * sits in ("Test the landing page · Tasks", "Google · Providers",
 * "Settings"). */
// eslint-disable-next-line react-refresh/only-export-components -- a pure reading of the crumbs, exported for its test
export function pageTitle(crumbs: Crumb[], recordTitle?: string): string {
  const labels = crumbs.map((c) => (c.record && recordTitle) || c.label)
  const last = labels.at(-1)
  const parent = labels.at(-2)
  if (!last) return "Substrate"
  return parent ? `${last} · ${parent}` : last
}

/** The page container's overflow class: `/agents` owns its own split-pane
 * scrolling, while every other route scrolls inside the shell container. */
// eslint-disable-next-line react-refresh/only-export-components -- a pure route reading, exported for its test
export function pageContainerOverflow(
  pathname: string
): "overflow-hidden" | "overflow-auto" {
  return pathname.replace(/\/+$/, "") === "/agents"
    ? "overflow-hidden"
    : "overflow-auto"
}

/** Names the page in the browser tab, always in everyday words since a tab
 * is read at a glance, and answers what to announce: the same words, once a
 * record's title has landed, and only after the reader has moved (the first
 * page is announced by the browser itself). */
function usePageTitle(pathname: string): string {
  const step = useRouterState({ select: (s) => s.location.search.step })
  const crumbs = useMemo(
    () => crumbsFor(pathname, false, step),
    [pathname, step]
  )
  const record = crumbs.find((c) => c.record)?.record
  const kinds = useQuery(kindsQueryOptions)
  const known = Boolean(record && kindByIdentity(kinds.data ?? [], record.kind))
  const title = useQuery({
    ...recordTitleQueryOptions(record?.kind ?? "", record?.id ?? ""),
    enabled: known,
  })
  const text = pageTitle(crumbs, title.data || undefined)
  const settled = !record || (!kinds.isPending && (!known || !title.isPending))
  useEffect(() => {
    if (!settled) return
    document.title = brandedTitle(text)
    // The site can land after the first page names the tab.
    return onSite(() => {
      document.title = brandedTitle(text)
    })
  }, [settled, text])
  const [start] = useState(pathname)
  const [moved, setMoved] = useState(false)
  if (!moved && pathname !== start) setMoved(true)
  return moved && settled ? text : ""
}

/** A record crumb reads as its title; technical mode keeps the id, which is
 * what the reader came to copy. Until the title lands the crumb holds its
 * place: "Untitled" names a record that has no title, not one still
 * loading. */
function RecordCrumbLabel({ crumb }: { crumb: Crumb }) {
  const [technical] = useTechnicalDetails()
  const kinds = useQuery(kindsQueryOptions)
  const record = crumb.record!
  const known = Boolean(kindByIdentity(kinds.data ?? [], record.kind))
  const title = useQuery({
    ...recordTitleQueryOptions(record.kind, record.id),
    enabled: known && !technical,
  })
  if (technical) return <>{crumb.label}</>
  if (title.data) return <>{title.data}</>
  if (kinds.isPending || (known && title.isPending))
    return (
      <span
        aria-hidden
        data-slot="crumb-pending"
        className="inline-block h-3 w-20 animate-pulse rounded bg-muted align-middle"
      />
    )
  return <>{crumb.label}</>
}

function CrumbBody({ crumb }: { crumb: Crumb }) {
  return (
    <>
      {crumb.kind && <KindGlyph kind={crumb.kind} size="xs" />}
      {crumb.provider && <ProviderBadge provider={crumb.provider} size="xs" />}
      <span
        className={cn(
          "min-w-0 truncate",
          crumb.mono && "font-mono text-[12px]"
        )}
      >
        {crumb.record ? <RecordCrumbLabel crumb={crumb} /> : crumb.label}
      </span>
      {crumb.stage && <StageTag stage={crumb.stage} />}
    </>
  )
}

function ShellBreadcrumb() {
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const [technical] = useTechnicalDetails()
  const step = useRouterState({ select: (s) => s.location.search.step })
  const crumbs = crumbsFor(pathname, technical, step)
  return (
    <nav aria-label="Breadcrumb" className="min-w-0 flex-1">
      <ol className="flex min-w-0 items-center gap-1 text-[13px] text-muted-foreground">
        {crumbs.map((crumb, i) => {
          const last = i === crumbs.length - 1
          // The page's own crumb gives way first: an ancestor keeps its label
          // up to a cap, and a phone shows only the parent and the page.
          const narrowHidden = i < crumbs.length - 2
          return (
            <Fragment key={`${crumb.label}-${i}`}>
              {i > 0 && (
                <li
                  aria-hidden
                  className={cn(
                    "shrink-0 text-faint-deco",
                    i <= crumbs.length - 2 && "max-sm:hidden"
                  )}
                >
                  /
                </li>
              )}
              <li
                className={cn(
                  "flex items-center",
                  last
                    ? "min-w-0 flex-1"
                    : "max-w-[10rem] shrink-0 sm:max-w-[14rem]",
                  narrowHidden && "max-sm:hidden"
                )}
              >
                {crumb.to && !last ? (
                  <Link
                    to={crumb.to}
                    className="inline-flex min-w-0 items-center gap-1.5 rounded-md px-1.5 py-0.5 whitespace-nowrap text-inherit no-underline hover:bg-hover hover:text-foreground"
                  >
                    <CrumbBody crumb={crumb} />
                  </Link>
                ) : (
                  <span
                    aria-current={last ? "page" : undefined}
                    className={cn(
                      "inline-flex min-w-0 items-center gap-1.5 px-1.5 py-0.5 whitespace-nowrap",
                      last && "text-foreground"
                    )}
                  >
                    <CrumbBody crumb={crumb} />
                  </span>
                )}
              </li>
            </Fragment>
          )
        })}
      </ol>
    </nav>
  )
}

/** How long the peeked sidebar waits after the pointer leaves, so a pointer
 * that overshoots its edge does not snap it shut. */
const PEEK_HIDE_MS = 300

/** The collapsed sidebar's peek: shown while the pointer is on the page's
 * left edge, the toggle or the sidebar itself, or while focus is inside it.
 * Only a collapsed desktop sidebar peeks; the phone has its own sheet. */
// eslint-disable-next-line react-refresh/only-export-components -- the shell's own hook, exported for its test
export function useSidebarPeek(): SidebarPeek & {
  collapsed: boolean
  reset: () => void
} {
  const { open, isMobile } = useSidebar()
  const collapsed = !open && !isMobile
  const [peek, setPeek] = useState(false)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  useEffect(() => () => clearTimeout(timer.current), [])
  const show = useCallback(() => {
    clearTimeout(timer.current)
    // Hovering the toggle of an OPEN sidebar must not arm a peek that the
    // click collapsing it would then show.
    if (collapsed) setPeek(true)
  }, [collapsed])
  const hide = useCallback(() => {
    clearTimeout(timer.current)
    timer.current = setTimeout(() => setPeek(false), PEEK_HIDE_MS)
  }, [])
  const reset = useCallback(() => {
    clearTimeout(timer.current)
    setPeek(false)
  }, [])
  return { open: peek && collapsed, collapsed, show, hide, reset }
}

export function AppShell() {
  return (
    <ConsolePreferencesProvider everyday>
      <UnitsProvider>
        <ShellBody />
      </UnitsProvider>
    </ConsolePreferencesProvider>
  )
}

/** Fills the actor directory every name for an actor is read from
 * (actor-directory.ts), and keeps it current with the one cached read. */
function useActorRecords() {
  const actors = useQuery(actorsQueryOptions)
  useEffect(() => {
    if (actors.data) setActorDirectory(actors.data)
  }, [actors.data])
}

function ShellBody() {
  useActorRecords()
  const [commandOpen, setCommandOpen] = useState(false)
  const { open: sidebarOpen, isMobile } = useSidebar()
  // The shell outlives every page, so a part of it that failed tries again
  // on the next address.
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const peek = useSidebarPeek()
  const announcement = usePageTitle(pathname)
  useVisualViewportHeight()
  const pageRef = useRef<HTMLDivElement>(null)
  usePageScroll(pageRef)

  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      // A surface that claims ⌘K for itself (the Markdown editor's record
      // picker) has already handled it.
      if (event.defaultPrevented) return
      if (event.key === "k" && (event.metaKey || event.ctrlKey)) {
        event.preventDefault()
        setCommandOpen((open) => !open)
      }
    }
    window.addEventListener("keydown", onKeyDown)
    return () => window.removeEventListener("keydown", onKeyDown)
  }, [])

  return (
    <TooltipProvider delay={250}>
      <div role="status" aria-live="polite" className="sr-only">
        {announcement}
      </div>
      {peek.collapsed && (
        <div
          aria-hidden
          data-slot="sidebar-peek-edge"
          className="fixed inset-y-0 left-0 z-20 w-3"
          onMouseEnter={peek.show}
          onMouseLeave={peek.hide}
        />
      )}
      <SectionBoundary name="The sidebar" resetKey={pathname}>
        <AppSidebar onSearch={() => setCommandOpen(true)} peek={peek} />
      </SectionBoundary>
      <SidebarInset className="flex h-(--visual-viewport-height,100svh) min-w-0 flex-col overflow-hidden">
        <header className="flex h-11 shrink-0 items-center gap-2 px-3 md:px-4">
          <SidebarTrigger
            className="-ml-1 text-muted-foreground"
            onMouseEnter={peek.show}
            onMouseLeave={peek.hide}
            onClick={peek.reset}
          />
          <SectionBoundary name="Where you are" resetKey={pathname}>
            <ShellBreadcrumb />
          </SectionBoundary>
          {(!sidebarOpen || isMobile) && (
            <>
              <Button
                variant="outline"
                size="sm"
                className="hidden h-7 w-48 shrink-0 justify-start gap-2 px-2 font-normal text-faint sm:inline-flex"
                onClick={() => setCommandOpen(true)}
              >
                <SearchIcon className="size-3.5" />
                <span>Search…</span>
                <Kbd className="ml-auto">⌘K</Kbd>
              </Button>
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label="Search"
                className="sm:hidden"
                onClick={() => setCommandOpen(true)}
              >
                <SearchIcon />
              </Button>
            </>
          )}
        </header>
        <div
          ref={pageRef}
          className={cn(
            "flex min-h-0 flex-1 flex-col",
            pageContainerOverflow(pathname)
          )}
        >
          <Outlet />
        </div>
      </SidebarInset>
      <ReleaseNotesDialog />
      <SectionBoundary name="Search" resetKey={pathname}>
        <CommandMenu open={commandOpen} onOpenChange={setCommandOpen} />
      </SectionBoundary>
    </TooltipProvider>
  )
}

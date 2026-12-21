/** The sidebar: the workspace menu at the top (appearance, sign out), global
 * search (⌘K), top-level places (Home, Agents, and Observations where
 * measured), favorites, Your data, Providers, and a single Manage footer. */

import { useMemo, useState, type ReactNode } from "react"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { Link, useParams, useRouterState } from "@tanstack/react-router"
import {
  ActivityIcon,
  ArrowDownIcon,
  ArrowUpIcon,
  BotIcon,
  BoxIcon,
  ChevronDownIcon,
  ChevronsUpDownIcon,
  DatabaseIcon,
  HistoryIcon,
  HomeIcon,
  LogOutIcon,
  MoonIcon,
  PlugIcon,
  SearchIcon,
  SlidersHorizontalIcon,
  StarIcon,
  SunIcon,
  SunMoonIcon,
  WrenchIcon,
  type LucideIcon,
} from "lucide-react"

import { ActorMark } from "@/components/identity/actor-ref"
import { IdentityHoverCard } from "@/components/identity/identity-hover-card"
import { KindGlyph } from "@/components/identity/kind-glyph"
import { KindCard } from "@/components/identity/kind-ref"
import { ProviderBadge } from "@/components/identity/provider-badge"
import { StageTag } from "@/components/nav/stage-tag"
import { SETTINGS_NAV_ITEMS } from "@/components/settings-page/settings-routes"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { SignOutDialog } from "@/components/ui/confirm-dialog"
import { Kbd } from "@/components/ui/kbd"
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  useSidebar,
} from "@/components/ui/sidebar"
import { Skeleton } from "@/components/ui/skeleton"
import {
  useConsolePreferences,
  useSidebarPreferences,
} from "@/hooks/use-console-preferences"
import { useListedGroups } from "@/hooks/use-listed-groups"
import { useProvidersInUse } from "@/hooks/use-model-keys"
import { sandboxSections } from "@/lib/sandbox-sections"
import {
  CHAT_AUTONOMY_REVISION,
  SANDBOX_CATALOG_REVISION,
} from "@/lib/api/agents"
import { discoveryQueryOptions, hasFeature } from "@/lib/api/discovery"
import { logout } from "@/lib/api/auth"
import { catalogQueryOptions } from "@/lib/api/catalog"
import { CORE_AUTHORITY, LOCAL_AUTHORITY, splitKind } from "@/lib/api/http"
import { kindsQueryOptions } from "@/lib/api/kinds"
import { formatCount, recordCountQueryOptions } from "@/lib/api/records"
import { getRepository } from "@/lib/api/session"
import type { KindInfo } from "@/lib/api/types"
import {
  collectionGroups,
  groupToggleKey,
  isGroupOpen,
  sidebarCollections,
  type SidebarSection,
} from "@/lib/collections"
import { kindByIdentity } from "@/lib/definition"
import { displayPlural } from "@/lib/kind-names"
import { OBSERVED_TRAIT } from "@/lib/core-kinds"
import { stageNote, type Stage } from "@/lib/stage"
import { kindHasTrait } from "@/lib/sync"
import { cn } from "@/lib/utils"

const ROW =
  "flex h-[30px] w-full min-w-0 items-center gap-2 rounded-md px-2 text-left text-[13.5px] whitespace-nowrap text-muted-foreground no-underline outline-none hover:bg-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50"
const ACTIVE = "bg-hover font-medium text-foreground"

/** Closes the phone sheet once a row is followed. */
function useCloseOnPhone(): () => void {
  const { isMobile, setOpenMobile } = useSidebar()
  return () => {
    if (isMobile) setOpenMobile(false)
  }
}

type Place =
  | "/"
  | "/data"
  | "/observations"
  | "/agents"
  | "/tools"
  | "/providers"
  | "/sandboxes"
  | "/history"
  | "/settings"

function NavRow({
  to,
  icon: Icon,
  label,
  stage,
  extra,
  onPrefetch,
}: {
  to: Place
  icon: LucideIcon
  label: string
  stage?: Stage
  extra?: ReactNode
  onPrefetch?: () => void
}) {
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const close = useCloseOnPhone()
  // All data is the index of /data; a collection under it lights its own row.
  const active =
    to === "/" || to === "/data"
      ? pathname === to
      : pathname === to || pathname.startsWith(`${to}/`)
  return (
    <Link
      to={to}
      onClick={close}
      onMouseEnter={onPrefetch}
      onFocus={onPrefetch}
      aria-current={active ? "page" : undefined}
      aria-description={stage && stageNote(stage)}
      className={cn(ROW, active && ACTIVE)}
    >
      <Icon className="size-4 shrink-0" strokeWidth={1.8} />
      <span className="min-w-0 truncate">{label}</span>
      {stage && <StageTag stage={stage} />}
      <span className="ml-auto flex shrink-0 items-center">{extra}</span>
    </Link>
  )
}

function SandboxesRow() {
  const discovery = useQuery(discoveryQueryOptions)
  if (!hasFeature(discovery.data, "agents", CHAT_AUTONOMY_REVISION)) return null
  if (!hasFeature(discovery.data, "agents", SANDBOX_CATALOG_REVISION))
    return (
      <NavRow to="/sandboxes" icon={BoxIcon} label="Sandboxes" stage="alpha" />
    )
  return <SandboxNav />
}

function SandboxNav() {
  const path = useRouterState({ select: (s) => s.location.pathname })
  const close = useCloseOnPhone()
  const inside = path === "/sandboxes" || path.startsWith("/sandboxes/")
  const active =
    sandboxSections.find((item) => path.startsWith(item.to + "/"))?.to ?? path
  const [expanded, setExpanded] = useState(inside)
  const [previous, setPrevious] = useState(inside)
  if (previous !== inside) {
    setPrevious(inside)
    if (inside) setExpanded(true)
  }
  return (
    <div className="flex flex-col">
      <button
        type="button"
        aria-expanded={expanded}
        className={cn(
          ROW,
          "w-full cursor-pointer",
          !expanded && inside && ACTIVE
        )}
        onClick={() => setExpanded((v) => !v)}
      >
        <BoxIcon className="size-4 shrink-0" strokeWidth={1.8} />
        <span className="min-w-0 truncate">Sandboxes</span>
        <StageTag stage="alpha" />
        <ChevronDownIcon
          className={cn(
            "ml-auto size-3.5 text-faint transition-transform",
            !expanded && "-rotate-90"
          )}
        />
      </button>
      {expanded && (
        <div role="group" aria-label="Sandboxes" className="flex flex-col">
          {[
            ...sandboxSections,
            { to: "/sandboxes", label: "Activity" } as const,
          ].map((item) => (
            <Link
              key={item.to}
              to={item.to}
              onClick={close}
              activeOptions={{ exact: item.to === "/sandboxes" }}
              className={cn(
                ROW,
                "h-[28px] pl-8 text-[13px]",
                active === item.to && ACTIVE
              )}
            >
              <span className="min-w-0 truncate">{item.label}</span>
            </Link>
          ))}
        </div>
      )}
    </div>
  )
}

/** Observations, a place only where something records measurements: a kind
 * binding core's `observed` trait. */
function ObservationsRow() {
  const registry = useQuery(kindsQueryOptions)
  const any = (registry.data ?? []).some((k) => kindHasTrait(k, OBSERVED_TRAIT))
  if (!any) return null
  return (
    <NavRow
      to="/observations"
      icon={ActivityIcon}
      label="Observations"
      stage="beta"
    />
  )
}

/** A kind's record count, only when a page already counted it: the sidebar
 * never starts a count walk of its own. */
function CachedCount({ kind }: { kind: KindInfo }) {
  const { authority, pkg, name } = splitKind(kind.identity)
  const count = useQuery({
    ...recordCountQueryOptions(authority, pkg, name),
    enabled: false,
  })
  if (!count.data?.value) return null
  return (
    <span className="ml-auto shrink-0 text-[11.5px] text-faint tabular-nums">
      {formatCount(count.data)}
    </span>
  )
}

function StarButton({ identity }: { identity: string }) {
  const { preferences, busy, change } = useSidebarPreferences()
  const starred = preferences.favorites.includes(identity)
  return (
    <button
      type="button"
      disabled={busy}
      aria-label={`${starred ? "Unstar" : "Star"} ${displayPlural(identity)}`}
      aria-pressed={starred}
      title={starred ? "Remove from favorites" : "Add to favorites"}
      className={cn(
        "hit-area absolute top-1/2 right-1 grid size-6 -translate-y-1/2 cursor-pointer place-items-center rounded bg-sidebar text-faint opacity-0 group-hover/kind:opacity-100 hover:text-foreground focus-visible:opacity-100 disabled:opacity-0 [@media(hover:none)]:opacity-100",
        starred && "text-primary"
      )}
      onClick={() =>
        change({ type: "favorite", key: identity, starred: !starred })
      }
    >
      <StarIcon className={cn("size-3.5", starred && "fill-current")} />
    </button>
  )
}

/** One collection in a group: glyph and display plural. Its hover card
 * says what the collection holds and where it comes from. */
function KindRow({ kind }: { kind: KindInfo }) {
  const params = useParams({ strict: false })
  const close = useCloseOnPhone()
  const { authority, pkg, name } = splitKind(kind.identity)
  const active =
    params.authority === authority && params.pkg === pkg && params.name === name
  return (
    <div className="group/kind relative">
      <IdentityHoverCard
        side="right"
        trigger={
          <Link
            to="/data/$authority/$pkg/$name"
            params={{ authority, pkg, name }}
            onClick={close}
            aria-current={active ? "page" : undefined}
          />
        }
        className={cn(
          ROW,
          "pr-2 pl-3.5 [@media(hover:none)]:pr-8",
          active && ACTIVE
        )}
        card={(open) => open && <KindCard kind={kind} />}
      >
        <KindGlyph kind={kind} size="xs" />
        <span className="min-w-0 truncate">{displayPlural(kind)}</span>
        <CachedCount kind={kind} />
      </IdentityHoverCard>
      <StarButton identity={kind.identity} />
    </div>
  )
}

function AuthorityMark({ authority }: { authority: string }) {
  if (authority === CORE_AUTHORITY)
    return <ActorMark identity={{ cls: "engine" }} size="xs" />
  return (
    <ActorMark
      identity={{ cls: authority === LOCAL_AUTHORITY ? "you" : "bundle" }}
      size="xs"
    />
  )
}

function CollectionSection({ section }: { section: SidebarSection }) {
  const { preferences, busy, change } = useSidebarPreferences()
  const key = groupToggleKey(section)
  const open = isGroupOpen(section, preferences.collapsed)
  const authority = section.type === "authority" ? section.authority : undefined
  const count =
    section.type === "authority" ? section.groups.length : section.kinds.length
  if (
    section.type === "package" &&
    section.kinds.length === 1 &&
    section.label === displayPlural(section.kinds[0])
  ) {
    return <KindRow kind={section.kinds[0]} />
  }
  return (
    <div
      data-slot="collection-group"
      data-group={section.id}
      data-authority={authority}
    >
      <button
        type="button"
        disabled={busy}
        aria-expanded={open}
        onClick={() =>
          change({
            type: "collapse",
            key,
            collapsed: !preferences.collapsed.includes(key),
          })
        }
        className="flex w-full cursor-pointer items-center gap-1.5 rounded-md px-2 pt-2 pb-1 text-left text-[11.5px] font-medium text-faint hover:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring/50 disabled:cursor-default"
      >
        <ChevronDownIcon
          aria-hidden
          className={cn(
            "size-3 shrink-0 transition-transform duration-150",
            !open && "-rotate-90"
          )}
        />
        {authority && <AuthorityMark authority={authority} />}
        {section.type === "provider" && section.provider && (
          <ProviderBadge provider={section.provider} size="xs" />
        )}
        <span className="truncate">{section.label}</span>
        {!open && (
          <span className="ml-auto font-normal tabular-nums">{count}</span>
        )}
      </button>
      {open &&
        (section.type === "authority" ? (
          <div className="ml-3">
            {section.groups.map((group) => (
              <CollectionSection key={group.id} section={group} />
            ))}
          </div>
        ) : (
          section.kinds.map((kind) => (
            <KindRow key={kind.identity} kind={kind} />
          ))
        ))}
    </div>
  )
}

function CollectionGroups() {
  const registry = useQuery(kindsQueryOptions)
  const groups = useMemo(
    () => collectionGroups(registry.data ?? []),
    [registry.data]
  )
  const { listed, providers: providerGroups } = useListedGroups(groups)
  const { preferences } = useSidebarPreferences()
  const { authorities, providers } = sidebarCollections(
    listed ?? [],
    providerGroups,
    preferences.showInternalKinds
  )

  return (
    <>
      <nav aria-label="Your data" className="flex flex-col">
        <h2 className="px-2 pt-4 pb-1 text-[11.5px] font-medium text-faint">
          Your data
        </h2>
        <NavRow to="/data" icon={DatabaseIcon} label="All data" />
        {registry.isPending && (
          <div className="flex flex-col gap-2 px-2 pt-3">
            {Array.from({ length: 4 }, (_, i) => (
              <Skeleton key={i} className="h-5 w-full" />
            ))}
          </div>
        )}
        {registry.isError && (
          <div className="flex flex-col items-start gap-1.5 px-2 pt-3 text-xs text-faint">
            <span>Your collections didn’t load.</span>
            <Button
              variant="outline"
              size="xs"
              onClick={() => void registry.refetch()}
            >
              Try again
            </Button>
          </div>
        )}
        {authorities.map((authority) => (
          <CollectionSection key={authority.id} section={authority} />
        ))}
      </nav>
      {providers.length > 0 && (
        <nav aria-label="Providers" className="flex flex-col">
          <h2 className="px-2 pt-4 pb-1 text-[11.5px] font-medium text-faint">
            Providers
          </h2>
          {providers.map((provider) => (
            <CollectionSection key={provider.id} section={provider} />
          ))}
        </nav>
      )}
    </>
  )
}

export function Favorites() {
  const { preferences, busy, change } = useSidebarPreferences()
  const registry = useQuery(kindsQueryOptions)
  const params = useParams({ strict: false })
  const close = useCloseOnPhone()
  if (preferences.favorites.length === 0) return null
  return (
    <div data-slot="favorites">
      <div className="px-2 pt-3.5 pb-1 text-[11.5px] font-medium text-faint">
        Favorites
      </div>
      {preferences.favorites.map((identity, index) => {
        const parts = splitKind(identity)
        const plural = displayPlural(identity)
        const declared = kindByIdentity(registry.data ?? [], identity)
        const active =
          params.authority === parts.authority &&
          params.pkg === parts.pkg &&
          params.name === parts.name
        return (
          <div key={identity} className="group/fav relative">
            <IdentityHoverCard
              side="right"
              trigger={
                <Link
                  to="/data/$authority/$pkg/$name"
                  params={parts}
                  onClick={close}
                  aria-current={active ? "page" : undefined}
                />
              }
              className={cn(
                ROW,
                "[@media(hover:none)]:pr-20",
                active && ACTIVE
              )}
              card={(open) => open && <KindCard kind={declared ?? identity} />}
            >
              <KindGlyph kind={identity} size="xs" />
              <span className="min-w-0 truncate">
                {declared ? displayPlural(declared) : plural}
              </span>
            </IdentityHoverCard>
            <div className="absolute top-1/2 right-1 flex -translate-y-1/2 rounded bg-sidebar opacity-0 group-hover/fav:opacity-100 focus-within:opacity-100 [@media(hover:none)]:opacity-100">
              <button
                type="button"
                className="hit-area grid size-6 cursor-pointer place-items-center rounded text-faint hover:text-foreground disabled:opacity-30"
                disabled={busy || index === 0}
                aria-label={`Move ${plural} up`}
                onClick={() =>
                  change({ type: "move", key: identity, direction: -1 })
                }
              >
                <ArrowUpIcon className="size-3.5" />
              </button>
              <button
                type="button"
                className="hit-area grid size-6 cursor-pointer place-items-center rounded text-faint hover:text-foreground disabled:opacity-30"
                disabled={busy || index === preferences.favorites.length - 1}
                aria-label={`Move ${plural} down`}
                onClick={() =>
                  change({ type: "move", key: identity, direction: 1 })
                }
              >
                <ArrowDownIcon className="size-3.5" />
              </button>
              <button
                type="button"
                className="hit-area grid size-6 cursor-pointer place-items-center rounded text-primary"
                disabled={busy}
                aria-label={`Unstar ${plural}`}
                onClick={() =>
                  change({ type: "favorite", key: identity, starred: false })
                }
              >
                <StarIcon className="size-3.5 fill-current" />
              </button>
            </div>
          </div>
        )
      })}
    </div>
  )
}

/** How many things Providers shows as set up, beside its row: the installed
 * provider packages and the AI models whose key resolves. */
export function ProviderCount() {
  const { count } = useProvidersInUse()
  if (!count) return null
  return (
    <span className="ml-auto text-[11.5px] text-faint tabular-nums">
      {count}
    </span>
  )
}

function RepositoryMark({ repository }: { repository: string }) {
  return (
    <span
      aria-hidden
      className="grid size-[22px] shrink-0 place-items-center rounded-md bg-foreground text-xs font-bold text-background"
    >
      {(repository[0] ?? "s").toUpperCase()}
    </span>
  )
}

/** The repository's name and the menu behind it. It is the only place the
 * sidebar names the repository. */
export function RepositoryMenu() {
  const { isMobile } = useSidebar()
  const { preferences, set } = useConsolePreferences()
  const repository = getRepository() ?? "substrate"

  const [confirming, setConfirming] = useState(false)
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          aria-label={`${repository}: account menu`}
          className="flex h-9 w-full min-w-0 cursor-pointer items-center gap-2 rounded-md px-1.5 text-left text-foreground outline-none hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring/50 aria-expanded:bg-hover"
        >
          <RepositoryMark repository={repository} />
          <span className="min-w-0 flex-1 truncate text-[13.5px] font-semibold">
            {repository}
          </span>
          <ChevronsUpDownIcon className="size-3.5 shrink-0 text-faint-deco" />
        </DropdownMenuTrigger>
        <DropdownMenuContent
          className="min-w-56"
          side="bottom"
          align={isMobile ? "center" : "start"}
          sideOffset={4}
        >
          <DropdownMenuGroup>
            <DropdownMenuLabel className="flex flex-col gap-0.5">
              <span className="text-[11.5px] font-normal text-faint">
                Signed in to
              </span>
              <span className="truncate text-foreground">{repository}</span>
            </DropdownMenuLabel>
          </DropdownMenuGroup>
          <DropdownMenuSeparator />
          <DropdownMenuRadioGroup
            value={preferences.theme}
            onValueChange={(value) =>
              set("theme", value as "light" | "dark" | "system")
            }
          >
            <DropdownMenuLabel className="text-[11.5px] font-normal text-faint">
              Appearance
            </DropdownMenuLabel>
            <DropdownMenuRadioItem value="system">
              <SunMoonIcon /> System
            </DropdownMenuRadioItem>
            <DropdownMenuRadioItem value="light">
              <SunIcon /> Light
            </DropdownMenuRadioItem>
            <DropdownMenuRadioItem value="dark">
              <MoonIcon /> Dark
            </DropdownMenuRadioItem>
          </DropdownMenuRadioGroup>
          <DropdownMenuSeparator />
          <DropdownMenuItem
            variant="destructive"
            onClick={() => setConfirming(true)}
          >
            <LogOutIcon /> Sign out…
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {confirming && (
        <SignOutDialog
          onConfirm={() => void logout()}
          onClose={() => setConfirming(false)}
        />
      )}
    </>
  )
}

/** A collapsed sidebar shown over the page while the pointer or the focus is
 * on it, without opening it for good. */
export interface SidebarPeek {
  open: boolean
  show: () => void
  hide: () => void
}

/** Expandable Settings item in the Manage footer: clicking Settings opens
 * General (`/settings`) and auto-expands the five Settings sub-pages; the
 * chevron folds or reveals them explicitly. */
function SettingsNav() {
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const close = useCloseOnPhone()
  const inSettings =
    pathname === "/settings" || pathname.startsWith("/settings/")
  const [trackedInSettings, setTrackedInSettings] = useState(inSettings)
  const [open, setOpen] = useState(inSettings)
  if (trackedInSettings !== inSettings) {
    setTrackedInSettings(inSettings)
    if (inSettings) setOpen(true)
  }
  const headerActive = pathname === "/settings" || (!open && inSettings)
  return (
    <div data-slot="settings-nav" className="flex flex-col">
      <div className="flex items-center gap-0.5">
        <Link
          to="/settings"
          onClick={close}
          aria-current={headerActive ? "page" : undefined}
          className={cn(ROW, "flex-1", headerActive && ACTIVE)}
        >
          <SlidersHorizontalIcon
            className="size-4 shrink-0"
            strokeWidth={1.8}
          />
          <span className="min-w-0 truncate">Settings</span>
        </Link>
        <button
          type="button"
          aria-expanded={open}
          aria-label="Toggle settings sections"
          title={open ? "Hide settings sections" : "Show settings sections"}
          onClick={() => setOpen((v) => !v)}
          className="grid size-[30px] shrink-0 cursor-pointer place-items-center rounded-md text-faint outline-none hover:bg-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50"
        >
          <ChevronDownIcon
            aria-hidden
            className={cn(
              "size-3.5 transition-transform duration-150",
              !open && "-rotate-90"
            )}
          />
        </button>
      </div>
      {open && (
        <div className="flex flex-col">
          {SETTINGS_NAV_ITEMS.map((item) => {
            const active = item.exact
              ? pathname === item.to
              : pathname === item.to || pathname.startsWith(`${item.to}/`)
            return (
              <Link
                key={item.to}
                to={item.to}
                onClick={close}
                aria-current={active ? "page" : undefined}
                className={cn(
                  ROW,
                  "h-[28px] pl-8 text-[13px]",
                  active && ACTIVE
                )}
              >
                <span className="min-w-0 truncate">{item.label}</span>
              </Link>
            )
          })}
        </div>
      )}
    </div>
  )
}

export function AppSidebar({
  onSearch,
  peek,
}: {
  onSearch: () => void
  peek?: SidebarPeek
}) {
  const queryClient = useQueryClient()
  const prefetchProviders = () => {
    void queryClient.prefetchQuery(catalogQueryOptions)
  }
  return (
    <Sidebar
      collapsible="offcanvas"
      data-peek={peek?.open || undefined}
      // The peek floats below the shell's header row: drawn over it, it would
      // cover the toggle that hovering had just peeked from, and the click
      // that keeps the sidebar open would never reach it.
      className={cn(
        peek?.open &&
          "top-11! bottom-2 left-2! z-30 h-auto! overflow-hidden rounded-lg border border-border-strong shadow-card"
      )}
      onMouseEnter={peek?.show}
      onMouseLeave={peek?.hide}
      onFocus={peek?.show}
      onBlur={(event) => {
        // A menu the sidebar opened is portaled out of it, so only focus that
        // lands on the page itself hides the peek.
        const next = event.relatedTarget
        if (!next || next.closest("[data-slot=sidebar-inset]")) peek?.hide()
      }}
    >
      <SidebarHeader className="gap-1 px-3 pt-3 pb-2">
        <RepositoryMenu />
        <button
          type="button"
          onClick={onSearch}
          className="mt-1 flex cursor-pointer items-center gap-2 rounded-md border border-border-strong bg-background px-2 py-1.5 text-left text-[13px] text-faint hover:text-muted-foreground"
        >
          <SearchIcon className="size-4 shrink-0" strokeWidth={1.8} />
          <span className="flex-1 truncate">Search or jump to…</span>
          <Kbd>⌘K</Kbd>
        </button>
      </SidebarHeader>
      <SidebarContent className="gap-0 px-2 pb-3">
        <nav aria-label="Places" className="flex flex-col">
          <NavRow to="/" icon={HomeIcon} label="Home" />
          <NavRow to="/agents" icon={BotIcon} label="Agents" stage="beta" />
          <ObservationsRow />
        </nav>
        <Favorites />
        <CollectionGroups />
      </SidebarContent>
      <SidebarFooter className="max-h-[50vh] gap-0 overflow-y-auto border-t border-sidebar-border p-2">
        <nav aria-label="Manage" className="flex flex-col">
          <div className="px-2 pt-0.5 pb-1 text-[11.5px] font-medium text-faint">
            Manage
          </div>
          <NavRow
            to="/providers"
            icon={PlugIcon}
            label="Providers"
            stage="beta"
            extra={<ProviderCount />}
            onPrefetch={prefetchProviders}
          />
          <SandboxesRow />
          <NavRow to="/tools" icon={WrenchIcon} label="Tools" />
          <NavRow to="/history" icon={HistoryIcon} label="History" />
          <SettingsNav />
        </nav>
      </SidebarFooter>
    </Sidebar>
  )
}

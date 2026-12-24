/** ⌘K lists the sidebar's collections and matches their names and references.
 * Searching internal records is a separate choice from listing their kinds. */

import { useEffect, useMemo, useState } from "react"
import { useQuery } from "@tanstack/react-query"
import { useNavigate } from "@tanstack/react-router"
import {
  ActivityIcon,
  BotIcon,
  CalendarClockIcon,
  ChartLineIcon,
  DatabaseIcon,
  HistoryIcon,
  HomeIcon,
  KeyRoundIcon,
  PlugIcon,
  SearchIcon,
  SlidersHorizontalIcon,
  WrenchIcon,
} from "lucide-react"

import { KindGlyph } from "@/components/identity/kind-glyph"
import { KindPath } from "@/components/identity/kind-ref"
import { ProviderBadge } from "@/components/identity/provider-badge"
import { RecordRef } from "@/components/identity/record-ref"
import { InternalKindsSwitch } from "@/components/nav/internal-kinds-switch"
import { ToggleSwitch } from "@/components/nav/toggle-switch"
import {
  Command,
  CommandDialog,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/ui/command"
import { useConsolePreferences } from "@/hooks/use-console-preferences"
import { splitKind } from "@/lib/api/http"
import { discoveryQueryOptions } from "@/lib/api/discovery"
import { kindsQueryOptions } from "@/lib/api/kinds"
import { searchQueryOptions } from "@/lib/api/records"
import type { KindInfo, SubstrateRecord } from "@/lib/api/types"
import {
  collectionGroups,
  filterCollections,
  type CollectionGroup,
} from "@/lib/collections"
import { matchesWordPrefixes, typeAheadQuery } from "@/lib/command-match"
import { kindByIdentity, kindPurpose } from "@/lib/definition"
import { recordTitle } from "@/lib/format"
import { displayName, displayPlural } from "@/lib/kind-names"
import { INCLUDE_SYSTEM_LABEL, searchPurposes } from "@/lib/search"
import { OBSERVED_TRAIT, SCHEDULED_ACTION_KIND } from "@/lib/core-kinds"
import { savesSecrets } from "@/lib/secrets"
import { kindHasTrait } from "@/lib/sync"

const pages = [
  { title: "Home", to: "/", icon: HomeIcon },
  { title: "All data", to: "/data", icon: DatabaseIcon },
  { title: "Agents", to: "/agents", icon: BotIcon },
  { title: "Tools", to: "/tools", icon: WrenchIcon },
  { title: "Providers", to: "/providers", icon: PlugIcon },
  { title: "History", to: "/history", icon: HistoryIcon },
  { title: "Settings", to: "/settings", icon: SlidersHorizontalIcon },
] as const

/** Offered only where the server lets agents schedule work, after Agents, as
 * the sidebar places it. */
const scheduledPages = [
  { title: "Scheduled", to: "/scheduled", icon: CalendarClockIcon },
] as const

/** Offered only where the server can save a secret. */
const secretPages = [
  { title: "Secrets", to: "/secrets", icon: KeyRoundIcon },
] as const

/** Offered only where a kind binds core's `observed` trait, after All data,
 * as the sidebar places them. */
const observationPages = [
  { title: "Observations", to: "/observations", icon: ActivityIcon },
  {
    title: "Observations timeline",
    to: "/observations/timeline",
    icon: ChartLineIcon,
  },
] as const

const EXACT_TABLE = 2

/** A kind's own name wins over a prefix or a package match. For example,
 * "book" opens Books even when Authors is in the Books package. */
function tableMatch(query: string, kind: KindInfo) {
  const { pkg, name } = splitKind(kind.identity)
  const names = [name, displayName(kind), displayPlural(kind)]
  const exact = [kind.identity, `${pkg}/${name}`, ...names].some(
    (value) => value.toLowerCase() === query.toLowerCase()
  )
  if (exact) return EXACT_TABLE
  return matchesWordPrefixes(query, names.join(" ")) ? 1 : 0
}

/** How long typing rests before the records are asked for. */
const DEBOUNCE_MS = 150
/** How many records the palette offers; the Search page has the rest. */
const HITS = 5

function useDebounced(value: string, ms: number): string {
  const [settled, setSettled] = useState(value)
  useEffect(() => {
    const timer = setTimeout(() => setSettled(value), ms)
    return () => clearTimeout(timer)
  }, [value, ms])
  return settled
}

export function CommandMenu({
  open,
  onOpenChange,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const navigate = useNavigate()
  const {
    preferences: { showInternalKinds },
  } = useConsolePreferences()
  const registry = useQuery(kindsQueryOptions)
  const groups = useMemo(
    () => collectionGroups(registry.data ?? []),
    [registry.data]
  )
  const [typed, setTyped] = useState("")
  const [includeSystem, setIncludeSystem] = useState(false)
  const query = typed.trim()
  const { results, hiddenMatches } = filterCollections(
    groups,
    query,
    showInternalKinds,
    Boolean(query)
  )
  const collections = query
    ? results
        .flatMap(({ group, visible }) =>
          visible.map((kind) => ({
            kind,
            group,
            match: tableMatch(query, kind),
          }))
        )
        .sort((a, b) => b.match - a.match)
    : []
  // Resolve exact destinations from the registry alone. The Search action
  // still lets the reader use the same words to search record contents.
  const recordQuery =
    registry.isPending || collections[0]?.match === EXACT_TABLE
      ? ""
      : typeAheadQuery(typed)
  const asked = useDebounced(recordQuery, DEBOUNCE_MS)
  const ready = !!asked && asked === recordQuery
  const records = useQuery({
    ...searchQueryOptions(asked, {
      mode: "lexical",
      purposes: searchPurposes({
        quick: true,
        showInternalKinds,
        includeSystem,
      }),
      first: HITS,
    }),
    enabled: open && ready,
  })

  function go(run: () => void) {
    onOpenChange(false)
    setTyped("")
    run()
  }

  function openCollection(k: KindInfo) {
    const { authority, pkg, name } = splitKind(k.identity)
    go(
      () =>
        void navigate({
          to: "/data/$authority/$pkg/$name",
          params: { authority, pkg, name },
        })
    )
  }

  function openRecord(r: SubstrateRecord) {
    const { authority, pkg, name } = splitKind(r.kind)
    go(
      () =>
        void navigate({
          to: "/data/$authority/$pkg/$name/$id",
          params: { authority, pkg, name, id: r.id },
        })
    )
  }

  const discovery = useQuery(discoveryQueryOptions)
  const declared = registry.data ?? []
  const observed = declared.some((k) => kindHasTrait(k, OBSERVED_TRAIT))
  const schedules = kindByIdentity(declared, SCHEDULED_ACTION_KIND)
  const places = [
    ...pages.slice(0, 2),
    ...(observed ? observationPages : []),
    ...pages.slice(2, 3),
    ...(schedules ? scheduledPages : []),
    ...pages.slice(3, 5),
    ...(savesSecrets(discovery.data) ? secretPages : []),
    ...pages.slice(5),
  ]
  const matchedPages = places.filter((p) => matchesWordPrefixes(query, p.title))
  const hits = ready ? (records.data?.records ?? []) : []
  const waiting = Boolean(recordQuery) && (!ready || records.isFetching)

  // Enter follows the visible order. A late record result must never take
  // the selection away from a locally matched table.
  const first = query
    ? collections[0]
      ? `collection:${collections[0].kind.identity}`
      : hits[0]
        ? `record:${hits[0].kind}/${hits[0].id}`
        : matchedPages[0]
          ? `page:${matchedPages[0].to}`
          : "search"
    : `page:${places[0].to}`
  const [selected, setSelected] = useState(first)
  const [shownFirst, setShownFirst] = useState(first)
  if (shownFirst !== first) {
    setShownFirst(first)
    setSelected(first)
  }

  const pagesGroup = matchedPages.length > 0 && (
    <CommandGroup heading="Pages">
      {matchedPages.map((p) => (
        <CommandItem
          key={p.to}
          value={`page:${p.to}`}
          onSelect={() => go(() => void navigate({ to: p.to }))}
        >
          <p.icon />
          {p.title}
        </CommandItem>
      ))}
    </CommandGroup>
  )

  return (
    <CommandDialog
      open={open}
      onOpenChange={(next) => {
        if (!next) setTyped("")
        onOpenChange(next)
      }}
      title="Search or jump to"
      description="Jump to a record, a collection or a page, or search your records"
    >
      <Command
        shouldFilter={false}
        value={selected}
        onValueChange={setSelected}
        // The dialog's own dismissal skips an Escape while it believes a
        // composition is open, a belief a dead key (the Greek tonos) can
        // leave behind, so a reader had to press Escape twice. The browser's
        // flag on the key itself is the one that knows, so the palette
        // decides and the dialog never sees the key.
        onKeyDown={(event) => {
          if (event.key !== "Escape") return
          event.stopPropagation()
          if (event.nativeEvent.isComposing) return
          event.preventDefault()
          setTyped("")
          onOpenChange(false)
        }}
      >
        <CommandInput
          placeholder="Search or jump to…"
          value={typed}
          onValueChange={setTyped}
        />
        {(hiddenMatches > 0 || showInternalKinds) && (
          <div className="flex flex-wrap items-center gap-x-4 border-b border-border px-3 py-1">
            <InternalKindsSwitch />
            {showInternalKinds && (
              <label className="inline-flex min-h-8 items-center gap-2 text-[13px] text-muted-foreground">
                <ToggleSwitch
                  checked={includeSystem}
                  onChange={setIncludeSystem}
                  label={INCLUDE_SYSTEM_LABEL}
                />
                {INCLUDE_SYSTEM_LABEL}
              </label>
            )}
          </div>
        )}
        <CommandList>
          {query ? (
            <>
              {collections.length > 0 && (
                <CommandGroup heading="Collections">
                  {collections.map(({ kind, group }) => (
                    <CollectionItem
                      key={kind.identity}
                      kind={kind}
                      source={group}
                      onSelect={() => openCollection(kind)}
                    />
                  ))}
                </CommandGroup>
              )}
              {(hits.length > 0 || waiting) && (
                <CommandGroup heading="Records" aria-busy={waiting}>
                  {hits.map((r) => (
                    <CommandItem
                      key={`${r.kind}/${r.id}`}
                      value={`record:${r.kind}/${r.id}`}
                      onSelect={() => openRecord(r)}
                    >
                      <span className="min-w-0 flex-1 truncate">
                        <RecordRef
                          kind={r.kind}
                          id={r.id}
                          title={recordTitle(r.properties ?? {}) || undefined}
                          link={false}
                        />
                      </span>
                      <span className="shrink-0 pl-3 text-[12px] text-faint">
                        {displayPlural(r.kind)}
                      </span>
                    </CommandItem>
                  ))}
                  {hits.length === 0 && (
                    <div className="px-2 py-1.5 text-[13px] text-faint">
                      Loading records…
                    </div>
                  )}
                </CommandGroup>
              )}
              {pagesGroup}
              <CommandGroup heading="Search">
                <CommandItem
                  value="search"
                  onSelect={() =>
                    go(
                      () =>
                        void navigate({
                          to: "/search",
                          search: {
                            q: query,
                            ...(showInternalKinds && includeSystem
                              ? { system: true }
                              : {}),
                          },
                        })
                    )
                  }
                >
                  <SearchIcon />
                  <span className="min-w-0 truncate">
                    Search your records for “{query}”
                  </span>
                </CommandItem>
              </CommandGroup>
            </>
          ) : (
            <>
              {pagesGroup}
              {results.map(({ group: g, visible: kinds }) => (
                <CommandGroup
                  key={g.id}
                  heading={
                    <span className="inline-flex items-center gap-1.5">
                      {g.provider && (
                        <ProviderBadge provider={g.provider} size="xs" />
                      )}
                      {g.label}
                    </span>
                  }
                >
                  {kinds.map((k) => (
                    <CollectionItem
                      key={k.identity}
                      kind={k}
                      onSelect={() => openCollection(k)}
                    />
                  ))}
                </CommandGroup>
              ))}
            </>
          )}
        </CommandList>
      </Command>
    </CommandDialog>
  )
}

/** The name a collection's group is found by and shown as when no heading
 * says it: the provider's ("Google") or the package's ("Training"). */
function sourceName(g: CollectionGroup): string {
  if (g.provider) return g.provider.name
  return g.type === "package" ? g.label : ""
}

/** One collection: its glyph and plural, the package or provider it comes
 * from when no group heading says so, its purpose when it is not a primary
 * collection, and the full reference for an internal kind. */
function CollectionItem({
  kind,
  source,
  onSelect,
}: {
  kind: KindInfo
  /** The group it sits in, where the list has no heading for it. */
  source?: CollectionGroup
  onSelect: () => void
}) {
  const purpose = kindPurpose(kind)
  const label = displayPlural(kind)
  const from = source && sourceName(source)
  const showReference = purpose === "internal" || from === label
  return (
    <CommandItem value={`collection:${kind.identity}`} onSelect={onSelect}>
      <KindGlyph kind={kind} size="xs" />
      <span className="min-w-0">
        <span className="block truncate">{label}</span>
        {showReference && (
          <KindPath reference={kind.identity} className="block text-[11.5px]" />
        )}
      </span>
      {from && from !== label && (
        <span className="inline-flex shrink-0 items-center gap-1 text-[12px] text-faint">
          {source.provider && (
            <ProviderBadge provider={source.provider} size="xs" />
          )}
          {from}
        </span>
      )}
      {purpose !== "primary" && (
        <span className="shrink-0 rounded-[3px] border border-border-strong px-1 text-[11.5px] leading-4 text-faint">
          {purpose}
        </span>
      )}
    </CommandItem>
  )
}

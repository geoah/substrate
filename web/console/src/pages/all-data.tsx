/** All data lists collections by package. Internal kinds follow the navigation
 * preference. Supporting kinds can be expanded or found by name. */

import { useMemo, useState } from "react"
import { useQuery } from "@tanstack/react-query"
import { Link, useNavigate } from "@tanstack/react-router"
import { PlusIcon } from "lucide-react"
import { parseAsStringLiteral, useQueryState } from "nuqs"

import {
  AddCollectionDialog,
  ADD_WAYS,
} from "@/components/all-data/add-collection-dialog"
import { KindGlyph } from "@/components/identity/kind-glyph"
import { KindPath } from "@/components/identity/kind-ref"
import { OriginMark } from "@/components/identity/origin-mark"
import { PackagePublishActions } from "@/components/packages/publish-package"
import { TablePage } from "@/components/identity/page-layout"
import { PageHeader } from "@/components/identity/page-header"
import { ProviderBadge } from "@/components/identity/provider-badge"
import { PurposeTag } from "@/components/identity/purpose-tag"
import { SectionHead } from "@/components/identity/section-head"
import { InternalKindsSwitch } from "@/components/nav/internal-kinds-switch"
import { SearchBox } from "@/components/search-box"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { TableFrame } from "@/components/ui/table"
import { useConsolePreferences } from "@/hooks/use-console-preferences"
import { CORE_AUTHORITY, splitKind } from "@/lib/api/http"
import { kindsQueryOptions } from "@/lib/api/kinds"
import { formatCount, recordCountQueryOptions } from "@/lib/api/records"
import type { KindInfo } from "@/lib/api/types"
import {
  collectionGroups,
  filterCollections,
  type CollectionGroup,
} from "@/lib/collections"
import { kindPurpose } from "@/lib/definition"
import { hiddenKindsNote } from "@/lib/grid-values"
import { displayPlural } from "@/lib/kind-names"
import { kindDescription } from "@/lib/kind-copy"
import type { Origin } from "@/lib/origin"
import { kindOrigin, packageAgent, packagesQueryOptions } from "@/lib/packages"
import { cn } from "@/lib/utils"

/** The one package a package group holds, for the actions on its head; a
 * group of a seeded kind of the owner's (Contacts) holds part of one. */
function soleOwnPackage(g: CollectionGroup) {
  if (g.type !== "package" || g.authorities.length !== 1) return undefined
  const [only] = g.authorities
  return only.packages.length === 1 ? only.packages[0] : undefined
}

const HINT: Record<CollectionGroup["type"], (g: CollectionGroup) => string> = {
  package: () => "yours to change",
  provider: (g) =>
    `copies kept up to date by ${g.provider?.name ?? "a provider"}`,
  system: () => "the substrate’s own machinery",
}

function RecordCount({ kind }: { kind: KindInfo }) {
  const { authority, pkg, name } = splitKind(kind.identity)
  const count = useQuery(recordCountQueryOptions(authority, pkg, name))
  if (count.data) return <>{formatCount(count.data)}</>
  if (count.isError) return <span className="text-faint">—</span>
  return <Skeleton className="ml-auto h-3.5 w-8" />
}

function CollectionRow({
  kind,
  showReferences,
  compact,
  origin,
}: {
  kind: KindInfo
  showReferences: boolean
  compact: boolean
  /** Where it comes from, in a group some of whose collections an agent
   * made; absent where every row comes from the same place. */
  origin?: Origin
}) {
  const navigate = useNavigate()
  const { authority, pkg, name } = splitKind(kind.identity)
  const purpose = kindPurpose(kind)
  const cell = cn(
    "border-b border-border px-2.5 align-middle",
    compact ? "h-[30px]" : "h-[38px]"
  )
  return (
    <tr
      className="cursor-pointer hover:bg-hover max-sm:grid max-sm:grid-cols-[minmax(0,1fr)_auto] max-sm:items-baseline max-sm:gap-x-3 max-sm:gap-y-1 max-sm:px-3.5 max-sm:py-3"
      onClick={() =>
        void navigate({
          to: "/data/$authority/$pkg/$name",
          params: { authority, pkg, name },
        })
      }
    >
      <td
        className={cn(
          cell,
          "max-sm:col-start-1 max-sm:row-start-1 max-sm:h-auto max-sm:border-0 max-sm:p-0"
        )}
      >
        <Link
          to="/data/$authority/$pkg/$name"
          params={{ authority, pkg, name }}
          onClick={(e) => e.stopPropagation()}
          className="flex min-w-0 items-center gap-2 font-medium text-foreground no-underline hover:underline"
        >
          <KindGlyph kind={kind} size="sm" />
          <span
            className={
              showReferences ? "py-1 [overflow-wrap:anywhere]" : "truncate"
            }
          >
            {displayPlural(kind)}
          </span>
          {showReferences && <PurposeTag purpose={purpose} />}
        </Link>
      </td>
      {showReferences && (
        <td
          className={cn(
            cell,
            "border-l max-sm:col-span-2 max-sm:h-auto max-sm:border-0 max-sm:p-0"
          )}
        >
          <KindPath reference={kind.identity} className="text-[12px]" />
        </td>
      )}
      <td
        className={cn(
          cell,
          "border-l text-muted-foreground max-sm:col-span-2 max-sm:h-auto max-sm:border-0 max-sm:p-0 max-sm:text-[13px]"
        )}
      >
        <span className="line-clamp-2 sm:line-clamp-1">
          {kindDescription(kind, purpose === "internal") || "—"}
        </span>
      </td>
      {origin && (
        <td
          className={cn(
            cell,
            "border-l text-muted-foreground max-sm:col-span-2 max-sm:h-auto max-sm:border-0 max-sm:p-0"
          )}
        >
          <OriginMark origin={origin} className="max-w-full" />
        </td>
      )}
      <td
        className={cn(
          cell,
          "border-l text-right tabular-nums max-sm:col-start-2 max-sm:row-start-1 max-sm:h-auto max-sm:border-0 max-sm:p-0 max-sm:text-xs max-sm:text-faint"
        )}
      >
        <RecordCount kind={kind} />
      </td>
    </tr>
  )
}

function GroupTable({
  group,
  visible,
  supporting,
  compact,
}: {
  group: CollectionGroup
  visible: KindInfo[]
  supporting: KindInfo[]
  compact: boolean
}) {
  const [showSupporting, setShowSupporting] = useState(false)
  const packages = useQuery(packagesQueryOptions)
  const shown = showSupporting ? [...visible, ...supporting] : visible
  const showReferences = shown.some((kind) => kindPurpose(kind) === "internal")
  // The column earns its place only where an agent made something here.
  const madeBy = shown.some((k) =>
    packageAgent(packages.data, `${k.authority}/${k.package}`)
  )
  const own = soleOwnPackage(group)
  return (
    <section>
      <SectionHead
        title={
          <>
            {group.provider && (
              <ProviderBadge provider={group.provider} size="sm" />
            )}
            {group.label}
          </>
        }
        hint={HINT[group.type](group)}
        actions={
          own && (
            <PackagePublishActions
              authority={own.authority}
              pkg={own.package}
            />
          )
        }
      />
      <TableFrame>
        <table className="w-full border-separate border-spacing-0 text-sm max-sm:block sm:min-w-[640px] sm:table-fixed">
          <colgroup className="max-sm:hidden">
            <col className="w-[210px]" />
            {showReferences && <col className="w-[34%]" />}
            <col />
            {madeBy && <col className="w-[160px]" />}
            <col className="w-[90px]" />
          </colgroup>
          <thead className="max-sm:sr-only">
            <tr className="text-left text-[12.5px] text-faint">
              <th className="h-[34px] border-b border-border px-2.5 font-medium">
                Collection
              </th>
              {showReferences && (
                <th className="border-b border-l border-border px-2.5 font-medium">
                  Reference
                </th>
              )}
              <th className="border-b border-l border-border px-2.5 font-medium">
                What it holds
              </th>
              {madeBy && (
                <th className="border-b border-l border-border px-2.5 font-medium">
                  Made by
                </th>
              )}
              <th className="border-b border-l border-border px-2.5 text-right font-medium">
                Records
              </th>
            </tr>
          </thead>
          <tbody className="max-sm:block max-sm:divide-y max-sm:divide-border [&>tr:last-child>td]:border-b-0">
            {shown.map((k) => (
              <CollectionRow
                key={k.identity}
                kind={k}
                showReferences={showReferences}
                compact={compact}
                origin={
                  madeBy ? kindOrigin(k.identity, packages.data) : undefined
                }
              />
            ))}
          </tbody>
        </table>
      </TableFrame>
      {supporting.length > 0 && (
        <div className="mx-0.5 mt-2 flex flex-wrap items-center gap-x-2 gap-y-1 text-[12.5px] text-faint">
          <span>{hiddenKindsNote(supporting)}</span>
          <button
            type="button"
            onClick={() => setShowSupporting((v) => !v)}
            className="cursor-pointer font-medium text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
          >
            {showSupporting
              ? "Hide supporting"
              : `Show ${supporting.length} supporting`}
          </button>
        </div>
      )}
    </section>
  )
}

export function AllDataPage() {
  const { preferences } = useConsolePreferences()
  const [filter, setFilter] = useState("")
  const query = filter.trim()
  const { density, showInternalKinds } = preferences
  // In the URL, so "Add a collection" is a link another page can hand over.
  const [adding, setAdding] = useQueryState(
    "add",
    parseAsStringLiteral(ADD_WAYS)
  )
  const registry = useQuery(kindsQueryOptions)
  const groups = useMemo(
    () => collectionGroups(registry.data ?? []),
    [registry.data]
  )
  const { results, hiddenMatches } = filterCollections(
    groups,
    query,
    showInternalKinds,
    !!query
  )

  return (
    <TablePage className="pb-16">
      <PageHeader
        title="All data"
        description="Browse your collections and the copies your providers keep up to date."
        actions={
          <Button onClick={() => void setAdding("agent")}>
            <PlusIcon />
            Add a collection
          </Button>
        }
      >
        <div className="mt-5 flex flex-wrap items-center gap-x-4 gap-y-2">
          <SearchBox
            className="w-full max-w-sm"
            label="Filter collections"
            placeholder="Filter by name or kind reference…"
            value={filter}
            onChange={setFilter}
          />
          <InternalKindsSwitch />
          {hiddenMatches > 0 && (
            <span role="status" className="text-[12.5px] text-faint">
              {hiddenMatches === 1
                ? "1 matching internal kind is hidden."
                : `${hiddenMatches} matching internal kinds are hidden.`}
            </span>
          )}
        </div>
      </PageHeader>
      {registry.isPending ? (
        <div className="mt-8 flex flex-col gap-2">
          {Array.from({ length: 6 }, (_, i) => (
            <Skeleton key={i} className="h-9 w-full" />
          ))}
        </div>
      ) : registry.isError ? (
        <div className="mt-8 flex flex-col items-start gap-2 text-muted-foreground">
          <p>Your collections didn’t load: {registry.error.message}</p>
          <Button
            variant="outline"
            size="sm"
            onClick={() => void registry.refetch()}
          >
            Try again
          </Button>
        </div>
      ) : results.length === 0 && !hiddenMatches ? (
        <p className="mt-8 text-muted-foreground">
          {query
            ? "No collections match this filter."
            : "Nothing here yet. Add a collection to start keeping something."}
        </p>
      ) : (
        results.map(({ group, visible }) => (
          <GroupTable
            key={group.id}
            group={group}
            visible={visible}
            supporting={
              query
                ? []
                : group.hidden.filter((k) => kindPurpose(k) === "supporting")
            }
            compact={density === "compact"}
          />
        ))
      )}
      {!showInternalKinds && !query && results.length > 0 && (
        <p className="mt-8 text-[12.5px] text-faint">
          Looking for internal system data?{" "}
          <Link
            to="/data/$authority"
            params={{ authority: CORE_AUTHORITY }}
            className="text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
          >
            Browse system collections
          </Link>
        </p>
      )}
      <AddCollectionDialog
        way={adding}
        onWayChange={(way) => void setAdding(way)}
      />
    </TablePage>
  )
}

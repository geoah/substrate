/** A collection as a compact tile: its glyph, display plural, and record
 * count. The whole tile opens the collection. */

import { useQuery } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"

import { KindGlyph } from "@/components/identity/kind-glyph"
import { Skeleton } from "@/components/ui/skeleton"
import { splitKind } from "@/lib/api/http"
import { formatCount, glanceCountQueryOptions } from "@/lib/api/records"
import type { KindInfo } from "@/lib/api/types"
import { displayPlural } from "@/lib/kind-names"

export function CollectionCard({ kind }: { kind: KindInfo }) {
  const { authority, pkg, name } = splitKind(kind.identity)
  const count = useQuery(glanceCountQueryOptions(authority, pkg, name))
  return (
    <Link
      to="/data/$authority/$pkg/$name"
      params={{ authority, pkg, name }}
      className="flex h-11 min-w-0 items-center gap-2.5 rounded-surface border border-border bg-background px-3 text-foreground no-underline transition-colors hover:border-border-strong hover:bg-panel"
    >
      <KindGlyph kind={kind} size="sm" />
      <span className="min-w-0 flex-1 truncate text-[13.5px] font-medium">
        {displayPlural(kind)}
      </span>
      {count.data ? (
        <span className="shrink-0 text-[12.5px] text-faint tabular-nums">
          {formatCount(count.data)}
        </span>
      ) : count.isError ? (
        <span className="shrink-0 text-[12.5px] text-faint">—</span>
      ) : (
        <Skeleton className="h-3.5 w-7 shrink-0" />
      )}
    </Link>
  )
}

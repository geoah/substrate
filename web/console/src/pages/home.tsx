/** Home (`/`): a calm overview of what needs attention, your favorites and
 * collections, and recent agent chats, topped by a compact status strip. */

import { useMemo, useState, type ReactNode } from "react"
import { useQueries, useQuery } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"

import { CollectionCard } from "@/components/home/collection-card"
import { OverviewCards } from "@/components/home/overview-cards"
import { NeedsAttention } from "@/components/home/needs-attention"
import { RecentChats } from "@/components/home/recent-chats"
import { DocPage } from "@/components/identity/page-layout"
import { PageHeader } from "@/components/identity/page-header"
import { ProviderBadge } from "@/components/identity/provider-badge"
import { SectionHead } from "@/components/identity/section-head"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { useSidebarPreferences } from "@/hooks/use-console-preferences"
import { useListedGroups } from "@/hooks/use-listed-groups"
import { kindsQueryOptions } from "@/lib/api/kinds"
import { glanceCountQueryOptions } from "@/lib/api/records"
import type { KindInfo } from "@/lib/api/types"
import { collectionGroups } from "@/lib/collections"
import { kindByIdentity } from "@/lib/definition"
import { homeSections } from "@/lib/home-summary"

/** The collections Home shows before expanding in place or opening "All data":
 * yours first, then what providers bring in, each group under its own
 * heading; a provider's once it is set up or holds a record (`useListedGroups`). */
const SHOWN_COLLECTIONS = 12
const SHOWN_YOURS = 6

function Section({
  title,
  hint,
  action,
  children,
}: {
  title: string
  hint?: string
  action?: ReactNode
  children: ReactNode
}) {
  return (
    <section>
      <SectionHead title={title} hint={hint} actions={action} />
      {children}
    </section>
  )
}

export function HomePage() {
  const {
    preferences: { favorites },
  } = useSidebarPreferences()
  const [showAllCollections, setShowAllCollections] = useState(false)
  const registry = useQuery(kindsQueryOptions)
  const favoriteKinds = useMemo(
    () =>
      favorites
        .map((id) => kindByIdentity(registry.data ?? [], id))
        .filter((k): k is KindInfo => Boolean(k)),
    [favorites, registry.data]
  )
  const groups = useMemo(
    () => (registry.data ? collectionGroups(registry.data) : undefined),
    [registry.data]
  )
  const { listed } = useListedGroups(groups)
  const yourKinds = (groups ?? [])
    .filter((g) => g.type === "package")
    .flatMap((g) => g.primary)
  // The collections that hold something lead; the counts are the ones the
  // cards read, so this costs no extra request.
  const counts = useQueries({
    queries: yourKinds.map((k) =>
      glanceCountQueryOptions(k.authority, k.package, k.name)
    ),
  })
  const heldBy = new Map(
    yourKinds.map((k, i) => [k.identity, (counts[i]?.data?.value ?? 0) > 0])
  )
  const totalListed = (listed ?? []).reduce((n, g) => n + g.primary.length, 0)
  const sections = homeSections(
    listed ?? [],
    (k) => heldBy.get(k.identity) ?? false,
    showAllCollections ? Infinity : SHOWN_COLLECTIONS,
    showAllCollections ? Infinity : SHOWN_YOURS
  )
  const shownCount = sections.reduce((n, s) => n + s.kinds.length, 0)
  const collectionsHint =
    totalListed > shownCount
      ? `Showing ${shownCount} of ${totalListed}`
      : totalListed > 0
        ? String(totalListed)
        : undefined

  return (
    <DocPage className="pb-16">
      <PageHeader title="Home" />
      <div className="mt-4">
        <OverviewCards groups={groups} />
      </div>

      <NeedsAttention />

      {favoriteKinds.length > 0 && (
        <Section title="Favorites" hint={String(favoriteKinds.length)}>
          <div className="grid grid-cols-[repeat(auto-fill,minmax(180px,1fr))] gap-2">
            {favoriteKinds.map((k) => (
              <CollectionCard key={k.identity} kind={k} />
            ))}
          </div>
        </Section>
      )}

      <Section
        title="Collections"
        hint={collectionsHint}
        action={
          <Button
            variant="ghost"
            size="sm"
            render={<Link to="/data" />}
            nativeButton={false}
          >
            All data
          </Button>
        }
      >
        {registry.isPending ? (
          <div className="grid grid-cols-[repeat(auto-fill,minmax(180px,1fr))] gap-2">
            {Array.from({ length: 6 }, (_, i) => (
              <Skeleton key={i} className="h-11 rounded-surface" />
            ))}
          </div>
        ) : registry.isError ? (
          <p className="text-muted-foreground">
            Your collections didn’t load: {registry.error.message}{" "}
            <button
              type="button"
              className="cursor-pointer underline"
              onClick={() => void registry.refetch()}
            >
              Try again
            </button>
          </p>
        ) : sections.length === 0 ? (
          <p className="text-muted-foreground">
            Nothing here yet. Add a collection from{" "}
            <Link to="/data">All data</Link>, or a provider from{" "}
            <Link to="/providers">Providers</Link>.
          </p>
        ) : (
          <>
            <div className="flex flex-col gap-3.5">
              {sections.map((section) => (
                <section key={section.id} aria-label={section.label}>
                  {sections.length > 1 && (
                    <h3 className="mb-1.5 flex items-center gap-1.5 text-[12px] font-medium text-muted-foreground">
                      {section.provider && (
                        <ProviderBadge provider={section.provider} size="xs" />
                      )}
                      {section.label}
                    </h3>
                  )}
                  <div className="grid grid-cols-[repeat(auto-fill,minmax(180px,1fr))] gap-2">
                    {section.kinds.map((k) => (
                      <CollectionCard key={k.identity} kind={k} />
                    ))}
                  </div>
                </section>
              ))}
            </div>
            {totalListed > SHOWN_COLLECTIONS && (
              <div className="mt-3">
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="-ml-2 text-muted-foreground hover:text-foreground"
                  onClick={() => setShowAllCollections((v) => !v)}
                >
                  {showAllCollections
                    ? "Show fewer"
                    : `Show all ${totalListed} collections`}
                </Button>
              </div>
            )}
          </>
        )}
      </Section>

      <Section
        title="Recent chats"
        action={
          <Button
            variant="ghost"
            size="sm"
            render={<Link to="/agents" />}
            nativeButton={false}
          >
            Open Agents
          </Button>
        }
      >
        <RecentChats />
      </Section>
    </DocPage>
  )
}

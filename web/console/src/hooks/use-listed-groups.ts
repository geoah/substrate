/** The collection groups the sidebar and Home list: every group but a
 * provider's whose set-up was started and left (`collectionsListed`), its
 * steps read the way the Providers pages read them. All data, the command
 * menu and the provider's own page list its collections either way, so they
 * stay reachable while they are not listed here. */

import { useMemo } from "react"
import { useQueries, useQuery } from "@tanstack/react-query"

import { providerSteps } from "@/components/providers/use-providers"
import { useUnits } from "@/hooks/use-units"
import {
  ACCOUNT_CONFIG_TRAIT,
  bundleStatusesQueryOptions,
  traitRecordsQueryOptions,
} from "@/lib/api/bundles"
import { kindsQueryOptions } from "@/lib/api/kinds"
import { glanceCountQueryOptions } from "@/lib/api/records"
import type { CollectionGroup } from "@/lib/collections"
import { kindPackage } from "@/lib/definition"
import { collectionsListed, currentStep, type SetupStep } from "@/lib/providers"
import { accountViewsOf, providerViews } from "@/lib/sync"
import { kindHasTrait } from "@/lib/traits"

/** A provider group holds one package's kinds: the bundle's id. */
function bundleOf(g: CollectionGroup): string {
  return g.kinds[0] ? kindPackage(g.kinds[0]) : ""
}

/** The listing and the provider classification used to filter it. The
 * listing is undefined while `groups` is. A provider's group waits for its reads
 * rather than flashing in and out; where a read failed it is listed, since
 * hiding data on a failed read is worse than an empty entry. */
export function useListedGroups(groups: CollectionGroup[] | undefined) {
  const units = useUnits()
  const registry = useQuery(kindsQueryOptions)
  const statuses = useQuery(bundleStatusesQueryOptions)

  // A package published outside the providers authority is a provider when
  // its status says its declarations bring an account (decision record 0238),
  // so it is held to the same rule; until the statuses answer it is listed.
  const providers = useMemo(
    () =>
      (groups ?? []).filter(
        (g) =>
          g.type === "provider" ||
          (g.type === "package" &&
            Boolean(statuses.data?.find((b) => b.id === bundleOf(g))?.provider))
      ),
    [groups, statuses.data]
  )
  // The server refuses a trait read no kind implements, so a repository with
  // no account kind reads no accounts: it has none.
  const accountKinds = useMemo(
    () => registry.data?.some((k) => kindHasTrait(k, "accountconfig")) ?? false,
    [registry.data]
  )
  const accountsRead = useQuery({
    ...traitRecordsQueryOptions(ACCOUNT_CONFIG_TRAIT),
    enabled: accountKinds && providers.length > 0,
  })
  const steps = useMemo(() => {
    if (!registry.data || !statuses.data) return undefined
    if (accountKinds && !accountsRead.data) return undefined
    const kinds = registry.data
    const ids = new Set(providers.map(bundleOf))
    const accounts = accountViewsOf(accountsRead.data?.records ?? [], kinds)
    const views = providerViews(statuses.data, ids, kinds, accounts)
    const out = new Map<string, SetupStep[]>()
    for (const id of ids) {
      const installed = Boolean(
        statuses.data.find((b) => b.id === id)?.installed
      )
      const view = views.find((v) => v.id === id)
      out.set(id, providerSteps(units, id, installed, view, kinds).steps)
    }
    return out
  }, [
    units,
    registry.data,
    statuses.data,
    accountKinds,
    accountsRead.data,
    providers,
  ])

  const liveRecords = (g: CollectionGroup) =>
    statuses.data?.find((b) => b.id === bundleOf(g))?.liveRecords
  // Only a provider that is not set up is counted, and not where its package
  // holds no live row at all: then none of its collections holds one.
  const counted = providers
    .filter((g) => {
      const s = steps?.get(bundleOf(g))
      const live = liveRecords(g)
      return s && currentStep(s) && (live === undefined || live > 0)
    })
    .flatMap((g) => g.primary)
  const counts = useQueries({
    queries: counted.map((k) =>
      glanceCountQueryOptions(k.authority, k.package, k.name)
    ),
  })

  // A capped read may have left out the account that connects a provider.
  if (statuses.isError || accountsRead.isError || accountsRead.data?.capped)
    return { listed: groups, providers }
  const countOf = new Map(counted.map((k, i) => [k.identity, counts[i]]))
  const held = (g: CollectionGroup): boolean | undefined => {
    if (liveRecords(g) === 0) return false
    const answers = g.primary.map((k) => countOf.get(k.identity))
    if (answers.some((a) => a?.isError || (a?.data?.value ?? 0) > 0))
      return true
    return answers.every((a) => a?.data) ? false : undefined
  }
  const listed = groups?.filter(
    (g) =>
      !providers.includes(g) ||
      (collectionsListed(steps?.get(bundleOf(g)), held(g)) ?? false)
  )
  return { listed, providers }
}

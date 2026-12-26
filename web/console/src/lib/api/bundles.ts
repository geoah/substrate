/** Bundle lifecycle reads and writes. Everything rides the host's computed
 * status endpoints and the lifecycle transitions — the bundle ROWS themselves
 * are ordinary `substrate.reamde.dev/core/bundle` records the generic browse
 * already renders. Account configs are a TRAIT query (kinds implementing
 * `accountconfig`), and the OAuth connect button hits `oauth/start` for one
 * account record. */

import { queryOptions, type QueryClient } from "@tanstack/react-query"

import { catalogQueryOptions, heldCopyOf, type CatalogItem } from "./catalog"
import { CORE_PACKAGE, corePath, request, rootPath, seg } from "./http"
import { kindsQueryOptions } from "./kinds"
import { oauthStart } from "./oauth"
import { listPath } from "./records"
import type {
  BundlePurged,
  BundleStatus,
  BundleUninstalled,
  OAuthStarted,
  OperationalList,
  SubstrateRecord,
  Page,
} from "./types"
import { kindHasTrait } from "@/lib/traits"

/** Re-exported so the pages keep their `@/lib/api/bundles` import for the
 * computed status shape (the wire types live in types.ts). */
export type { BundleStatus, InputStatus, SetupItem } from "./types"

/** The account-config trait, host-recognized, by its full identity, so a
 * package-local look-alike can never answer for it (api/bundles.go note). It
 * is a kind reference like any other: the core package, then the trait's own
 * name. */
export const ACCOUNT_CONFIG_TRAIT = `${CORE_PACKAGE}/accountconfig`

const BUNDLES = corePath("bundle")

/** Every installed bundle's computed status. Its `accounts` and
 * `liveRecords` say whether there are any and not how many: each kind is
 * counted no further than one record, because the sidebar reads this on every
 * page. A place that shows the number reads the one bundle's status. */
export async function fetchBundleStatuses(
  signal?: AbortSignal
): Promise<BundleStatus[]> {
  const res = await request<OperationalList<BundleStatus>>(
    "GET",
    `${BUNDLES}/status?countTo=1`,
    undefined,
    { signal }
  )
  return res.items ?? []
}

export const bundleStatusesQueryOptions = queryOptions({
  queryKey: ["bundles", "status"],
  queryFn: ({ signal }) => fetchBundleStatuses(signal),
  staleTime: 30_000,
})

export function bundleStatusQueryOptions(id: string) {
  return queryOptions({
    queryKey: ["bundle", "status", id],
    queryFn: ({ signal }) =>
      request<BundleStatus>("GET", `${BUNDLES}/${seg(id)}/status`, undefined, {
        signal,
      }),
    staleTime: 30_000,
  })
}

// The lifecycle transitions. A bundle's runtime lifecycle IS record state the
// substrate owns (decision 0033), so each is a PATCH of the bundle record's
// `disabled`/`uninstalled`/`purging` state, not a verb. disable/enable answer
// with the fresh status; uninstall tears the bundle row down, so there is no
// status to answer and the server acks instead; purge answers with the
// tombstoned-row count.

/** PATCH one bundle-state property. */
function patchBundleState<T>(
  id: string,
  prop: string,
  value: unknown
): Promise<T> {
  return request<T>("PATCH", `${BUNDLES}/${seg(id)}`, {
    properties: { [prop]: value },
  })
}

export function runBundleVerb(
  id: string,
  verb: "disable" | "enable"
): Promise<BundleStatus> {
  return patchBundleState<BundleStatus>(id, "disabled", verb === "disable")
}

export function uninstallBundle(id: string): Promise<BundleUninstalled> {
  return patchBundleState<BundleUninstalled>(id, "uninstalled", true)
}

export function purgeBundle(id: string): Promise<BundlePurged> {
  return patchBundleState<BundlePurged>(id, "purging", true)
}

/** Bind one input to a record (a reference on the bundle's record row, named
 * for the input); an empty record unbinds. Answers with the refreshed
 * status. */
export function bindBundleInput(
  id: string,
  input: string,
  record: string
): Promise<BundleStatus> {
  return request<BundleStatus>("POST", `${BUNDLES}/${seg(id)}/bind`, {
    input,
    record,
  })
}

/** Fold one fresh BundleStatus — the answer a lifecycle verb or a catalog
 * install returns — into every cache that renders bundle state: the detail
 * status, the statuses list, and the installed flag of the catalog entry it
 * is a copy of. An imported sample's id is not its entry's, so the entry is
 * found by the copy's origin stamp, or by the id it lands at (heldCopyOf).
 * Importing one publisher's sample over another's of the same word replaces
 * the copy at that id, so the entry the old copy was taken from is not
 * installed any more, and its preview is of a copy that is gone. */
export function seedBundleStatus(
  queryClient: QueryClient,
  status: BundleStatus
): void {
  const before =
    queryClient
      .getQueryData<BundleStatus[]>(bundleStatusesQueryOptions.queryKey)
      ?.find((b) => b.id === status.id) ??
    queryClient.getQueryData<BundleStatus>(
      bundleStatusQueryOptions(status.id).queryKey
    )
  queryClient.setQueryData(bundleStatusQueryOptions(status.id).queryKey, status)
  queryClient.setQueryData<BundleStatus[]>(
    bundleStatusesQueryOptions.queryKey,
    (prev) => {
      if (!prev) return prev
      return prev.some((b) => b.id === status.id)
        ? prev.map((b) => (b.id === status.id ? status : b))
        : [...prev, status]
    }
  )
  queryClient.setQueryData<CatalogItem[]>(
    catalogQueryOptions.queryKey,
    (prev) =>
      prev?.map((item) => {
        if (heldCopyOf(item, [status]))
          return { ...item, installed: status.installed }
        if (before && heldCopyOf(item, [before]))
          return { ...item, installed: false, upgrade: undefined }
        return item
      })
  )
}

/** Re-read the bundle-state surfaces shortly after a lifecycle verb lands. */
export function refetchBundleStateSoon(queryClient: QueryClient): void {
  for (const delay of [1_500, 5_000]) {
    setTimeout(() => {
      void queryClient.invalidateQueries({ queryKey: ["bundle"] })
      void queryClient.invalidateQueries({
        queryKey: bundleStatusesQueryOptions.queryKey,
      })
      void queryClient.invalidateQueries({
        queryKey: catalogQueryOptions.queryKey,
      })
      void queryClient.invalidateQueries({ queryKey: ["connections"] })
    }, delay)
  }
}

/** The bounded cap for the embedded account list. The wire has no server-side
 * authority filter, so the console reads ONE bounded page of accountconfig
 * records across all bundles and filters to this bundle client-side. */
export const TRAIT_ACCOUNTS_CAP = 200

/** One bounded read of a trait's records, with whether the wire held more. */
export interface TraitRecords {
  records: SubstrateRecord[]
  /** More rows exist beyond the bounded read — the embedded list cannot be
   * trusted complete and the surface should say so. */
  capped: boolean
}

/** The account-config records: a bounded page of live records of every kind
 * implementing the `accountconfig` trait (`filter.implements`, no kind named),
 * across all bundles — the page scopes to one bundle by the record's
 * authority. The server refuses the read where no kind implements the trait,
 * so then there are none and it is not asked. */
export function traitRecordsQueryOptions(trait: string) {
  return queryOptions({
    queryKey: ["trait", "records", trait],
    queryFn: async ({ client, signal }): Promise<TraitRecords> => {
      const kinds = await client.fetchQuery(kindsQueryOptions)
      if (!kinds.some((kind) => kindHasTrait(kind, trait)))
        return { records: [], capped: false }
      const page = await request<Page>(
        "GET",
        listPath({
          kinds: [],
          first: TRAIT_ACCOUNTS_CAP,
          filter: { implements: trait },
        }),
        undefined,
        { signal }
      )
      const records = page.records ?? []
      return {
        records,
        capped: Boolean(page.cursor && records.length >= TRAIT_ACCOUNTS_CAP),
      }
    },
    staleTime: 30_000,
  })
}

/** Begin the host connect flow for one account record, named by its record
 * path `<authority>/<package>/<kind>/<id>` (a bare id is refused, decision
 * record 0102). A browser gets a provider URL. A native app gets a link
 * to pair the system browser first. */
export function startOAuth(record: string): Promise<OAuthStarted> {
  return oauthStart<OAuthStarted>(
    rootPath("oauth", "start"),
    { record },
    (result) => result.url
  )
}

// ── OAuth return-to-origin (postMessage from the consent tab) ─────────

/** The confirmation page and the callback failure page share this source. */
export const SUBSTRATE_OAUTH_SOURCE = "substrate-oauth"

/** The parsed OAuth-return message: a success names the connected account by
 * its record path (so the right row invalidates), a failure names a
 * correlation id for the owner to quote when the host logs the reason. */
export type SubstrateOAuthMessage =
  { ok: true; record: string } | { ok: false; correlation: string }

/** Validate an untrusted `MessageEvent.data` as one of our OAuth-return
 * messages, returning null for anything that is not ours. */
export function parseSubstrateOAuthMessage(
  data: unknown
): SubstrateOAuthMessage | null {
  if (typeof data !== "object" || data === null) return null
  const msg = data as Record<string, unknown>
  if (msg.source !== SUBSTRATE_OAUTH_SOURCE) return null
  if (msg.ok === true) {
    return typeof msg.record === "string" && msg.record
      ? { ok: true, record: msg.record }
      : null
  }
  if (msg.ok === false) {
    return {
      ok: false,
      correlation: typeof msg.correlation === "string" ? msg.correlation : "",
    }
  }
  return null
}

/** A bundle's lifecycle stance, for a status chip. LIFECYCLE ONLY: setup is a
 * separate signal (the setup list on the status), never folded in here.
 * Quarantined comes first: the only installed:false statuses the server
 * emits are quarantined ones (uninstall stops listing the bundle at all),
 * and the fix is a re-install, not an install. */
export type BundleState = "quarantined" | "uninstalled" | "disabled" | "enabled"

export function bundleState(b: BundleStatus): BundleState {
  if (b.quarantined) return "quarantined"
  if (!b.installed) return "uninstalled"
  if (!b.enabled) return "disabled"
  return "enabled"
}

/** How many setup steps stand between the bundle and readiness. Zero means
 * ready, and every surface showing the count shows nothing at zero. */
export function setupCount(b: Pick<BundleStatus, "setup">): number {
  return b.setup?.length ?? 0
}

/** Every record mapping this repository declares, one bounded page: what a
 * provider page reads to say which of the reader's kinds a provider kind
 * fills in (a mapping's `from` is the provider's kind, its `to` the
 * reader's). */
export const recordMappingsListQueryOptions = queryOptions({
  queryKey: ["records", [`${CORE_PACKAGE}/recordmapping`], "providers"],
  queryFn: async ({ signal }) => {
    const page = await request<Page>(
      "GET",
      listPath({ kinds: [`${CORE_PACKAGE}/recordmapping`], first: 200 }),
      undefined,
      { signal }
    )
    return page.records ?? []
  },
  staleTime: 60_000,
})

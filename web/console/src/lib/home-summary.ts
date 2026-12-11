/** The lines Home's overview cards read, from the reads the other pages
 * already make. Pure, so the words are checked without a page. */

import { type ProviderInfo } from "@/lib/actor-identity"
import { listedProvider } from "@/lib/bundles"
import type { BundleStatus, KindInfo } from "@/lib/api/types"
import type { CollectionGroup } from "@/lib/collections"

export interface CardSummary {
  big: string
  sub: string
}

function andList(names: string[]): string {
  if (names.length <= 1) return names[0] ?? ""
  return `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`
}

export function plural(n: number, one: string, many: string): string {
  return `${n.toLocaleString()} ${n === 1 ? one : many}`
}

/** Home's Providers card: what the Providers page shows as set up, counted
 * concisely by connection status and AI model count so many providers never
 * turn into a wall of text. */
export function providersSummary(
  statuses: BundleStatus[],
  models: string[] = []
): CardSummary {
  const providers = statuses.filter(listedProvider)
  const count = providers.length + models.length
  if (!count) {
    return {
      big: "None in use",
      sub: "Bring in your mail, calendar or contacts",
    }
  }
  const connected = providers.filter(
    (b) => b.enabled && (b.setup ?? []).length === 0 && b.accounts > 0
  ).length
  const attention = providers.length - connected
  const sub: string[] = []
  if (connected) sub.push(`${connected.toLocaleString()} connected`)
  if (attention) {
    sub.push(
      `${attention.toLocaleString()} ${attention === 1 ? "needs" : "need"} attention`
    )
  }
  if (models.length) sub.push(plural(models.length, "AI model", "AI models"))
  return { big: `${count.toLocaleString()} in use`, sub: sub.join(" · ") }
}

export function dataSummary(
  collections: number,
  providers: number
): CardSummary {
  return {
    big: plural(collections, "collection", "collections"),
    sub: providers
      ? `yours and from ${plural(providers, "provider", "providers")}`
      : "all yours",
  }
}

/** "substrate, notekeeper and 6 more". */
export function namesSummary(names: string[], shown = 2): string {
  if (names.length <= shown + 1) return andList(names)
  return `${names.slice(0, shown).join(", ")} and ${names.length - shown} more`
}

/** One heading of Home's collections: "Your data", the owner's packages
 * ranked together, or "From Google" with the provider it names. */
export interface HomeSection {
  id: string
  label: string
  provider?: ProviderInfo
  kinds: KindInfo[]
}

/** Home's collections. Up to `cap` cards: the owner's packages take at least
 * `yoursAtLeast` places, ranked together across packages with the ones that
 * hold something first (a heading per package would spend the cards on
 * headings), and the providers' kinds fill what is left in the sidebar's
 * order. `held` says whether a kind holds any records. */
export function homeSections(
  groups: readonly CollectionGroup[],
  held: (kind: KindInfo) => boolean,
  cap = 9,
  yoursAtLeast = 6
): HomeSection[] {
  const unlimited = !Number.isFinite(cap)
  const yours = groups
    .filter((g) => g.type === "package")
    .flatMap((g) => g.primary)
    .map((k, i) => ({ k, i, held: held(k) }))
    .sort((a, b) => Number(b.held) - Number(a.held) || a.i - b.i)
    .map(({ k }) => k)
  const providers = groups.filter((g) => g.type === "provider")
  const provided = providers.reduce((n, g) => n + g.primary.length, 0)
  const shownYours = unlimited
    ? yours
    : yours.slice(0, Math.min(cap, Math.max(yoursAtLeast, cap - provided)))
  const out: HomeSection[] = []
  if (shownYours.length) {
    out.push({ id: "group:yours", label: "Your data", kinds: shownYours })
  }
  let left = unlimited ? Infinity : cap - shownYours.length
  for (const g of providers) {
    if (!unlimited && left <= 0) break
    const kinds = unlimited ? g.primary : g.primary.slice(0, left)
    if (!unlimited) left -= kinds.length
    if (kinds.length) {
      out.push({ id: g.id, label: g.label, provider: g.provider, kinds })
    }
  }
  return out
}

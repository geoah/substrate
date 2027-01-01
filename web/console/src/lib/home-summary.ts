/** The lines Home's overview cards read, from the reads the other pages
 * already make. Pure, so the words are checked without a page. */

import { listedProvider } from "@/lib/bundles"
import type { BundleStatus } from "@/lib/api/types"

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
      sub: "Connect mail or a calendar",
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
  providers: number,
  builtIn: number
): CardSummary {
  return {
    big: plural(collections, "collection", "collections"),
    sub:
      [
        builtIn && `${builtIn} built in`,
        providers && plural(providers, "provider", "providers"),
      ]
        .filter(Boolean)
        .join(" · ") || "in your repository",
  }
}

/** "substrate, notekeeper and 6 more". */
export function namesSummary(names: string[], shown = 2): string {
  if (names.length <= shown + 1) return andList(names)
  return `${names.slice(0, shown).join(", ")} and ${names.length - shown} more`
}

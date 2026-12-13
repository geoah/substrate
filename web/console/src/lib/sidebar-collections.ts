import { PROVIDERS_AUTHORITY, type ProviderInfo } from "@/lib/actor-identity"
import { CORE_AUTHORITY, LOCAL_AUTHORITY } from "@/lib/api/http"
import type { KindInfo } from "@/lib/api/types"
import {
  authorityTitle,
  listedKinds,
  type CollectionGroup,
} from "@/lib/collections"
import { isSeededOwnerData } from "@/lib/core-kinds"
import { packageDisplayName } from "@/lib/kind-names"

interface SidebarPackageLink {
  authority: string
  package: string
  label: string
}

export type SidebarCollectionSection = {
  id: string
  label: string
  authority?: string
  provider?: ProviderInfo
  folded?: boolean
  links?: SidebarPackageLink[]
} & ({ kinds: KindInfo[] } | { children: SidebarCollectionSection[] })

const MNEME_AUTHORITY = "mneme.rxtx.dev"
const CAPTURE = `${MNEME_AUTHORITY}/capture`
const VOICE = "hu.tools/voice"
const REMOTE = `${CORE_AUTHORITY}/remote`
const PREP = ["~/prep", `${MNEME_AUTHORITY}/prep`, "mnemosyne.reamde.dev/prep"]

/** Shortcuts use package pages, leaving each collection under its own authority.
 * Build them from the same visible groups as the main sidebar. */
export function sidebarCollectionSections(
  groups: CollectionGroup[],
  showInternalKinds: boolean
): SidebarCollectionSection[] {
  const byAuthority = new Map<string, SidebarCollectionSection[]>()
  const visiblePackages = new Map<string, SidebarPackageLink>()
  for (const group of groups) {
    const kinds = listedKinds(
      group.kinds,
      group.type === "system" || showInternalKinds
    )
    const first = kinds[0]
    if (!first) continue

    const { authority, package: pkg } = first
    const ref = `${authority}/${pkg}`
    const label = ref === VOICE ? "Hubris Voice" : packageDisplayName(pkg)
    if (group.type !== "system") {
      visiblePackages.set(ref, { authority, package: pkg, label })
    }
    const section: SidebarCollectionSection =
      group.type === "system"
        ? {
            id: group.id,
            label: "Built-in kinds",
            folded: true,
            children: group.authorities
              .flatMap((entry) => entry.packages)
              .map((entry) => ({
                id: `group:builtin:${entry.identity}`,
                label: packageDisplayName(entry.package),
                kinds: kinds.filter((kind) => kind.package === entry.package),
              })),
          }
        : {
            id: group.id,
            label:
              group.provider?.name ??
              (isSeededOwnerData(first.identity) ? group.label : label),
            provider: group.provider,
            folded: group.type === "provider",
            kinds,
          }
    const siblings = byAuthority.get(authority) ?? []
    siblings.push(section)
    byAuthority.set(authority, siblings)
  }

  const linksFor = (packages: string[]) =>
    packages.flatMap((ref) => {
      const link = visiblePackages.get(ref)
      return link ? [link] : []
    })

  const capture = byAuthority
    .get(MNEME_AUTHORITY)
    ?.find((section) => section.id === `group:package:${CAPTURE}`)
  if (capture) capture.links = linksFor([REMOTE, VOICE])

  const core = byAuthority.get(CORE_AUTHORITY)
  if (core) {
    addTopic(core, "Health", [
      [`${CORE_AUTHORITY}/health`, "Tracking"],
      [`${CORE_AUTHORITY}/clinical`, "Medical Records"],
      [`${CORE_AUTHORITY}/labs`, "Lab Results"],
    ])
    addTopic(
      core,
      "Today",
      [
        [`${CORE_AUTHORITY}/today`, "Day Planning"],
        [`${CORE_AUTHORITY}/routines`, "Routines"],
      ],
      linksFor(PREP)
    )
  }

  return [...byAuthority.entries()]
    .sort(
      ([a], [b]) => authorityOrder(a) - authorityOrder(b) || a.localeCompare(b)
    )
    .map(([authority, children]) => ({
      id: `group:authority:${authority}`,
      label: authorityTitle(authority),
      authority,
      children: children.sort(
        (a, b) =>
          Number(a.id === "group:system") - Number(b.id === "group:system") ||
          a.label.localeCompare(b.label)
      ),
    }))
}

function addTopic(
  sections: SidebarCollectionSection[],
  label: string,
  packages: [ref: string, label: string][],
  links: SidebarPackageLink[] = []
) {
  const children = packages.flatMap(([ref, name]) => {
    const index = sections.findIndex(
      (section) => section.id === `group:package:${ref}`
    )
    if (index === -1) return []
    const [section] = sections.splice(index, 1)
    return [{ ...section, label: name }]
  })
  if (children.length || links.length) {
    sections.push({
      id: `group:topic:${CORE_AUTHORITY}/${label.toLowerCase()}`,
      label,
      links,
      children,
    })
  }
}

function authorityOrder(authority: string): number {
  if (authority === LOCAL_AUTHORITY) return 0
  if (authority === CORE_AUTHORITY) return 1
  return authority === PROVIDERS_AUTHORITY ? 3 : 2
}

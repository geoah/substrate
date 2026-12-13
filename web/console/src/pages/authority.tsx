/** Authority page (`/data/:authority`) and package page
 * (`/data/:authority/:package`): the collections one authority publishes,
 * grouped by package, or one package read as an app (its collections, its
 * tools, the agent that made it) — each collection a row with its glyph and
 * plural, what it holds and how many records it has. Internal kinds follow
 * the same preference as All data. */

import { OUTSIDE_CODE_WORDS } from "@/lib/app-setup"
import { useMemo, useState } from "react"
import { useQuery } from "@tanstack/react-query"
import { Link, useNavigate } from "@tanstack/react-router"
import { FileCode2Icon, MessageSquareIcon } from "lucide-react"

import { AgentCard } from "@/components/agent/agent-ref"
import { PackagePublishActions } from "@/components/packages/publish-package"
import { PublisherDetails } from "@/components/packages/publisher"
import { PublishedPackageSection } from "@/components/packages/published-package"
import { StandardPackageSection } from "@/components/packages/standard-package"
import { catalogQueryOptions } from "@/lib/api/catalog"

import { CopyButton } from "@/components/identity/copy-button"
import { IdText } from "@/components/identity/id-text"
import { KindGlyph } from "@/components/identity/kind-glyph"
import { KindPath } from "@/components/identity/kind-ref"
import { OriginMark } from "@/components/identity/origin-mark"
import { PageHeader } from "@/components/identity/page-header"
import { TablePage } from "@/components/identity/page-layout"
import { ProviderBadge } from "@/components/identity/provider-badge"
import { PurposeTag } from "@/components/identity/purpose-tag"
import { SectionHead } from "@/components/identity/section-head"
import { ToolTile } from "@/components/tools/tool-marks"
import { InternalKindsSwitch } from "@/components/nav/internal-kinds-switch"
import { Button } from "@/components/ui/button"
import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from "@/components/ui/empty"
import { Skeleton } from "@/components/ui/skeleton"
import { TableFrame } from "@/components/ui/table"
import {
  useConsolePreferences,
  useTechnicalDetails,
} from "@/hooks/use-console-preferences"
import { useHeldPackage } from "@/hooks/use-held-package"
import {
  PROVIDERS_AUTHORITY,
  actorIdentity,
  providerInfo,
} from "@/lib/actor-identity"
import { functionsQueryOptions } from "@/lib/api/functions"
import { LOCAL_AUTHORITY, splitKind } from "@/lib/api/http"
import { isStandard } from "@/lib/bundles"
import { authorityTitle, listedKinds, packageTitle } from "@/lib/collections"
import { formatCount, recordCountQueryOptions } from "@/lib/api/records"
import { kindsQueryOptions } from "@/lib/api/kinds"
import type { KindInfo } from "@/lib/api/types"
import { kindPurpose } from "@/lib/definition"
import { hiddenKindsNote } from "@/lib/grid-values"
import { displayPlural } from "@/lib/kind-names"
import { kindDescription } from "@/lib/kind-copy"
import {
  packageAgent,
  packageInterface,
  packageStability,
  packagesQueryOptions,
} from "@/lib/packages"
import { buildTools, toolDescription, toolName, type Tool } from "@/lib/tools"
import { authorityRoute, packageRoute } from "@/router"

function CountCell({ kind }: { kind: KindInfo }) {
  const count = useQuery(
    recordCountQueryOptions(kind.authority, kind.package, kind.name)
  )
  if (count.isPending) return <Skeleton className="ml-auto h-3.5 w-8" />
  if (count.isError) return <span className="text-faint">—</span>
  return <span className="tabular-nums">{formatCount(count.data)}</span>
}

function KindsList({ kinds }: { kinds: KindInfo[] }) {
  const { preferences } = useConsolePreferences()
  const [showSupporting, setShowSupporting] = useState(false)
  const navigate = useNavigate()
  const hidden = kinds.filter((k) => kindPurpose(k) === "supporting")
  const shown = listedKinds(
    kinds,
    preferences.showInternalKinds,
    showSupporting
  )
  const showReferences = shown.some((kind) => kindPurpose(kind) === "internal")
  return (
    <>
      {shown.length > 0 && (
        <TableFrame>
          <table className="w-full border-separate border-spacing-0 text-sm max-sm:block sm:min-w-[560px] sm:table-fixed">
            <colgroup className="max-sm:hidden">
              <col className="w-[210px]" />
              {showReferences && <col className="w-[34%]" />}
              <col />
              <col className="w-[90px]" />
            </colgroup>
            <thead className="max-sm:sr-only">
              <tr className="[&>th]:h-[34px] [&>th]:border-b [&>th]:border-border [&>th]:px-2.5 [&>th]:text-left [&>th]:text-[12.5px] [&>th]:font-medium [&>th]:text-faint [&>th+th]:border-l">
                <th scope="col">Collection</th>
                {showReferences && <th scope="col">Reference</th>}
                <th scope="col">What it holds</th>
                <th scope="col" className="text-right!">
                  Records
                </th>
              </tr>
            </thead>
            <tbody className="max-sm:block max-sm:divide-y max-sm:divide-border">
              {shown.map((k) => {
                const params = {
                  authority: k.authority,
                  pkg: k.package,
                  name: k.name,
                }
                const purpose = kindPurpose(k)
                return (
                  <tr
                    key={k.identity}
                    className="cursor-pointer max-sm:grid max-sm:grid-cols-[minmax(0,1fr)_auto] max-sm:items-baseline max-sm:gap-x-3 max-sm:gap-y-1 max-sm:px-3.5 max-sm:py-3 [&:hover>td]:bg-[color-mix(in_oklab,var(--background)_96%,var(--foreground))] sm:[&:last-child>td]:border-b-0 sm:[&>td]:h-[38px] sm:[&>td]:overflow-hidden sm:[&>td]:border-b sm:[&>td]:border-border sm:[&>td]:px-2.5 sm:[&>td]:whitespace-nowrap sm:[&>td+td]:border-l"
                    onClick={() =>
                      void navigate({
                        to: "/data/$authority/$pkg/$name",
                        params,
                      })
                    }
                  >
                    <td className="font-medium max-sm:col-start-1 max-sm:row-start-1">
                      <span className="flex min-w-0 items-center gap-2">
                        <KindGlyph kind={k} size="sm" />
                        <Link
                          to="/data/$authority/$pkg/$name"
                          params={params}
                          className="min-w-0 py-1 [overflow-wrap:anywhere] whitespace-normal underline-offset-[3px] hover:underline hover:decoration-border-strong"
                          onClick={(e) => e.stopPropagation()}
                        >
                          {displayPlural(k)}
                        </Link>
                        {showReferences && <PurposeTag purpose={purpose} />}
                      </span>
                    </td>
                    {showReferences && (
                      <td className="max-sm:col-span-2">
                        <span className="block whitespace-normal">
                          <KindPath reference={k.identity} />
                        </span>
                      </td>
                    )}
                    <td className="text-muted-foreground max-sm:col-span-2 max-sm:text-[13px]">
                      <span
                        className="line-clamp-2 sm:block sm:truncate"
                        title={k.description || undefined}
                      >
                        {kindDescription(k, purpose === "internal") || (
                          <span className="text-faint">—</span>
                        )}
                      </span>
                    </td>
                    <td className="text-right max-sm:col-start-2 max-sm:row-start-1 max-sm:text-xs max-sm:text-faint">
                      <CountCell kind={k} />
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </TableFrame>
      )}
      {hidden.length > 0 && (
        <div className="mx-0.5 mt-2 flex max-w-[80ch] flex-wrap items-center gap-x-2 gap-y-1 text-[12.5px] text-faint">
          <span>{hiddenKindsNote(hidden)}</span>
          <button
            type="button"
            onClick={() => setShowSupporting((v) => !v)}
            className="cursor-pointer font-medium text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
          >
            {showSupporting
              ? "Hide supporting"
              : `Show ${hidden.length} supporting`}
          </button>
        </div>
      )}
    </>
  )
}

function PageState({
  pending,
  error,
  empty,
}: {
  pending: boolean
  error?: Error | null
  empty: boolean
}) {
  if (pending) {
    return (
      <div className="mt-6 flex flex-col gap-2">
        {Array.from({ length: 5 }, (_, i) => (
          <Skeleton key={i} className="h-9 w-full" />
        ))}
      </div>
    )
  }
  if (!error && !empty) return null
  return (
    <Empty className="mt-6">
      <EmptyHeader>
        <EmptyMedia variant="icon">
          <FileCode2Icon />
        </EmptyMedia>
        <EmptyTitle>
          {error ? "These collections didn't load" : "Nothing here"}
        </EmptyTitle>
        <EmptyDescription>
          {error
            ? `${error.message}. Reload the page to try again.`
            : "Nothing in your substrate is published here."}
        </EmptyDescription>
      </EmptyHeader>
    </Empty>
  )
}

function countWord(n: number): string {
  return `${n} ${n === 1 ? "collection" : "collections"}`
}

/** A package section's quiet line: the agent that made it, and in technical
 * mode its id. */
function PackageHint({
  id,
  agent,
  technical,
}: {
  id: string
  agent?: string
  technical: boolean
}) {
  if (!agent && !technical) return null
  return (
    <span className="inline-flex flex-wrap items-center gap-x-3">
      {agent && (
        <OriginMark
          origin={{ kind: "actor", identity: actorIdentity(agent) }}
        />
      )}
      {technical && <span className="font-mono text-[12px]">{id}</span>}
    </span>
  )
}

/** Every collection one authority publishes, a section per package. */
export function AuthorityPage() {
  const { authority } = authorityRoute.useParams()
  const [technical] = useTechnicalDetails()
  const registry = useQuery(kindsQueryOptions)
  const kinds = useMemo(
    () =>
      (registry.data ?? [])
        .filter((k) => k.authority === authority)
        .sort(
          (a, b) =>
            a.package.localeCompare(b.package) ||
            displayPlural(a).localeCompare(displayPlural(b))
        ),
    [registry.data, authority]
  )
  const { preferences } = useConsolePreferences()
  const packages = useMemo(() => {
    const out = new Map<string, KindInfo[]>()
    for (const k of kinds) {
      if (!preferences.showInternalKinds && kindPurpose(k) === "internal")
        continue
      out.set(k.package, [...(out.get(k.package) ?? []), k])
    }
    return [...out.entries()]
  }, [kinds, preferences.showInternalKinds])
  const declared = useQuery(packagesQueryOptions)
  const visible = listedKinds(kinds, preferences.showInternalKinds)
  const providers = authority === PROVIDERS_AUTHORITY
  return (
    <TablePage>
      <PageHeader
        title={
          technical ? (
            <span className="font-mono">{authority}</span>
          ) : (
            authorityTitle(authority)
          )
        }
        meta={
          <>
            <span>
              {countWord(visible.length)}
              {packages.length > 1 && ` in ${packages.length} packages`}
            </span>
            {kinds.some((k) => kindPurpose(k) === "internal") && (
              <InternalKindsSwitch />
            )}
            {technical && (
              <CopyButton value={authority} label="Copy the authority" />
            )}
          </>
        }
        description={
          providers
            ? "Collections providers publish. Their records are copies, kept up to date by each provider."
            : authority === LOCAL_AUTHORITY
              ? "Your own collections: the ones you made and the samples you added. They are yours to change."
              : "The collections published under this name."
        }
      />
      <PageState
        pending={registry.isPending}
        error={registry.isError ? registry.error : null}
        empty={!registry.isPending && !kinds.length}
      />
      {packages.map(([pkg, list]) => (
        <section key={pkg}>
          <SectionHead
            title={
              <>
                {providers && <ProviderBadge provider={pkg} size="sm" />}
                <Link
                  to="/data/$authority/$pkg"
                  params={{ authority, pkg }}
                  className="underline-offset-[3px] hover:underline"
                >
                  {technical && !providers ? pkg : packageTitle(authority, pkg)}
                </Link>
              </>
            }
            hint={
              <PackageHint
                id={`${authority}/${pkg}`}
                agent={packageAgent(declared.data, `${authority}/${pkg}`)}
                technical={technical}
              />
            }
          />
          <KindsList kinds={list} />
        </section>
      ))}
    </TablePage>
  )
}

/** One package, read as the app it is: its collections, the tools it ships
 * and, where an agent declared it (decision 0109), the agent that made it. A
 * package is the group a declaration is versioned and quarantined in
 * (decision 0047); an agent's package is what a person asked it to build. */
export function PackagePage() {
  const { authority, pkg } = packageRoute.useParams()
  const navigate = useNavigate()
  const [technical] = useTechnicalDetails()
  const registry = useQuery(kindsQueryOptions)
  const packages = useQuery(packagesQueryOptions)
  const catalog = useQuery(catalogQueryOptions)
  const publisher = catalog.data?.find(
    (item) => item.id === `${authority}/${pkg}`
  )?.publisher
  const held = useHeldPackage(`${authority}/${pkg}`)
  // From an authority document: the package row says so, and so does the
  // catalog entry's publisher, which arrives with the held row, so the
  // section never flips once the package rows load.
  const published = Boolean(
    packages.data?.get(`${authority}/${pkg}`)?.publishedFrom ?? publisher
  )
  const functions = useQuery(functionsQueryOptions)
  const kinds = useMemo(
    () =>
      (registry.data ?? [])
        .filter((k) => k.authority === authority && k.package === pkg)
        .sort((a, b) => displayPlural(a).localeCompare(displayPlural(b))),
    [registry.data, authority, pkg]
  )
  const tools = useMemo(
    () =>
      buildTools(
        (functions.data ?? []).filter((f) => {
          const ref = splitKind(f.id)
          return ref.authority === authority && ref.pkg === pkg
        }),
        [],
        []
      ),
    [functions.data, authority, pkg]
  )
  const { preferences } = useConsolePreferences()
  const visible = listedKinds(kinds, preferences.showInternalKinds)
  const provider = authority === PROVIDERS_AUTHORITY ? providerInfo(pkg) : null
  const agent = packageAgent(packages.data, `${authority}/${pkg}`)
  // Read off the package's own row once it is here: a label guessed before
  // the rows load would call a stable package experimental.
  const row = packages.data?.get(`${authority}/${pkg}`)
  const agentId = agent ? actorIdentity(agent).record?.id : undefined
  return (
    <TablePage>
      <PageHeader
        title={
          <span className="flex items-center gap-2.5">
            {provider && <ProviderBadge provider={provider} size="md" />}
            {technical && !provider ? (
              <span className="font-mono">{pkg}</span>
            ) : (
              packageTitle(authority, pkg)
            )}
          </span>
        }
        actions={
          <PackagePublishActions
            authority={authority}
            pkg={pkg}
            onPublished={(published) => {
              // The package left `~`: its page is under the new name now.
              const [to, name] = published.split("/")
              void navigate({
                to: "/data/$authority/$pkg",
                params: { authority: to, pkg: name },
                replace: true,
              })
            }}
          />
        }
        meta={
          <>
            {technical && (
              <span className="inline-flex items-center gap-1">
                <span className="font-mono text-[12.5px]">
                  <span className="text-faint">{authority}/</span>
                  <span className="text-foreground">{pkg}</span>
                </span>
                <CopyButton
                  value={`${authority}/${pkg}`}
                  label="Copy the package"
                />
              </span>
            )}
            {technical && row && (
              <span>
                Stability{" "}
                <span className="text-muted-foreground">
                  {packageStability(row)}
                </span>
              </span>
            )}
            {published && tools.length > 0 && (
              <span title={OUTSIDE_CODE_WORDS}>
                Code <span className="text-muted-foreground">experimental</span>
              </span>
            )}
            {technical && row && tools.length > 0 && (
              <span>
                Function interface{" "}
                <span className="text-muted-foreground">
                  {packageInterface(row)}
                </span>
              </span>
            )}
            <span>{countWord(visible.length)}</span>
            {tools.length > 0 && (
              <span>
                {tools.length} {tools.length === 1 ? "tool" : "tools"}
              </span>
            )}
            {agent && (
              <OriginMark
                origin={{ kind: "actor", identity: actorIdentity(agent) }}
              />
            )}
          </>
        }
        description={
          provider
            ? `Read-only copies, kept up to date by ${provider.name}.`
            : agent
              ? `What ${actorIdentity(agent).name} set up for you: the collections it keeps and the tools it works with.`
              : held?.catalog?.description
        }
      />
      <PageState
        pending={registry.isPending}
        error={registry.isError ? registry.error : null}
        empty={!registry.isPending && !kinds.length && !tools.length && !held}
      />
      {kinds.length > 0 && (
        <section>
          <SectionHead
            title="Collections"
            actions={
              kinds.some((k) => kindPurpose(k) === "internal") && (
                <InternalKindsSwitch />
              )
            }
          />
          <KindsList kinds={kinds} />
        </section>
      )}
      {tools.length > 0 && (
        <section>
          <SectionHead
            title="Tools"
            hint="what this package can do to your data"
          />
          <ul className="flex flex-col overflow-hidden rounded-surface border border-border">
            {tools.map((t) => (
              <PackageTool key={t.ref} tool={t} technical={technical} />
            ))}
          </ul>
        </section>
      )}
      {held && !published && isStandard(held) && (
        <StandardPackageSection
          row={held}
          name={packageTitle(authority, pkg)}
        />
      )}
      {published && (
        <section className="space-y-4">
          {publisher && <PublisherDetails publisher={publisher} />}
          <PublishedPackageSection
            publisher={authority}
            packageId={`${authority}/${pkg}`}
            name={packageTitle(authority, pkg)}
            row={held}
          />
        </section>
      )}
      {agentId && (
        <section>
          <SectionHead title="Made by" />
          <div className="flex max-w-md flex-col overflow-hidden rounded-surface border border-border">
            <AgentCard id={agentId} />
            <div className="border-t border-border px-3 py-2">
              <Button
                variant="outline"
                size="sm"
                render={<Link to="/agents" search={{ agent: agentId }} />}
              >
                <MessageSquareIcon />
                Ask {actorIdentity(agent!).name}
              </Button>
            </div>
          </div>
        </section>
      )}
    </TablePage>
  )
}

/** One tool a package ships: its tile and name (the link to its page), what
 * it does, and in technical mode its reference. */
function PackageTool({ tool, technical }: { tool: Tool; technical: boolean }) {
  return (
    <li className="flex min-w-0 items-start gap-2.5 border-b border-border px-3 py-2.5 last:border-b-0">
      <ToolTile tool={tool.ref} />
      <div className="flex min-w-0 flex-col gap-0.5">
        <Link
          to="/tools/$authority/$pkg/$name"
          params={{ authority: tool.authority, pkg: tool.pkg, name: tool.name }}
          className="font-medium text-foreground underline-offset-[3px] hover:underline"
        >
          {toolName(tool)}
        </Link>
        {toolDescription(tool) && (
          <span className="text-[13px] text-muted-foreground">
            {toolDescription(tool)}
          </span>
        )}
        {technical && <IdText value={tool.ref} />}
      </div>
    </li>
  )
}

/** One provider (`/providers/$authority/$pkg`; a provider is a bundle, and
 * a bundle's id is its package). The page a person finishes setting a
 * provider up on and comes back to: its state, the four set-up steps with
 * the current one's action, its accounts with their sync health, what it
 * brings in, its tools, what it recently changed, and its own settings. Pause and Remove sit in the
 * header, each confirmed in plain words. Technical mode adds the bundle id
 * and version, which record each declared need uses, and the connection
 * details (triggers, runs, parked deliveries).
 *
 * A provider's add-ons (decision record 0238) are listed here, each opening
 * its own page at the same kind of address.
 *
 * The same address serves any other package this repository holds (a
 * standard collection, an imported sample, the seeded llm package): the
 * Providers list links its Other packages here, so a package's settings,
 * update and removal have a home. Such a page has no set-up steps and no
 * accounts. */

import { useCallback, useEffect, useMemo, useState } from "react"
import { useQuery } from "@tanstack/react-query"
import { Link, useNavigate } from "@tanstack/react-router"
import {
  CheckIcon,
  PackageIcon,
  SearchXIcon,
  TriangleAlertIcon,
} from "lucide-react"

import { IdText } from "@/components/identity/id-text"
import { PageHeader } from "@/components/identity/page-header"
import { DocPage } from "@/components/identity/page-layout"
import { OAuthHosts } from "@/components/packages/outside-code"
import { AccountsSection } from "@/components/providers/accounts-section"
import { AgentAccessSection } from "@/components/providers/agent-access-section"
import { AddonsSection } from "@/components/providers/addons-section"
import {
  ImportAgainNote,
  LossyUpgradeDialog,
  PauseBundleButton,
  RemoveBundleButton,
  TakeButton,
  UpgradeBlockedNote,
  UpgradeButton,
} from "@/components/providers/bundle-actions"
import { ConnectionDetails } from "@/components/providers/connection-details"
import { OAuthReturnNote } from "@/components/providers/oauth-return-note"
import { RecentActivity } from "@/components/providers/provider-activity"
import { ProviderProblems } from "@/components/providers/provider-problems"
import {
  BringsIn,
  ProviderTools,
} from "@/components/providers/provider-contents"
import { Pill } from "@/components/identity/pill"
import { SectionHead } from "@/components/identity/section-head"
import { AlertsPanel } from "@/components/alerts/alerts-panel"
import { FailingBadge } from "@/components/alerts/failing-badge"
import {
  ProviderLogo,
  StandingPill,
} from "@/components/providers/provider-marks"
import {
  InputCard,
  SettingsForm,
  SetupItemRow,
} from "@/components/providers/settings-section"
import { Callout as UiCallout } from "@/components/ui/callout"
import { SetupSteps } from "@/components/providers/setup-steps"
import {
  useProviders,
  type ProviderEntry,
  type ProvidersData,
} from "@/components/providers/use-providers"
import { Button } from "@/components/ui/button"
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from "@/components/ui/empty"
import { Skeleton } from "@/components/ui/skeleton"
import { useTechnicalDetails } from "@/hooks/use-console-preferences"
import { bundleState } from "@/lib/api/bundles"
import { settingRecordsQueryOptions } from "@/lib/api/settings"
import type { BundleStatus, KindInfo } from "@/lib/api/types"
import {
  addonOf,
  isInputSetupCode,
  isProvider,
  isSettingSetupCode,
  missingChain,
  packageRole,
  upgradeAvailable,
  upgradeBlocked,
  type BundleRow,
  type RequirementNode,
} from "@/lib/bundles"
import { currentStep } from "@/lib/providers"
import type { SyncFields } from "@/lib/sync"
import { recordPath } from "@/lib/record-path"
import { groupSettings, type SettingField } from "@/lib/settings"
import { cn } from "@/lib/utils"
import { providerRoute } from "@/router"
import { packageDisplayName } from "@/lib/kind-names"
import { callablePaths } from "@/lib/alerts"

export function ProviderPage() {
  const { authority, pkg } = providerRoute.useParams()
  const { account, connected, error } = providerRoute.useSearch()
  const navigate = useNavigate()
  const id = `${authority}/${pkg}`
  const data = useProviders()
  // The returned account, once its provider has loaded: the note says what
  // the approval starts from its sync (approvedWords).
  const returned = connected
    ? data.providers
        .find((p) => p.row.id === id)
        ?.view?.accounts.find(
          (a) => recordPath(a.record.kind, a.record.id) === connected
        )
    : undefined
  // The sync as the note first read it, kept: the account records are live,
  // and the on-connect run stamping lastSyncedAt must not turn "its first
  // sync is starting" into "a sync is starting" for a sync already done.
  const [kept, setKept] = useState<{
    connected: string
    sync?: Pick<SyncFields, "paused" | "lastSyncedAt">
  }>()
  if (connected && returned && kept?.connected !== connected) {
    setKept({
      connected,
      sync: returned.syncable
        ? {
            paused: returned.sync.paused,
            lastSyncedAt: returned.sync.lastSyncedAt,
          }
        : undefined,
    })
  }
  const oauthReturn = (
    <OAuthReturnNote
      connected={connected}
      error={error}
      sync={connected && kept?.connected === connected ? kept.sync : undefined}
      className="mt-6"
      onDismiss={() =>
        void navigate({
          to: "/providers/$authority/$pkg",
          params: { authority, pkg },
          search: { account },
          replace: true,
        })
      }
    />
  )
  const settings = useQuery(settingRecordsQueryOptions)
  const settingFields = useMemo(
    () =>
      groupSettings(settings.data ?? []).find((g) => g.bundle === id)?.fields ??
      [],
    [settings.data, id]
  )

  // An address with a hash (`#settings`, where a fresh import with an empty
  // setting is sent) scrolls there once the section exists.
  const ready = !data.pending && !settings.isPending
  useEffect(() => {
    if (!ready || !window.location.hash) return
    document
      .getElementById(decodeURIComponent(window.location.hash.slice(1)))
      ?.scrollIntoView?.({ block: "start" })
  }, [ready])

  if (data.pending) return <ProviderSkeleton />
  if (data.error) {
    return (
      <DocPage>
        <Empty className="rounded-surface border py-10">
          <EmptyHeader>
            <EmptyMedia variant="icon">
              <SearchXIcon />
            </EmptyMedia>
            <EmptyTitle>This page didn’t load</EmptyTitle>
            <EmptyDescription>{data.error.message}</EmptyDescription>
          </EmptyHeader>
          <EmptyContent>
            <Button variant="outline" size="sm" onClick={data.refetch}>
              Try again
            </Button>
          </EmptyContent>
        </Empty>
      </DocPage>
    )
  }

  const entry = data.providers.find((p) => p.row.id === id)
  const row = entry?.row ?? data.rows.find((r) => r.id === id && r.status)
  // A catalog entry the repository does not hold and no provider (a
  // catalogue an approval is about to install, an old /registry address)
  // reads as what adding it brings, with Add (decision record 0238).
  const offered = row ? undefined : data.rows.find((r) => r.id === id)
  if (offered) return <OfferedDoc row={offered} data={data} />
  if (!row) {
    return (
      <DocPage>
        <Empty className="rounded-surface border py-10">
          <EmptyHeader>
            <EmptyMedia variant="icon">
              <SearchXIcon />
            </EmptyMedia>
            <EmptyTitle>Nothing here</EmptyTitle>
            <EmptyDescription>
              No provider or package is called <IdText value={id} />.
            </EmptyDescription>
          </EmptyHeader>
          <EmptyContent>
            <Button
              variant="outline"
              size="sm"
              render={<Link to="/providers" />}
            >
              See all providers
            </Button>
          </EmptyContent>
        </Empty>
      </DocPage>
    )
  }
  return entry ? (
    <ProviderDoc
      entry={entry}
      data={data}
      settingFields={settingFields}
      highlight={account}
      notice={oauthReturn}
    />
  ) : (
    <PackageDoc row={row} data={data} settingFields={settingFields} />
  )
}

/** The update control a header carries: offered, stated as blocked below
 * the header, or nothing. */
function useLossy() {
  const [lossy, setLossy] = useState(false)
  const open = useCallback(() => setLossy(true), [])
  const close = useCallback(() => setLossy(false), [])
  return { lossy, open, close }
}

function ProviderDoc({
  entry,
  data,
  settingFields,
  highlight,
  notice,
}: {
  entry: ProviderEntry
  data: ProvidersData
  settingFields: SettingField[]
  highlight?: string
  /** What an account's connect came back with, above everything else. */
  notice?: React.ReactNode
}) {
  const [technical] = useTechnicalDetails()
  const { row, info, view, standing, steps } = entry
  const status = row.status
  const installed = Boolean(status?.installed)
  const chain = data.chains(row)
  const lossy = useLossy()
  const now = currentStep(steps)
  const accounts = view?.accounts ?? []

  return (
    <DocPage>
      <PageHeader
        glyph={<ProviderLogo info={info} size="lg" />}
        title={info.name}
        meta={
          <>
            {standing.pill ? (
              <StandingPill standing={standing} />
            ) : (
              <Pill tone="neutral">Not added</Pill>
            )}
            {entry.updateAvailable && (
              <Pill tone="accent" dot={false}>
                Update available
              </Pill>
            )}
            {technical && <IdText value={row.id} copy />}
            {technical && status?.version !== undefined && (
              <span>version {status.version}</span>
            )}
            {technical && status?.shippedVersion !== undefined && (
              <span>
                installed from shipped version {status.shippedVersion}
              </span>
            )}
          </>
        }
        description={row.catalog?.description}
        actions={
          <HeaderActions
            row={row}
            status={status}
            name={info.name}
            onConfirmLoss={lossy.open}
          />
        }
      />
      <LossyUpgradeDialog
        row={lossy.lossy ? row : undefined}
        name={info.name}
        onClose={lossy.close}
      />

      {notice}
      <ProviderProblems entry={entry} chain={chain} className="mt-6" />
      {installed && (
        <>
          <FailingBadge
            callables={[
              ...(row.catalog?.closure.functions ?? []),
              ...(row.catalog?.closure.agents ?? []),
            ]}
          />
          <AlertsPanel
            refs={callablePaths(
              row.catalog?.closure.functions ?? [],
              row.catalog?.closure.agents ?? []
            )}
          />
        </>
      )}

      <SectionHead
        id="setup"
        title="Set up"
        hint={
          now
            ? `Step ${now.n} of ${steps.length}`
            : "Done. It keeps your copy up to date on its own."
        }
      />
      {missingChain(chain).length > 0 && !installed && (
        <p className="mb-2 text-[12.5px] text-muted-foreground">
          Adding it also adds the{" "}
          {missingChain(chain).length === 1 ? "package" : "packages"} it needs
          first.
        </p>
      )}
      <SetupSteps entry={entry} chain={chain} />

      {view && accounts.length > 0 && (
        <>
          <SectionHead
            id="accounts"
            title="Accounts"
            hint={`${accounts.length} ${accounts.length === 1 ? "account" : "accounts"}`}
          />
          <AccountsSection
            view={view}
            providerName={info.name}
            highlight={highlight}
          />
          {data.accountsRead.data?.capped && (
            <p className="mt-2 text-[12.5px] text-muted-foreground">
              Showing the first accounts only.
            </p>
          )}
          {entry.permissions.length > 0 && (
            <>
              <SectionHead
                id="agents"
                title="What your agents may do"
                hint="Each is off until you allow it"
              />
              <AgentAccessSection entry={entry} />
            </>
          )}
        </>
      )}

      <AddonsSection
        addons={data.addonsOf(row.id)}
        providerName={info.name}
        chains={data.chains}
      />
      <BringsIn
        bundleId={row.id}
        kinds={data.kinds}
        catalog={row.catalog}
        installed={installed}
      />
      <OAuthHosts hosts={row.catalog?.oauthHosts} />
      <ProviderTools catalog={row.catalog} installed={installed} />
      {installed && <RecentActivity bundleId={row.id} name={info.name} />}

      {status && (
        <BundleSettings
          status={status}
          kinds={data.kinds}
          settingFields={settingFields}
          technical={technical}
          // The credentials input is step 2's; everything else is here.
          hideInput={
            view?.configKind
              ? status.inputs?.find((i) => i.kind === view.configKind?.identity)
                  ?.name
              : undefined
          }
        />
      )}

      {technical && accounts.length > 0 && (
        <>
          <SectionHead
            title="Connection details"
            hint="Each account’s sync, the triggers that run it, and what they parked"
          />
          <ConnectionDetails accounts={accounts} />
        </>
      )}
      {technical && <Requirements chain={chain} />}
    </DocPage>
  )
}

/** A package the catalog offers and this repository does not hold: what it
 * is, what adding it brings and what it needs first, with Add. */
function OfferedDoc({ row, data }: { row: BundleRow; data: ProvidersData }) {
  const name = packageDisplayName(row.package || row.name)
  const chain = data.chains(row)
  return (
    <DocPage>
      <PageHeader
        glyph={
          <span className="grid size-11 place-items-center rounded-[10px] border bg-panel text-muted-foreground">
            <PackageIcon aria-hidden className="size-5" />
          </span>
        }
        title={name}
        meta={
          <>
            <Pill tone="neutral">Not added</Pill>
            <span>{packageRole(row).long}</span>
          </>
        }
        description={row.catalog?.description}
        actions={<TakeButton row={row} chain={chain} name={name} label="Add" />}
      />
      {missingChain(chain).length > 0 && (
        <p className="mt-6 text-[12.5px] text-muted-foreground">
          Adding it also adds the{" "}
          {missingChain(chain).length === 1 ? "package" : "packages"} it needs
          first.
        </p>
      )}
      <BringsIn
        bundleId={row.id}
        kinds={data.kinds}
        catalog={row.catalog}
        installed={false}
        title="What it adds"
      />
      <OAuthHosts hosts={row.catalog?.oauthHosts} />
      <ProviderTools catalog={row.catalog} installed={false} />
      <Requirements chain={chain} />
    </DocPage>
  )
}

/** Any other package this repository holds, on the same address. */
function PackageDoc({
  row,
  data,
  settingFields,
}: {
  row: BundleRow
  data: ProvidersData
  settingFields: SettingField[]
}) {
  const [technical] = useTechnicalDetails()
  const status = row.status!
  const name = packageDisplayName(row.package || row.name)
  const lossy = useLossy()
  const state = bundleState(status)
  return (
    <DocPage>
      <PageHeader
        glyph={
          <span className="grid size-11 place-items-center rounded-[10px] border bg-panel text-muted-foreground">
            <PackageIcon aria-hidden className="size-5" />
          </span>
        }
        title={name}
        meta={
          <>
            <Pill
              tone={
                state === "enabled"
                  ? "ok"
                  : state === "quarantined"
                    ? "bad"
                    : "neutral"
              }
            >
              {state === "enabled"
                ? "On"
                : state === "quarantined"
                  ? "Failed to load"
                  : "Paused"}
            </Pill>
            <span>{packageRole(row).long}</span>
            {technical && <IdText value={row.id} copy />}
            {technical && status.version !== undefined && (
              <span>version {status.version}</span>
            )}
            {technical && status.shippedVersion !== undefined && (
              <span>
                installed from shipped version {status.shippedVersion}
              </span>
            )}
            {technical && status.origin && (
              <span>
                from <IdText value={status.origin} />
                {status.originVersion
                  ? ` at version ${status.originVersion}`
                  : ""}
                {status.modified ? ", edited since" : ""}
              </span>
            )}
          </>
        }
        description={row.catalog?.description}
        actions={
          <HeaderActions
            row={row}
            status={status}
            name={name}
            onConfirmLoss={lossy.open}
          />
        }
      />
      <LossyUpgradeDialog
        row={lossy.lossy ? row : undefined}
        name={name}
        onClose={lossy.close}
      />
      {status.quarantined && (
        <Callout className="mt-6">
          <p className="font-medium">{name} failed to load.</p>
          {status.quarantineReason && (
            <p className="text-muted-foreground">{status.quarantineReason}</p>
          )}
          {row.catalog && (
            <div className="mt-1">
              <TakeButton
                row={row}
                chain={data.chains(row)}
                name={name}
                label="Add it again"
              />
            </div>
          )}
        </Callout>
      )}
      {upgradeBlocked(row) && <UpgradeBlockedNote row={row} className="mt-6" />}
      {row.catalog && (
        <div className="mt-6 empty:hidden">
          <ImportAgainNote item={row.catalog} />
        </div>
      )}
      <BundleSettings
        status={status}
        kinds={data.kinds}
        settingFields={settingFields}
        technical={technical}
      />
      <BringsIn
        bundleId={row.id}
        kinds={data.kinds}
        catalog={row.catalog}
        installed={status.installed}
        title="What it adds"
      />
      <OAuthHosts hosts={row.catalog?.oauthHosts} />
      <ProviderTools catalog={row.catalog} installed={status.installed} />
      <Requirements chain={data.chains(row)} />
    </DocPage>
  )
}

function HeaderActions({
  row,
  status,
  name,
  onConfirmLoss,
}: {
  row: BundleRow
  status: BundleStatus | undefined
  name: string
  onConfirmLoss: () => void
}) {
  if (!status) return null
  return (
    <>
      {status.installed && upgradeAvailable(row) && !upgradeBlocked(row) && (
        <UpgradeButton row={row} name={name} onConfirmLoss={onConfirmLoss} />
      )}
      <PauseBundleButton bundle={status} name={name} />
      <RemoveBundleButton
        bundle={status}
        name={name}
        owned={!isProvider(row) && !addonOf(row)}
      />
    </>
  )
}

/** The bundle's settings, what else it still needs, and (technical mode)
 * which record each declared need uses. Renders nothing for a bundle that
 * has none of the three. */
function BundleSettings({
  status,
  kinds,
  settingFields,
  technical,
  hideInput,
}: {
  status: BundleStatus
  kinds: KindInfo[]
  settingFields: SettingField[]
  technical: boolean
  hideInput?: string
}) {
  // A setting item is what the form marks on its field; an input's own
  // problem is its card's (technical) or step 2's.
  const standalone = (status.setup ?? []).filter(
    (item) =>
      !isSettingSetupCode(item.code) &&
      !isInputSetupCode(item.code) &&
      !(item.code === "oauth-client" && hideInput)
  )
  const inputs = (status.inputs ?? []).filter((i) => i.name !== hideInput)
  const unresolved = inputs.filter((i) => !i.record)
  const showInputs = technical && inputs.length > 0
  if (
    !settingFields.length &&
    !standalone.length &&
    !showInputs &&
    !unresolved.length
  )
    return null
  return (
    <section aria-labelledby="settings">
      <SectionHead
        id="settings"
        title="Settings"
        hint={
          settingFields.length
            ? "What it needs from you to run"
            : "What it still needs before it runs"
        }
      />
      <div className="flex flex-col gap-3">
        {standalone.map((item, i) => (
          <SetupItemRow
            key={`${item.code}:${item.input ?? item.record ?? i}`}
            item={item}
            kinds={kinds}
          />
        ))}
        {!technical &&
          unresolved.map((input) => (
            <SetupItemRow
              key={input.name}
              item={
                status.setup?.find((s) => s.input === input.name) ?? {
                  code: "missing",
                  message: `It needs ${input.description ?? input.name}.`,
                }
              }
              kinds={kinds}
            />
          ))}
        {settingFields.length > 0 && <SettingsForm fields={settingFields} />}
        {showInputs && (
          <>
            <p className="mt-2 text-[12.5px] text-muted-foreground">
              Each thing it needs uses one record: the one you pick here, else
              the one named <IdText value="default" />, else the only one there
              is.
            </p>
            {inputs.map((input) => (
              <InputCard
                key={input.name}
                bundle={status}
                input={input}
                kinds={kinds}
              />
            ))}
          </>
        )}
      </div>
    </section>
  )
}

/** The packages this one declares against, nested, each here or missing
 * (and at which version, where it is held below the floor). */
function Requirements({ chain }: { chain: RequirementNode[] }) {
  if (!chain.length) return null
  return (
    <section aria-labelledby="requires">
      <SectionHead
        id="requires"
        title="Needs these packages"
        hint="Everything it points at must be here first"
      />
      <RequirementTree nodes={chain} />
    </section>
  )
}

function RequirementTree({ nodes }: { nodes: RequirementNode[] }) {
  return (
    <ul className="flex flex-col gap-1 text-[13px]">
      {nodes.map((node) => (
        <li key={node.package} data-present={node.present}>
          <span
            className={cn(
              "inline-flex flex-wrap items-center gap-1.5",
              node.present ? "text-muted-foreground" : "text-warning"
            )}
          >
            {node.present ? (
              <CheckIcon aria-hidden className="size-3.5 shrink-0 text-ok" />
            ) : (
              <TriangleAlertIcon aria-hidden className="size-3.5 shrink-0" />
            )}
            <IdText value={node.package} />
            <span>
              {node.present
                ? "here"
                : node.held !== undefined
                  ? `here at version ${node.held}; needs version ${node.atLeast} or later`
                  : "not here yet"}
            </span>
          </span>
          {node.requires.length > 0 && (
            <div className="mt-1 border-l pl-3">
              <RequirementTree nodes={node.requires} />
            </div>
          )}
        </li>
      ))}
    </ul>
  )
}

function Callout({
  children,
  className,
}: {
  children: React.ReactNode
  className?: string
}) {
  return (
    <UiCallout
      tone="bad"
      role="note"
      className={cn("flex items-start gap-2.5 py-3 text-foreground", className)}
    >
      <TriangleAlertIcon
        aria-hidden
        className="mt-0.5 size-4 shrink-0 text-destructive"
      />
      <div className="min-w-0 space-y-0.5">{children}</div>
    </UiCallout>
  )
}

function ProviderSkeleton() {
  return (
    <DocPage>
      <div className="flex items-start gap-3.5">
        <Skeleton className="size-11 rounded-[10px]" />
        <div className="flex-1">
          <Skeleton className="h-7 w-40" />
          <Skeleton className="mt-2 h-4 w-72" />
        </div>
      </div>
      <Skeleton className="mt-10 h-5 w-24" />
      <Skeleton className="mt-3 h-56 w-full rounded-surface" />
    </DocPage>
  )
}

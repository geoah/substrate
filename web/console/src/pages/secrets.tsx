/** Secrets: every token, key and password the owner saved, what uses each,
 * and which agents reach it through that. A value is never shown, because
 * the server never answers with one. */

import { useState, type ReactNode } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Link, useNavigate, useParams } from "@tanstack/react-router"
import { ChevronRightIcon, KeyRoundIcon, PlusIcon } from "lucide-react"

import { CopyButton } from "@/components/identity/copy-button"
import { Facts } from "@/components/identity/facts"
import { PageHeader } from "@/components/identity/page-header"
import { DocPage } from "@/components/identity/page-layout"
import { Pill } from "@/components/identity/pill"
import { SectionHead } from "@/components/identity/section-head"
import { RowList } from "@/components/providers/provider-marks"
import {
  SecretDialog,
  type SecretDialogState,
} from "@/components/secrets/secret-dialogs"
import { Button, buttonVariants } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { ConfirmDialog } from "@/components/ui/confirm-dialog"
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from "@/components/ui/empty"
import { Skeleton } from "@/components/ui/skeleton"
import { useLiveRecords } from "@/hooks/use-live-records"
import { discoveryQueryOptions } from "@/lib/api/discovery"
import {
  SECRET_USER_KINDS,
  secretChangesQueryOptions,
  secretUsersQueryOptions,
} from "@/lib/api/secrets"
import { SECRET_KIND } from "@/lib/api/settings"
import { deleteRecord } from "@/lib/api/sync"
import type { SubstrateRecord } from "@/lib/api/types"
import {
  ENVIRONMENT_KIND,
  ENVIRONMENT_PROVIDER_KIND,
  MCP_SERVER_KIND,
  MODEL_PROVIDER_KIND,
} from "@/lib/core-kinds"
import { tableDateTime } from "@/lib/format"
import {
  isOwnSecret,
  packageSecrets,
  publicKeyOf,
  savesSecrets,
  secretAgents,
  secretName,
  secretUses,
  type PackageSecret,
  type SecretUse,
} from "@/lib/secrets"
import { cappedListWords, refId } from "@/lib/tools"
import { bundleIdOf } from "@/lib/settings"

const quiet = "text-[13px] text-muted-foreground"
const link = "font-medium text-primary-text hover:underline"

function useSecrets() {
  const server = useQuery(discoveryQueryOptions)
  const records = useQuery(secretUsersQueryOptions)
  const changes = useQuery(secretChangesQueryOptions)
  useLiveRecords([...SECRET_USER_KINDS], [["records"]])
  const rows = (records.data ?? []).filter(
    (r) => r.kind === SECRET_KIND && !r.deletedAt
  )
  return {
    supported: savesSecrets(server.data),
    pending: server.isPending || records.isPending,
    failed: server.isError || records.isError,
    retry: () => {
      if (server.isError) void server.refetch()
      if (records.isError) void records.refetch()
    },
    own: rows
      .filter(isOwnSecret)
      .sort((a, b) => secretName(a).localeCompare(secretName(b))),
    packages: packageSecrets(rows),
    uses: secretUses(records.data ?? []),
    changed: (record: SubstrateRecord) =>
      changes.data?.[record.id] ?? record.createdAt,
  }
}

type Secrets = ReturnType<typeof useSecrets>

/** What stands in place of the page until its reads are in. */
function waiting(state: Secrets): ReactNode {
  if (state.pending) return <Skeleton className="mt-6 h-32 rounded-surface" />
  if (state.failed)
    return (
      <Callout className="mt-6 flex flex-wrap items-center gap-3" tone="bad">
        Couldn’t load your secrets.
        <Button size="sm" variant="outline" onClick={state.retry}>
          Try again
        </Button>
      </Callout>
    )
  if (!state.supported)
    return (
      <Callout className="mt-6" tone="neutral">
        This server can’t save secrets yet. Update it to use this page.
      </Callout>
    )
  return null
}

export function SecretsPage() {
  const state = useSecrets()
  const navigate = useNavigate()
  const [dialog, setDialog] = useState<SecretDialogState>()
  const { own, packages, uses } = state
  const wait = waiting(state)
  const add = (
    <Button size="sm" onClick={() => setDialog({ what: "add" })}>
      <PlusIcon /> Add secret
    </Button>
  )
  const makeKey = (
    <Button
      size="sm"
      variant="outline"
      onClick={() => setDialog({ what: "ssh" })}
    >
      <KeyRoundIcon /> Make an SSH key
    </Button>
  )
  return (
    <DocPage>
      <PageHeader
        title="Secrets"
        description="Save a token, key or password once and use it wherever you need it. Substrate never shows a saved value again."
        actions={
          !wait &&
          own.length > 0 && (
            <>
              {makeKey}
              {add}
            </>
          )
        }
      />
      {wait ?? (
        <>
          {own.length ? (
            <RowList className="mt-6">
              {own.map((secret) => (
                <SecretRow
                  key={secret.id}
                  secret={secret}
                  uses={uses.get(secret.id) ?? []}
                  changed={state.changed(secret)}
                />
              ))}
            </RowList>
          ) : (
            <Empty className="mt-6 rounded-surface border py-10">
              <EmptyHeader>
                <EmptyMedia variant="icon">
                  <KeyRoundIcon />
                </EmptyMedia>
                <EmptyTitle>No secrets yet</EmptyTitle>
                <EmptyDescription>
                  Add one here, or save one while you connect something.
                </EmptyDescription>
              </EmptyHeader>
              <EmptyContent className="flex-row flex-wrap justify-center">
                {makeKey}
                {add}
              </EmptyContent>
            </Empty>
          )}
          {packages.length > 0 && (
            <>
              <SectionHead
                title="Asked for by packages"
                hint={packages.length}
              />
              <RowList>
                {packages.map((item) => (
                  <PackageRow key={item.record.id} item={item} own={own} />
                ))}
              </RowList>
            </>
          )}
        </>
      )}
      {dialog && (
        <SecretDialog
          state={dialog}
          taken={own.map((secret) => secret.id)}
          onClose={() => setDialog(undefined)}
          onMade={(id) =>
            // An SSH key is of use only once its public half is copied, and
            // that is on its own page.
            dialog.what === "ssh" &&
            void navigate({ to: "/secrets/$id", params: { id } })
          }
        />
      )}
    </DocPage>
  )
}

function usedBy(uses: readonly SecretUse[]): string {
  const names = [...new Set(uses.map((use) => use.label))]
  return names.length ? `Used by ${cappedListWords(names, 3)}` : "Not used yet"
}

function SecretRow({
  secret,
  uses,
  changed,
}: {
  secret: SubstrateRecord
  uses: SecretUse[]
  changed: string
}) {
  const agents = secretAgents(uses)
  return (
    <Link
      to="/secrets/$id"
      params={{ id: secret.id }}
      className="flex items-center gap-3 bg-background px-4 py-3 hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-none focus-visible:ring-inset"
    >
      <div className="min-w-0 flex-1 [overflow-wrap:anywhere]">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <span className="font-medium">{secretName(secret)}</span>
          {publicKeyOf(secret) && (
            <Pill tone="neutral" dot={false}>
              SSH key
            </Pill>
          )}
        </div>
        <p className={quiet}>{usedBy(uses)}</p>
        {agents.length > 0 && (
          <p className={quiet}>Agents: {cappedListWords(agents)}</p>
        )}
        <p className="text-[12.5px] text-faint">
          Value saved {tableDateTime(changed)}
        </p>
      </div>
      <ChevronRightIcon aria-hidden className="size-4 shrink-0 text-faint" />
    </Link>
  )
}

function PackageRow({
  item,
  own,
}: {
  item: PackageSecret
  own: SubstrateRecord[]
}) {
  const [authority, pkg] = item.bundle.split("/")
  const from = refId(item.record.properties.valueFrom)
  const source = own.find((secret) => secret.id === from)
  const set = !!from || !!item.record.properties.value
  return (
    <Link
      to="/providers/$authority/$pkg"
      params={{ authority, pkg }}
      hash="settings"
      className="flex items-center gap-3 bg-background px-4 py-3 hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-none focus-visible:ring-inset"
    >
      <div className="min-w-0 flex-1 [overflow-wrap:anywhere]">
        <p className="font-medium">{secretName(item.record)}</p>
        <p className={quiet}>
          {item.packageName}
          {source && `, uses ${secretName(source)}`}
        </p>
      </div>
      <Pill tone={set ? "ok" : "neutral"}>{set ? "Saved" : "Not set"}</Pill>
      <ChevronRightIcon aria-hidden className="size-4 shrink-0 text-faint" />
    </Link>
  )
}

const USE_KIND: Record<string, string> = {
  [MCP_SERVER_KIND]: "Connection",
  [MODEL_PROVIDER_KIND]: "AI model provider",
  [ENVIRONMENT_KIND]: "Environment",
  [ENVIRONMENT_PROVIDER_KIND]: "Machine",
  [SECRET_KIND]: "Package",
}

/** The place where the owner chose this secret, and can choose another. */
function UseLink({ use }: { use: SecretUse }) {
  switch (use.kind) {
    case MCP_SERVER_KIND:
      return (
        <Link
          to="/providers/mcp/$id"
          params={{ id: use.id }}
          hash="authentication"
          className={link}
        >
          {use.label}
        </Link>
      )
    case MODEL_PROVIDER_KIND:
      return (
        <Link to="/providers" search={{ model: use.id }} className={link}>
          {use.label}
        </Link>
      )
    case ENVIRONMENT_KIND:
      return (
        <Link
          to="/sandboxes/environments/$id"
          params={{ id: use.id }}
          className={link}
        >
          {use.label}
        </Link>
      )
    case ENVIRONMENT_PROVIDER_KIND:
      return (
        <Link
          to="/sandboxes/providers/$id/edit"
          params={{ id: use.id }}
          className={link}
        >
          {use.label}
        </Link>
      )
    default: {
      const [authority, pkg] = bundleIdOf(use.id).split("/")
      return (
        <Link
          to="/providers/$authority/$pkg"
          params={{ authority, pkg }}
          hash="settings"
          className={link}
        >
          {use.label}
        </Link>
      )
    }
  }
}

function Uses({ uses }: { uses: SecretUse[] }) {
  return (
    <RowList>
      {uses.map((use, index) => (
        <div
          key={index}
          className="space-y-0.5 bg-background px-4 py-3 text-sm [overflow-wrap:anywhere]"
        >
          <div className="flex flex-wrap items-baseline justify-between gap-x-3">
            <UseLink use={use} />
            <span className="text-[12.5px] text-faint">
              {USE_KIND[use.kind]}
            </span>
          </div>
          <p className={quiet}>{use.as}</p>
          {use.agents.length > 0 && (
            <p className={quiet}>Agents: {cappedListWords(use.agents, 6)}</p>
          )}
        </div>
      ))}
    </RowList>
  )
}

export function SecretPage() {
  const { id = "" } = useParams({ strict: false })
  const state = useSecrets()
  const client = useQueryClient()
  const navigate = useNavigate()
  const [dialog, setDialog] = useState<SecretDialogState>()
  const [deleting, setDeleting] = useState(false)
  const secret = state.own.find((s) => s.id === id)
  const uses = state.uses.get(id) ?? []
  const remove = useMutation({
    mutationFn: (record: SubstrateRecord) => deleteRecord(record),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ["records"] })
      void navigate({ to: "/secrets", replace: true })
    },
  })
  const wait = waiting(state)
  if (wait || !secret)
    return (
      <DocPage>
        <PageHeader title="Secret" />
        {wait ?? (
          <Callout tone="warn" className="mt-6">
            This secret is no longer here.{" "}
            <Link to="/secrets" className={link}>
              Back to secrets
            </Link>
          </Callout>
        )}
      </DocPage>
    )
  const publicKey = publicKeyOf(secret)
  const agents = secretAgents(uses)
  return (
    <DocPage>
      <PageHeader
        title={secretName(secret)}
        actions={
          <>
            <Button
              size="sm"
              variant="outline"
              onClick={() => setDialog({ what: "rename", secret })}
            >
              Rename
            </Button>
            <Button
              size="sm"
              onClick={() => setDialog({ what: "replace", secret })}
            >
              Replace value
            </Button>
          </>
        }
      />
      <div className="mt-6">
        <Facts
          rows={[
            ["Value", "Saved and never shown again"],
            ["Last changed", tableDateTime(state.changed(secret))],
            [
              "Agents",
              agents.length
                ? `${cappedListWords(agents, 6)}, through what uses it`
                : "None",
            ],
          ]}
        />
      </div>
      {publicKey && (
        <>
          <SectionHead title="Public key" />
          <p className={quiet + " mb-2"}>
            Put this where the key should open something: in your machine’s
            authorized keys, or in GitHub. It is not a secret.
          </p>
          <div className="flex items-start gap-3 rounded-surface border bg-muted/40 px-4 py-3">
            <code className="min-w-0 flex-1 font-mono text-[12.5px] break-all">
              {publicKey}
            </code>
            <CopyButton value={publicKey} label="Copy public key" />
          </div>
        </>
      )}
      <SectionHead title="Used by" hint={uses.length || undefined} />
      {uses.length ? (
        <Uses uses={uses} />
      ) : (
        <p className={quiet}>
          Nothing uses it yet. Choose it when you connect something, or in an
          environment’s variables.
        </p>
      )}
      <SectionHead title="Delete" />
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className={quiet + " min-w-0 flex-1 basis-64"}>
          {uses.length
            ? "You can delete it once nothing uses it. Choose something else in each place above first."
            : "The value is gone for good. This doesn’t cancel the token where it came from."}
        </p>
        <Button
          size="sm"
          variant="destructive"
          disabled={uses.length > 0}
          onClick={() => setDeleting(true)}
        >
          Delete secret
        </Button>
      </div>
      <ConfirmDialog
        open={deleting}
        title={`Delete ${secretName(secret)}?`}
        consequence="The value is gone for good."
        confirm="Delete secret"
        destructive
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => remove.mutate(secret)}
        onClose={() => {
          remove.reset()
          setDeleting(false)
        }}
      />
      {dialog && (
        <SecretDialog
          state={dialog}
          taken={[]}
          onClose={() => setDialog(undefined)}
          onMade={() => {}}
        />
      )}
      <Link
        to="/secrets"
        className={buttonVariants({ variant: "ghost", size: "sm" }) + " mt-8"}
      >
        All secrets
      </Link>
    </DocPage>
  )
}

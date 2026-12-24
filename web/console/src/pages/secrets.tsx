/** Secrets: every token, key and password the owner saved, what uses each,
 * and which agents reach it through that. A value is never shown, because
 * the server never answers with one. */

import { useState, type ReactNode } from "react"
import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query"
import { Link, useNavigate, useParams } from "@tanstack/react-router"
import { ChevronRightIcon, KeyRoundIcon, PlusIcon } from "lucide-react"

import { CopyButton } from "@/components/identity/copy-button"
import { AuthorizeKey } from "@/components/machines/machine-connect"
import { Facts } from "@/components/identity/facts"
import { PageHeader } from "@/components/identity/page-header"
import { DocPage } from "@/components/identity/page-layout"
import { Pill } from "@/components/identity/pill"
import { SectionHead } from "@/components/identity/section-head"
import { RowList } from "@/components/providers/provider-marks"
import { MoveSecretDialog } from "@/components/secrets/move-secret"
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
import { splitKind } from "@/lib/api/http"
import { referencingInfiniteOptions, referencingRows } from "@/lib/api/records"
import {
  SECRET_USER_KINDS,
  secretChangesQueryOptions,
  secretUsersQueryOptions,
} from "@/lib/api/secrets"
import { SECRET_KIND } from "@/lib/api/settings"
import { deleteRecord } from "@/lib/api/sync"
import { ApiError, type SubstrateRecord } from "@/lib/api/types"
import {
  ENVIRONMENT_KIND,
  ENVIRONMENT_PROVIDER_KIND,
  MCP_SERVER_KIND,
  MODEL_PROVIDER_KIND,
  TRIGGER_KIND,
} from "@/lib/core-kinds"
import { recordTitle, tableDateTime } from "@/lib/format"
import { displayName } from "@/lib/kind-names"
import { humanizeName } from "@/lib/record-schema"
import {
  heldValues,
  isOwnSecret,
  otherSecrets,
  packageSecrets,
  publicKeyOf,
  savesSecrets,
  secretAgents,
  secretName,
  secretRef,
  secretUses,
  type HeldValue,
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
    others: otherSecrets(rows),
    packages: packageSecrets(rows),
    uses: secretUses(records.data ?? []),
    // A package's own are listed as the package's.
    held: (records.data ?? [])
      .filter((r) => r.kind !== SECRET_KIND && !r.deletedAt)
      .flatMap(heldValues)
      .sort((a, b) => a.label.localeCompare(b.label)),
    /** When its value was last saved, where that is known. */
    changed: (record: SubstrateRecord) => changes.data?.[record.id],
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
  const [moving, setMoving] = useState<HeldValue>()
  const { own, others, packages, uses, held } = state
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
          {others.length > 0 && (
            <>
              <SectionHead title="Made for one use" hint={others.length} />
              <p className={quiet + " mb-3"}>
                You can replace the value of one here, but not choose it for
                something else.
              </p>
              <RowList>
                {others.map((secret) => (
                  <SecretRow
                    key={secret.id}
                    secret={secret}
                    uses={uses.get(secret.id) ?? []}
                    changed={state.changed(secret)}
                  />
                ))}
              </RowList>
            </>
          )}
          {held.length > 0 && (
            <>
              <SectionHead title="Saved in one place only" hint={held.length} />
              <p className={quiet + " mb-3"}>
                Save one as a secret to use it elsewhere too, and to replace it
                here when it changes.
              </p>
              <RowList>
                {held.map((value) => (
                  <HeldRow
                    key={`${value.kind}/${value.id}/${value.as}`}
                    value={value}
                    onMove={() => setMoving(value)}
                  />
                ))}
              </RowList>
            </>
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
      {moving && (
        <MoveSecretDialog
          value={moving}
          secrets={own}
          onClose={() => setMoving(undefined)}
        />
      )}
      {dialog && (
        <SecretDialog
          state={dialog}
          secrets={own}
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
  return `Used by ${cappedListWords(names, 3)}`
}

function SecretRow({
  secret,
  uses,
  changed,
}: {
  secret: SubstrateRecord
  uses: SecretUse[]
  changed?: string
}) {
  const others = useOtherUses(secret.id, !uses.length)
  const used = uses.length ? uses : others.uses
  const agents = secretAgents(uses, 4)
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
        {used.length > 0 ? (
          <p className={quiet}>{usedBy(used)}</p>
        ) : (
          others.read && <p className={quiet}>Not used yet</p>
        )}
        {agents && <p className={quiet}>Agents: {agents}</p>}
        {!secret.properties.value && <p className={quiet}>No value yet</p>}
        {changed && (
          <p className="text-[12.5px] text-faint">
            Value saved {tableDateTime(changed)}
          </p>
        )}
      </div>
      <ChevronRightIcon aria-hidden className="size-4 shrink-0 text-faint" />
    </Link>
  )
}

/** A value that one record keeps to itself. */
function HeldRow({ value, onMove }: { value: HeldValue; onMove: () => void }) {
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2 bg-background px-4 py-3">
      <div className="min-w-0 flex-1 basis-48 text-sm [overflow-wrap:anywhere]">
        <UseLink use={value} />
        <p className={quiet}>{value.as}</p>
      </div>
      <Button size="sm" variant="outline" onClick={onMove}>
        Save as a secret
        <span className="sr-only">
          : {value.as} of {value.label}
        </span>
      </Button>
    </div>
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
  [TRIGGER_KIND]: "Trigger",
}

/** The place where the owner chose this secret, and can choose another. */
function UseLink({ use }: { use: Pick<SecretUse, "kind" | "id" | "label"> }) {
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
          to="/sandboxes/machines/$id"
          params={{ id: use.id }}
          className={link}
        >
          {use.label}
        </Link>
      )
    case SECRET_KIND: {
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
    default: {
      const { authority, pkg, name } = splitKind(use.kind)
      return (
        <Link
          to="/data/$authority/$pkg/$name/$id"
          params={{ authority, pkg, name, id: use.id }}
          className={link}
        >
          {use.label}
        </Link>
      )
    }
  }
}

/** What uses a secret and is of none of the kinds this page knows: a record
 * of a kind that a package declares. */
function useOtherUses(
  id: string,
  enabled: boolean
): { uses: SecretUse[]; read: boolean } {
  const read = useInfiniteQuery({
    ...referencingInfiniteOptions(secretRef(id), 200),
    enabled,
  })
  const uses = (read.data?.pages ?? [])
    .flatMap(referencingRows)
    .filter((row) => !SECRET_USER_KINDS.includes(row.record.kind))
    .map(({ record, property }) => ({
      kind: record.kind,
      id: record.id,
      label: recordTitle(record.properties) || humanizeName(record.id),
      as: humanizeName(property.replace(/From$/, "")),
      agents: [],
    }))
  return { uses, read: read.isSuccess }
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
              {USE_KIND[use.kind] ?? displayName(use.kind)}
            </span>
          </div>
          <p className={quiet}>{use.as}</p>
          {secretAgents([use], 6) && (
            <p className={quiet}>Agents: {secretAgents([use], 6)}</p>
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
  const secret = [...state.own, ...state.others].find((s) => s.id === id)
  const others = useOtherUses(id, !!secret && state.supported)
  const uses = [...(state.uses.get(id) ?? []), ...others.uses]
  const reread = () =>
    Promise.all([
      client.invalidateQueries({ queryKey: ["records"] }),
      client.invalidateQueries({ queryKey: ["referencing"] }),
    ])
  const remove = useMutation({
    mutationFn: (record: SubstrateRecord) => deleteRecord(record),
    onSuccess: async () => {
      await reread()
      void navigate({ to: "/secrets", replace: true })
    },
    // Something may use it by now.
    onError: reread,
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
  const agents = secretAgents(uses, 6)
  const changed = state.changed(secret)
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
            [
              "Value",
              secret.properties.value
                ? "Saved and never shown again"
                : "None yet. Add one with Replace value.",
            ],
            ...(changed
              ? [["Last changed", tableDateTime(changed)] as [string, string]]
              : []),
            [
              "Agents",
              agents && !uses.some((use) => use.anyAgent)
                ? `${agents}, through what uses it`
                : agents || "None",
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
          <div className="mt-4">
            <AuthorizeKey publicKey={publicKey} />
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
        error={
          remove.error instanceof ApiError && remove.error.code === "conflict"
            ? "Something uses this secret now, or it changed. Close this and look under Used by."
            : remove.error?.message
        }
        onConfirm={() => remove.mutate(secret)}
        onClose={() => {
          remove.reset()
          setDeleting(false)
        }}
      />
      {dialog && (
        <SecretDialog
          state={dialog}
          secrets={state.own}
          variable={uses.find((use) => use.variable)?.variable}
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

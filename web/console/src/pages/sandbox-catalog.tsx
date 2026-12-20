import { useState, type FormEvent, type ReactNode } from "react"
import {
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { PlusIcon } from "lucide-react"

import { PageHeader } from "@/components/identity/page-header"
import { DocPage } from "@/components/identity/page-layout"
import { Pill } from "@/components/identity/pill"
import { SectionHead } from "@/components/identity/section-head"
import { Button, buttonVariants } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import { Textarea } from "@/components/ui/textarea"
import { useLiveRecords } from "@/hooks/use-live-records"
import { providerOfKind } from "@/lib/actor-identity"
import {
  ACCOUNT_CONFIG_TRAIT,
  traitRecordsQueryOptions,
} from "@/lib/api/bundles"
import { walkPages } from "@/lib/api/compacted"
import { splitKind } from "@/lib/api/http"
import { createRecord, fetchRecordsPage, patchRecord } from "@/lib/api/records"
import { ApiError, type SubstrateRecord } from "@/lib/api/types"
import {
  ENVIRONMENT_KIND,
  LLM_PACKAGE,
  MCP_SERVER_KIND,
} from "@/lib/core-kinds"
import {
  catalogMatches,
  workerIds,
  sameCheckout,
  catalogWorker,
  checkoutMismatch,
  checkoutOrigin,
  type CatalogWorker,
} from "@/lib/sandbox-catalog"
import { accountViewsOf } from "@/lib/sync"
import { refId } from "@/lib/tools"

const kinds = {
  repositories: `${LLM_PACKAGE}/coderepository`,
  providers: `${LLM_PACKAGE}/environmentprovider`,
  environments: ENVIRONMENT_KIND,
  workers: MCP_SERVER_KIND,
}
type Editable = Exclude<keyof typeof kinds, "workers">
type Section = Editable | "credentials"
const sections = {
  repositories: {
    title: "Code repositories",
    create: "Add repository",
    edit: "Edit repository",
    description:
      "Choose the source, base branch and editable directory. Reuse these settings across environments.",
    empty: "Add a repository to give agents a starting point for code changes.",
  },
  providers: {
    title: "Environment providers",
    create: "Add provider",
    edit: "Edit provider",
    description:
      "Group worker connections by the runtime they provide. An operator must set up each worker before you connect it.",
    empty:
      "Group one or more connected workers to start offering environments.",
  },
  environments: {
    title: "Environments",
    create: "Add environment",
    edit: "Edit environment",
    description:
      "Pair a provider with an optional repository. Each environment uses a dedicated worker and starts sandboxes on demand.",
    empty: "Add an environment, then grant agents access to its tools.",
  },
  credentials: {
    title: "Credentials",
    description:
      "Manage worker authentication, private checkouts and GitHub publishing separately. Keep tokens and passwords out of repository guidance.",
  },
}
const quiet = "text-[13px] text-muted-foreground"
const link = "text-[13px] font-medium text-primary-text hover:underline"
const list = "divide-y border-y text-sm [overflow-wrap:anywhere]"
const select =
  "h-9 w-full rounded-lg border border-input bg-background px-2 text-base disabled:opacity-60 md:text-sm"

function value(row: SubstrateRecord | undefined, key: string) {
  const text = row?.properties[key]
  return typeof text === "string" ? text : ""
}

function label(row: SubstrateRecord) {
  return value(row, "label") || row.id
}

function scope(row: SubstrateRecord) {
  const repo = value(row, "repository")
  const directory = value(row, "directory")
  const base = value(row, "base")
  return repo
    ? repo +
        (base ? ` @ ${base}` : "") +
        (directory && directory !== "." ? ` · ${directory}` : "")
    : "No repository"
}

function runtime(row: SubstrateRecord) {
  return row.properties.runtime === "docker"
    ? "Docker"
    : row.properties.runtime === "agentsubstrate"
      ? "Agent Substrate"
      : "Runtime unspecified"
}

type Catalog = {
  repositories: SubstrateRecord[]
  providers: SubstrateRecord[]
  environments: SubstrateRecord[]
  workers: CatalogWorker[]
}

// A worker that already has an environment must stay unavailable even when
// the environment falls beyond the first page.
function catalogQuery(kind: string) {
  return {
    queryKey: ["records", [kind], "sandbox-catalog"],
    queryFn: async ({ signal }: { signal: AbortSignal }) => {
      const { pages } = await walkPages(
        `sandbox catalog ${kind}`,
        (after: string | undefined) =>
          fetchRecordsPage(
            {
              kinds: [kind],
              first: 500,
              after,
              filter:
                kind === MCP_SERVER_KIND
                  ? { properties: { preset: { eq: "sandbox" } } }
                  : undefined,
            },
            signal
          ),
        (page) => page.cursor || undefined
      )
      return pages
        .flatMap((p) => p.records)
        .sort((a, b) => label(a).localeCompare(label(b)))
    },
  }
}

function ConnectWorker() {
  return (
    <Link
      className={buttonVariants({ variant: "outline", size: "sm" })}
      to="/providers/mcp/new"
      search={{ preset: "sandbox" }}
    >
      <PlusIcon /> Connect worker
    </Link>
  )
}

function WorkerLink({ id, children }: { id: string; children: ReactNode }) {
  return (
    <Link className={link} to="/providers/mcp/$id" params={{ id }}>
      {children}
    </Link>
  )
}

export function SandboxCatalogPage({ section }: { section: Section }) {
  const requested =
    section === "repositories"
      ? [kinds.repositories]
      : section === "providers"
        ? [kinds.providers, kinds.workers, kinds.environments]
        : Object.values(kinds)
  const queries = useQueries({ queries: requested.map(catalogQuery) })
  useLiveRecords(
    requested,
    requested.map((kind) => ["records", [kind]])
  )
  const rows = (kind: string) => queries[requested.indexOf(kind)]?.data ?? []
  const catalog: Catalog = {
    repositories: rows(kinds.repositories),
    providers: rows(kinds.providers),
    environments: rows(kinds.environments),
    workers: rows(kinds.workers)
      .map(catalogWorker)
      .filter((worker) => worker.preset === "sandbox"),
  }
  const { title, description } = sections[section]
  return (
    <DocPage>
      <PageHeader title={title} stage="alpha" description={description} />
      {queries.some((q) => q.isError) ? (
        <Callout className="mt-6 flex flex-wrap items-center gap-3" tone="bad">
          Couldn’t load {title.toLowerCase()}.
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              for (const query of queries)
                if (query.isError) void query.refetch()
            }}
          >
            Try again
          </Button>
        </Callout>
      ) : queries.some((q) => q.isPending) ? (
        <Skeleton className="mt-6 h-16" />
      ) : section === "credentials" ? (
        <Credentials catalog={catalog} />
      ) : (
        <Entries key={section} section={section} catalog={catalog} />
      )}
    </DocPage>
  )
}

function Entries({
  section,
  catalog,
}: {
  section: Editable
  catalog: Catalog
}) {
  // Keep the exact version that populated the editor through background refetches.
  const [editing, setEditing] = useState<EditorProps>()
  const rows = catalog[section]
  const info = sections[section]
  const workerNeeded = section === "providers" && !catalog.workers.length
  const providerNeeded = section === "environments" && !catalog.providers.length
  return (
    <>
      <SectionHead
        title={
          section === "repositories"
            ? "Repositories"
            : section === "providers"
              ? "Providers"
              : "On demand"
        }
        hint={rows.length}
        actions={
          <>
            {section === "providers" && <ConnectWorker />}
            {!workerNeeded && !providerNeeded && (
              <Button size="sm" onClick={() => setEditing({ catalog })}>
                <PlusIcon /> {info.create}
              </Button>
            )}
          </>
        }
      />
      {workerNeeded && (
        <p className={quiet}>
          Connect a sandbox worker first, then select it in a provider.
        </p>
      )}
      {providerNeeded && (
        <p className={quiet}>
          <Link className={link} to="/sandboxes/providers">
            Add an environment provider
          </Link>{" "}
          to assign a worker.
        </p>
      )}
      {!rows.length ? (
        !workerNeeded &&
        !providerNeeded && <p className={quiet}>{info.empty}</p>
      ) : (
        <ul className={list}>
          {rows.map((row) => {
            const legacy =
              section === "environments" && !row.properties.environmentProvider
            return (
              <li
                key={row.id}
                className="flex flex-wrap items-center gap-3 py-3"
              >
                <div className="min-w-0 flex-1 basis-52 space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-medium">{label(row)}</span>
                    {section !== "repositories" && (
                      <Status row={row} section={section} catalog={catalog} />
                    )}
                    {legacy && (
                      <Pill tone="neutral" dot={false}>
                        Legacy
                      </Pill>
                    )}
                  </div>
                  <EntryDetail section={section} row={row} catalog={catalog} />
                </div>
                {section === "environments" && (
                  <WorkerLink id={row.id}>Agent access</WorkerLink>
                )}
                <Button
                  size="sm"
                  variant="outline"
                  aria-label={`${legacy ? "Adopt" : "Edit"} ${label(row)}`}
                  onClick={() => setEditing({ row, catalog })}
                >
                  {legacy ? "Adopt" : "Edit"}
                </Button>
              </li>
            )
          })}
        </ul>
      )}
      {editing && (
        <Editor
          section={section}
          {...editing}
          close={() => setEditing(undefined)}
        />
      )}
    </>
  )
}

function Status({
  section,
  row,
  catalog,
}: {
  section: Editable
  row: SubstrateRecord
  catalog: Catalog
}) {
  if (!row.properties.enabled) return <Pill tone="neutral">Paused</Pill>
  if (section === "environments") {
    const provider = catalog.providers.find(
      (p) => p.id === refId(row.properties.environmentProvider)
    )
    const worker = catalog.workers.find((w) => w.id === row.id)
    const repo = catalog.repositories.find(
      (r) => r.id === refId(row.properties.codeRepository)
    )
    if (provider && !provider.properties.enabled)
      return <Pill tone="neutral">Provider paused</Pill>
    if (!catalogMatches(row, provider, repo))
      return <Pill tone="warn">Review settings</Pill>
    if (!worker?.enabled || worker.status !== "connected")
      return <Pill tone="warn">Check connection</Pill>
    if (row.properties.environmentProvider && checkoutMismatch(row, worker))
      return <Pill tone="warn">Incompatible worker</Pill>
    if (
      row.properties.checkoutBinding &&
      (row.properties.checkoutBinding !== worker.grantBinding ||
        !checkoutOrigin(worker))
    )
      return <Pill tone="warn">Review token</Pill>
  }
  return <Pill tone="ok">Enabled</Pill>
}

function EntryDetail({
  section,
  row,
  catalog,
}: {
  section: Editable
  row: SubstrateRecord
  catalog: Catalog
}) {
  if (section === "repositories") return <p className={quiet}>{scope(row)}</p>
  if (section === "providers") {
    const workers = workerIds(row).map(
      (id) =>
        catalog.workers.find((worker) => worker.id === id)?.label ??
        "Missing worker"
    )
    return (
      <p className={quiet}>
        {runtime(row)} · {workers.join(", ") || "No workers"}
      </p>
    )
  }
  const provider = catalog.providers.find(
    (p) => p.id === refId(row.properties.environmentProvider)
  )
  const worker = catalog.workers.find((w) => w.id === row.id)
  return (
    <>
      <p className={quiet}>
        {provider && <>{label(provider)} · </>}
        {runtime(row)} · {worker?.label ?? "Missing worker"}
      </p>
      <p className={quiet}>
        {scope(row)}
        {row.properties.githubAccount ? " · GitHub linked" : ""}
      </p>
      {!!row.properties.environmentProvider &&
        checkoutMismatch(row, worker) && (
          <p className="text-[13px] text-warning">
            The worker checkout differs from this environment. Check the
            repository, branch and directory.
          </p>
        )}
    </>
  )
}

function Credentials({ catalog }: { catalog: Catalog }) {
  const linked = catalog.environments.filter((row) => row.properties.repository)
  const checkouts = catalog.environments.filter(
    (env) =>
      env.properties.checkoutBinding ||
      env.properties.repository ||
      env.properties.codeRepository
  )
  return (
    <>
      <SectionHead title="Worker connections" actions={<ConnectWorker />} />
      {!catalog.workers.length ? (
        <p className={quiet}>
          Connect a worker to configure its authentication.
        </p>
      ) : (
        <ul className={list}>
          {catalog.workers.map((worker) => (
            <li
              key={worker.id}
              className="flex flex-wrap items-center gap-3 py-3"
            >
              <div className="min-w-0 flex-1 basis-44">
                <p className="font-medium">{worker.label}</p>
                <p className={quiet}>
                  {worker.authType === "bearer"
                    ? "Bearer token"
                    : worker.authType === "headers"
                      ? "Headers"
                      : worker.authType === "oauth2"
                        ? "OAuth"
                        : "No authentication"}
                </p>
              </div>
              <WorkerLink id={worker.id}>Manage authentication</WorkerLink>
            </li>
          ))}
        </ul>
      )}
      <SectionHead title="GitHub checkout tokens" />
      <p className={quiet}>
        For private repositories, give a trusted worker read-only access to
        fetch one checkout. The token stays outside guest commands.
      </p>
      {checkouts.length ? (
        <ul className={list + " mt-3"}>
          {checkouts.map((env) => (
            <CheckoutCredential key={env.id} env={env} catalog={catalog} />
          ))}
        </ul>
      ) : (
        <p className={quiet + " mt-2"}>
          Choose a code repository in an environment to configure a token.
        </p>
      )}
      <SectionHead
        title="GitHub publishing"
        actions={
          <Link className={link} to="/providers">
            Manage accounts
          </Link>
        }
      />
      <p className={quiet}>
        Choose a connected GitHub account when editing an environment. Substrate
        uses it to publish approved changes and follow CI.
      </p>
      {!!linked.length && (
        <ul className={list + " mt-3"}>
          {linked.map((env) => (
            <li key={env.id} className="flex flex-wrap items-center gap-3 py-3">
              <div className="min-w-0 flex-1 basis-44">
                <p className="font-medium">{label(env)}</p>
                <p className={quiet}>{scope(env)}</p>
              </div>
              <Pill tone={env.properties.githubAccount ? "ok" : "neutral"}>
                {env.properties.githubAccount ? "Account linked" : "No account"}
              </Pill>
            </li>
          ))}
        </ul>
      )}
      <Link
        className={link + " mt-3 inline-block"}
        to="/sandboxes/environments"
      >
        Manage environments
      </Link>
    </>
  )
}

function saveEntry(
  section: Editable,
  row: SubstrateRecord | undefined,
  catalog: Catalog,
  form: FormData
) {
  const { authority, pkg, name } = splitKind(kinds[section])
  const field = (key: string) => {
    const input = form.get(key)
    return typeof input === "string" ? input.trim() : ""
  }
  const absent = row ? null : undefined
  const properties: Record<string, unknown> = { label: field("label") }
  if (!properties.label) throw new Error("Enter a name.")
  if (section === "repositories") {
    for (const key of ["repository", "base", "directory"])
      properties[key] = field(key)
    for (const key of ["setup", "instructions", "check"])
      properties[key] = field(key) || absent
  } else {
    properties.enabled = form.has("enabled")
    if (section === "providers") {
      const connections = form
        .getAll("connections")
        .filter((id) => typeof id === "string")
      if (!connections.length)
        throw new Error("Choose at least one worker connection.")
      if (connections.length > 100)
        throw new Error("Choose up to 100 worker connections.")
      properties.connections = connections.map(
        (id) => `${MCP_SERVER_KIND}/${id}`
      )
      properties.runtime = field("runtime")
    } else {
      const provider = catalog.providers.find(
        (p) => p.id === field("environmentProvider")
      )
      const worker = row?.id ?? field("worker")
      if (
        !provider ||
        !workerIds(provider).includes(worker) ||
        !catalog.workers.some((w) => w.id === worker)
      )
        throw new Error("Select a provider that offers this worker.")
      if (!provider.properties.enabled && properties.enabled)
        throw new Error(
          "Resume the provider or turn off Enabled to save a paused environment."
        )
      const repo = catalog.repositories.find(
        (r) => r.id === field("codeRepository")
      )
      if (!repo && field("codeRepository") !== "@none")
        throw new Error("Choose a repository or select No repository.")
      properties.provider = `${MCP_SERVER_KIND}/${worker}`
      properties.environmentProvider = `${kinds.providers}/${provider.id}`
      properties.runtime = provider.properties.runtime
      properties.lifecycle = "ondemand"
      properties.codeRepository = repo
        ? `${kinds.repositories}/${repo.id}`
        : absent
      for (const key of ["repository", "base", "directory"])
        properties[key] = repo?.properties[key] ?? absent
      properties.githubAccount = (repo && field("githubAccount")) || absent
      if (!row)
        return createRecord(authority, pkg, name, {
          id: worker,
          ifVersion: 0,
          properties,
        })
    }
  }
  return row
    ? patchRecord(authority, pkg, name, row.id, {
        properties,
        ifVersion: row.version,
      })
    : createRecord(authority, pkg, name, { properties })
}

type EditorProps = { row?: SubstrateRecord; catalog: Catalog }

function Editor({
  section,
  row,
  catalog,
  close,
}: EditorProps & { section: Editable; close: () => void }) {
  const client = useQueryClient()
  const info = sections[section]
  const save = useMutation({
    mutationFn: (form: FormData) => saveEntry(section, row, catalog, form),
    onSuccess: async (saved) => {
      const { authority, pkg, name } = splitKind(kinds[section])
      // Providers and environments also turn on grants on their workers.
      await Promise.all([
        client.invalidateQueries({ queryKey: ["records"] }),
        client.invalidateQueries({
          queryKey: ["record", authority, pkg, name, saved.id],
        }),
        client.invalidateQueries({
          queryKey: ["record", authority, pkg, splitKind(MCP_SERVER_KIND).name],
        }),
      ])
      close()
    },
    onError: (error) => {
      if (error instanceof ApiError && error.code === "conflict")
        void client.invalidateQueries({ queryKey: ["records"] })
    },
  })
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !save.isPending) close()
      }}
    >
      <DialogContent className="sm:max-w-lg" showCloseButton={!save.isPending}>
        <DialogHeader>
          <DialogTitle>{row ? info.edit : info.create}</DialogTitle>
          <DialogDescription>{info.description}</DialogDescription>
        </DialogHeader>
        <form
          className="grid min-w-0 gap-4 [&_select]:max-w-full"
          onSubmit={(event) => {
            event.preventDefault()
            if (!save.isPending) save.mutate(new FormData(event.currentTarget))
          }}
        >
          <fieldset className="min-w-0 space-y-3" disabled={save.isPending}>
            <Field label="Name">
              <Input
                required
                maxLength={160}
                name="label"
                defaultValue={value(row, "label")}
              />
            </Field>
            {section === "repositories" ? (
              <RepositoryFields row={row} />
            ) : section === "providers" ? (
              <ProviderFields row={row} catalog={catalog} />
            ) : (
              <EnvironmentFields row={row} catalog={catalog} />
            )}
            {section !== "repositories" && (
              <label className="flex items-center gap-2 font-medium">
                <input
                  type="checkbox"
                  name="enabled"
                  defaultChecked={row ? row.properties.enabled === true : true}
                />{" "}
                Enabled
              </label>
            )}
            {row && (
              <Callout tone="warn">
                {section === "providers"
                  ? "Pausing this provider blocks new work in all its environments. Changing workers or runtime may require updating those environments."
                  : section === "repositories"
                    ? "If you change the checkout, review each environment that uses it before starting new work."
                    : "Changes can interrupt existing chats. Check agent access before starting new work."}
              </Callout>
            )}
          </fieldset>
          {save.error && (
            <Callout tone="bad">
              {save.error instanceof ApiError && save.error.code === "conflict"
                ? "Someone changed these settings. Close the editor and reopen it to review the latest version."
                : save.error.message}
            </Callout>
          )}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={save.isPending}
              onClick={close}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={save.isPending}>
              {save.isPending ? "Saving…" : "Save"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="block min-w-0 space-y-1">
      <span className="font-medium">{label}</span>
      {children}
    </label>
  )
}

function RepositoryFields({ row }: Pick<EditorProps, "row">) {
  return (
    <>
      <Field label="GitHub repository">
        <Input
          name="repository"
          required
          placeholder="owner/name"
          defaultValue={value(row, "repository")}
        />
      </Field>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label="Base branch">
          <Input
            name="base"
            required
            defaultValue={value(row, "base") || "main"}
          />
        </Field>
        <Field label="Editable directory">
          <Input
            name="directory"
            required
            defaultValue={value(row, "directory") || "."}
          />
        </Field>
      </div>
      <p className={quiet}>
        Use a relative path or <code>.</code> for the whole repository outside{" "}
        <code>.github</code>.
      </p>
      <fieldset className="min-w-0 space-y-3 border-t pt-2">
        <legend className="pr-2 font-medium">Agent guidance (optional)</legend>
        <p className={quiet}>
          Agents can read this guidance. Nothing runs automatically. Keep tokens
          and passwords out of these fields.
        </p>
        {(
          [
            ["setup", "Setup"],
            ["instructions", "Instructions"],
            ["check", "Checks"],
          ] as const
        ).map(([name, title]) => (
          <Field key={name} label={title}>
            <Textarea
              name={name}
              maxLength={2048}
              defaultValue={value(row, name)}
            />
          </Field>
        ))}
      </fieldset>
    </>
  )
}

function ProviderFields({ row, catalog }: EditorProps) {
  const selected = workerIds(row)
  return (
    <>
      <Field label="Runtime">
        <select
          className={select}
          name="runtime"
          defaultValue={value(row, "runtime") || "docker"}
        >
          <option value="docker">Docker</option>
          <option value="agentsubstrate">Agent Substrate</option>
        </select>
      </Field>
      <fieldset className="min-w-0">
        <legend className="mb-1 font-medium">Worker connections</legend>
        <p className={quiet}>
          Select one to 100 workers. Each serves one environment. Adding a
          worker requires explicit grants for agent access.
        </p>
        <div className="mt-1 max-h-56 divide-y overflow-auto">
          {catalog.workers.map((worker) => {
            const owner = catalog.environments.find(
              (entry) => entry.id === worker.id
            )
            return (
              <label
                key={worker.id}
                className="flex items-center gap-2 py-2 [overflow-wrap:anywhere]"
              >
                <input
                  type="checkbox"
                  name="connections"
                  defaultChecked={selected.includes(worker.id)}
                  value={worker.id}
                />
                {worker.label}
                {owner && <span className={quiet}>Used by {label(owner)}</span>}
              </label>
            )
          })}
        </div>
      </fieldset>
    </>
  )
}

function EnvironmentFields({ row, catalog }: EditorProps) {
  const initialProvider = refId(row?.properties.environmentProvider)
  const [providerId, setProviderId] = useState(initialProvider ?? "")
  const provider = catalog.providers.find((p) => p.id === providerId)
  const workers = catalog.workers.filter(
    (worker) =>
      workerIds(provider).includes(worker.id) &&
      (row
        ? worker.id === row.id
        : !catalog.environments.some((e) => e.id === worker.id))
  )
  const initialRepo = refId(row?.properties.codeRepository)
  const needsChoice =
    !!row?.properties.repository &&
    !catalog.repositories.some(
      (r) => r.id === initialRepo && sameCheckout(row, r)
    )
  const [repoId, setRepoId] = useState(
    needsChoice ? "" : (initialRepo ?? "@none")
  )
  const repo = catalog.repositories.find((r) => r.id === repoId)
  return (
    <>
      <Field label="Environment provider">
        <select
          required
          className={select}
          name="environmentProvider"
          value={providerId}
          onChange={(event) => setProviderId(event.target.value)}
        >
          <option value="">Choose a provider</option>
          {catalog.providers.map((p) => (
            <option
              key={p.id}
              value={p.id}
              disabled={!!row && !workerIds(p).includes(row.id)}
            >
              {label(p)} · {runtime(p)}
              {!p.properties.enabled ? " (paused)" : ""}
            </option>
          ))}
        </select>
      </Field>
      <Field label="Worker connection">
        <select
          key={providerId}
          required
          className={select}
          name="worker"
          defaultValue={row?.id ?? ""}
          disabled={!provider || !!row}
        >
          {!row && <option value="">Choose an available worker</option>}
          {row && !workers.length && (
            <option value={row.id}>
              {catalog.workers.find((w) => w.id === row.id)?.label ??
                "Missing worker"}
            </option>
          )}
          {workers.map((worker) => (
            <option key={worker.id} value={worker.id}>
              {worker.label}
            </option>
          ))}
        </select>
      </Field>
      {provider && !provider.properties.enabled && (
        <Callout tone="warn">
          This provider is paused. Turn off Enabled to save a paused
          environment.
        </Callout>
      )}
      {row && !catalog.providers.some((p) => workerIds(p).includes(row.id)) && (
        <Callout tone="warn">
          Add this worker to an{" "}
          <Link className={link} to="/sandboxes/providers">
            environment provider
          </Link>{" "}
          before saving.
        </Callout>
      )}
      {provider && !workers.length && (
        <Callout tone="warn">
          No available worker.{" "}
          <Link className={link} to="/sandboxes/providers">
            Check provider connections
          </Link>
        </Callout>
      )}
      <p className={quiet}>
        An operator must configure this worker with the matching runtime and
        checkout. Grant agents access after saving.
      </p>
      {row?.properties.checkoutBinding ? (
        <Callout tone="warn">
          Before changing the provider or checkout, remove the token in{" "}
          <Link to="/sandboxes/credentials" className={link}>
            Credentials
          </Link>
          .
        </Callout>
      ) : null}
      {needsChoice && row && (
        <Callout tone="warn">
          Current checkout is {scope(row)}. Select a matching repository to keep
          it, or choose No repository to remove it.
        </Callout>
      )}
      <Field label="Code repository">
        <select
          required
          className={select}
          name="codeRepository"
          value={repoId}
          onChange={(event) => setRepoId(event.target.value)}
        >
          {needsChoice && <option value="">Choose a repository</option>}
          <option value="@none">No repository</option>
          {catalog.repositories.map((r) => (
            <option key={r.id} value={r.id}>
              {label(r)} · {scope(r)}
            </option>
          ))}
        </select>
      </Field>
      {!catalog.repositories.length && (
        <Link className={link} to="/sandboxes/repositories">
          Add a code repository
        </Link>
      )}
      {row &&
      row.properties.githubAccount &&
      repoId &&
      (!repo || !sameCheckout(row, repo)) ? (
        <Callout tone="warn">
          Changing the checkout clears the previous publishing account. Select
          an account again to authorize this checkout.
        </Callout>
      ) : null}
      {repo && (
        <GitHubAccounts
          key={repo.id + "/" + repo.version}
          current={
            row &&
            sameCheckout(row, repo) &&
            (repo.id === initialRepo || needsChoice)
              ? value(row, "githubAccount")
              : ""
          }
        />
      )}
    </>
  )
}

function GitHubAccounts({ current }: { current: string }) {
  const [account, setAccount] = useState(current)
  const accounts = useQuery(traitRecordsQueryOptions(ACCOUNT_CONFIG_TRAIT))
  const choices = accountViewsOf(accounts.data?.records ?? [], []).filter(
    (a) => providerOfKind(a.record.kind)?.name === "GitHub"
  )
  return (
    <>
      <Field label="GitHub account (optional)">
        <select
          className={select}
          name="githubAccount"
          value={account}
          onChange={(event) => setAccount(event.target.value)}
        >
          <option value="">No publishing account</option>
          {current && !choices.some((item) => item.record.id === current) && (
            <option value={current}>Keep saved account</option>
          )}
          {choices.map((item) => (
            <option key={item.record.id} value={item.record.id}>
              {item.label}
            </option>
          ))}
        </select>
      </Field>
      {accounts.isError ? (
        <p role="alert">
          Couldn’t load GitHub accounts.{" "}
          <Button
            size="sm"
            type="button"
            variant="outline"
            onClick={() => void accounts.refetch()}
          >
            Try again
          </Button>
        </p>
      ) : accounts.isPending ? (
        <p className={quiet}>Loading accounts…</p>
      ) : (
        !choices.length && (
          <Link className={link} to="/providers">
            Connect a GitHub account
          </Link>
        )
      )}
      <p className={quiet}>
        Substrate uses this account for approved pull requests and CI checks.
      </p>
    </>
  )
}

type CheckoutTarget = { origin: string; worker: string; binding: string }

function checkoutTarget(
  env: SubstrateRecord,
  catalog: Catalog
): CheckoutTarget | string {
  const worker = catalog.workers.find((w) => w.id === env.id)
  if (!env.properties.environmentProvider || !env.properties.codeRepository)
    return "Select a provider and code repository in the environment first."
  if (checkoutMismatch(env, worker))
    return "The worker checkout differs from this environment. Check the runtime, repository, branch and directory."
  const provider = catalog.providers.find(
    (p) => p.id === refId(env.properties.environmentProvider)
  )
  const repo = catalog.repositories.find(
    (r) => r.id === refId(env.properties.codeRepository)
  )
  if (!catalogMatches(env, provider, repo))
    return "Review the provider and repository settings before adding a token."
  if (!worker?.enabled || worker.status !== "connected" || !worker.grantBinding)
    return "Connect the worker to add a token."
  if (worker.checkout?.token !== true)
    return "This worker does not advertise support for checkout tokens. Refresh the connection after upgrading it."
  const origin = checkoutOrigin(worker)
  if (!origin)
    return "Choose a trusted worker with Streamable HTTP over HTTPS and bearer authentication."
  return {
    origin,
    worker: worker.label,
    binding: worker.grantBinding,
  }
}

function CheckoutCredential({
  env,
  catalog,
}: {
  env: SubstrateRecord
  catalog: Catalog
}) {
  const [review, setReview] = useState<{
    version: number
    target?: CheckoutTarget
  }>()
  const target = checkoutTarget(env, catalog)
  const binding = value(env, "checkoutBinding")
  const worker = catalog.workers.find((w) => w.id === env.id)
  const stale = !!binding && binding !== worker?.grantBinding
  const changed =
    review?.version !== env.version ||
    (!!review?.target &&
      (typeof target === "string" ||
        target.binding !== review.target.binding ||
        target.origin !== review.target.origin ||
        target.worker !== review.target.worker))
  const action = binding ? "Replace token" : "Add token"
  return (
    <li className="flex flex-wrap items-center gap-3 py-3">
      <div className="min-w-0 flex-1 basis-56 space-y-1">
        <div className="flex flex-wrap items-center gap-2">
          <span className="font-medium">{label(env)}</span>
          <Pill tone={stale ? "warn" : binding ? "ok" : "neutral"}>
            {stale
              ? "Worker changed"
              : binding
                ? "Token configured"
                : "No token"}
          </Pill>
        </div>
        <p className={quiet}>
          {scope(env)}
          {worker && <> · {worker.label}</>}
        </p>
        {stale && (
          <p className="text-[13px] text-warning">
            Replace the token for the current worker or remove it.
          </p>
        )}
        {typeof target === "string" && <p className={quiet}>{target}</p>}
      </div>
      {typeof target !== "string" && (
        <Button
          size="sm"
          variant="outline"
          aria-label={action + " for " + label(env)}
          onClick={() => setReview({ version: env.version, target })}
        >
          {action}
        </Button>
      )}
      {binding && (
        <Button
          size="sm"
          variant="outline"
          aria-label={"Remove token for " + label(env)}
          onClick={() => setReview({ version: env.version })}
        >
          Remove token
        </Button>
      )}
      {review && (
        <CheckoutDialog
          env={env}
          version={review.version}
          target={review.target}
          changed={changed}
          close={() => setReview(undefined)}
        />
      )}
    </li>
  )
}

function CheckoutDialog({
  env,
  version,
  target,
  changed,
  close,
}: {
  env: SubstrateRecord
  version: number
  target?: CheckoutTarget
  changed: boolean
  close: () => void
}) {
  const client = useQueryClient()
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState("")
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (saving || changed) return
    // Read once at submit and bypass the mutation cache. Neither server
    // responses nor validation errors are safe to echo in a credential form.
    const field = event.currentTarget.elements.namedItem("token")
    let token: string | null = null
    if (target) {
      if (!(field instanceof HTMLInputElement)) return
      token = field.value.trim()
      field.value = ""
      if (!/^[A-Za-z0-9._-]{16,4096}$/.test(token)) {
        setError("Enter a valid GitHub token without spaces.")
        return
      }
    }
    const { authority, pkg, name } = splitKind(ENVIRONMENT_KIND)
    setError("")
    setSaving(true)
    try {
      await patchRecord(authority, pkg, name, env.id, {
        ifVersion: version,
        properties: {
          checkoutBinding: target?.binding ?? null,
          checkoutToken: token,
        },
      })
      await Promise.all([
        client.invalidateQueries({ queryKey: ["records"] }),
        client.invalidateQueries({
          queryKey: ["record", authority, pkg, name, env.id],
        }),
      ])
      close()
    } catch (cause) {
      if (cause instanceof ApiError && cause.code === "conflict") {
        setError(
          "This environment changed. Reopen the dialog to review the latest settings."
        )
        void client.invalidateQueries({ queryKey: ["records"] })
      } else
        setError(
          "Couldn’t update the checkout token. Check the worker and try again."
        )
    } finally {
      setSaving(false)
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !saving) close()
      }}
    >
      <DialogContent className="sm:max-w-md" showCloseButton={!saving}>
        <DialogHeader>
          <DialogTitle>
            {target
              ? env.properties.checkoutBinding
                ? "Replace checkout token"
                : "Add checkout token"
              : "Remove checkout token?"}
          </DialogTitle>
          <DialogDescription className="[overflow-wrap:anywhere]">
            {label(env)} · {scope(env)}
          </DialogDescription>
        </DialogHeader>
        <form
          className="grid min-w-0 gap-4"
          onSubmit={submit}
          autoComplete="off"
        >
          {target ? (
            <>
              <Callout tone="warn" className="[overflow-wrap:anywhere]">
                Only continue if you trust <strong>{target.worker}</strong> at{" "}
                <strong>{target.origin}</strong>. Substrate sends the token to
                this worker for Git fetch. Guest commands never receive it.
              </Callout>
              <Field label="Read-only GitHub token">
                <Input
                  type="password"
                  name="token"
                  autoComplete="new-password"
                  maxLength={4096}
                  spellCheck={false}
                  required
                  disabled={saving || changed}
                  aria-describedby="checkout-token-help"
                />
              </Field>
              <p id="checkout-token-help" className={quiet}>
                Limit the token to read-only access to{" "}
                {value(env, "repository")}. Substrate seals it and never
                displays it again.
              </p>
            </>
          ) : (
            <p>
              Substrate will stop sending this token for new fetches. Private
              checkouts may fail. Remove the token in GitHub to revoke it there.
            </p>
          )}
          {changed && !saving ? (
            <Callout tone="warn">
              Settings changed. Close this dialog and review the environment and
              worker again.
            </Callout>
          ) : (
            error && <Callout tone="bad">{error}</Callout>
          )}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={saving}
              onClick={close}
            >
              Cancel
            </Button>
            <Button
              type="submit"
              variant={target ? "default" : "destructive"}
              disabled={saving || changed}
            >
              {saving ? "Saving…" : target ? "Save token" : "Remove token"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

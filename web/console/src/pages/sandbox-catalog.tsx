import { useState, type ReactNode } from "react"
import {
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query"
import { Link, useNavigate } from "@tanstack/react-router"
import { PlusIcon } from "lucide-react"

import { EnvironmentDetails } from "@/components/agent/environment-details"
import { EnvironmentForm } from "@/components/machines/environment-form"
import { MachineEnvironment } from "@/components/machines/environment-page"
import {
  EnvironmentList,
  MachineList,
  RepositoryList,
} from "@/components/machines/catalog-lists"
import { MachineDetails } from "@/components/machines/machine-details"
import { MachineForm } from "@/components/machines/machine-form"
import { RepositoryEditor } from "@/components/machines/repository-editor"
import { RepositoryScope } from "@/components/agent/repository-scope"
import { PageHeader } from "@/components/identity/page-header"
import { DocPage } from "@/components/identity/page-layout"
import { Pill } from "@/components/identity/pill"
import { SectionHead } from "@/components/identity/section-head"
import { Button, buttonVariants } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import { Textarea } from "@/components/ui/textarea"
import { RepositorySummary } from "@/components/agent/repository-summary"
import { useLiveReads } from "@/hooks/use-live-reads"
import { providerOfKind } from "@/lib/actor-identity"
import {
  ACCOUNT_CONFIG_TRAIT,
  traitRecordsQueryOptions,
} from "@/lib/api/bundles"
import { walkPages } from "@/lib/api/compacted"
import { discoveryQueryOptions, hasFeature } from "@/lib/api/discovery"
import { splitKind } from "@/lib/api/http"
import { MACHINES_FEATURE } from "@/lib/api/machines"
import {
  createRecord,
  fetchRecordsPage,
  patchRecord,
  recordsQueryOptions,
} from "@/lib/api/records"
import { ApiError, type SubstrateRecord } from "@/lib/api/types"
import {
  AGENT_KIND,
  ASSISTANT_AGENT,
  CODE_REPOSITORY_KIND,
  ENVIRONMENT_KIND,
  ENVIRONMENT_PROVIDER_KIND,
  MCP_SERVER_KIND,
} from "@/lib/core-kinds"
import { isMachine, type Standing } from "@/lib/machines"
import {
  githubCloneUrl,
  githubSlug,
  repositoryDirectory,
  catalogLabel,
  catalogScope,
  catalogText,
  runtimeName,
  workerIds,
  sameCheckout,
  catalogWorker,
  machineOf,
  workerStanding,
  checkoutMismatch,
  checkoutRuntime,
  type Catalog,
} from "@/lib/sandbox-catalog"
import { catalogSections as sections } from "@/lib/sandbox-sections"
import { accountViewsOf } from "@/lib/sync"
import { refId } from "@/lib/tools"

const kinds = {
  repositories: CODE_REPOSITORY_KIND,
  machines: ENVIRONMENT_PROVIDER_KIND,
  environments: ENVIRONMENT_KIND,
  workers: MCP_SERVER_KIND,
}
type Editable = Exclude<keyof typeof kinds, "workers">
const quiet = "text-[13px] text-muted-foreground"
const link = "text-[13px] font-medium text-primary-text hover:underline"
const list = "divide-y border-y text-sm [overflow-wrap:anywhere]"
const select =
  "h-9 w-full rounded-lg border border-input bg-background px-2 text-base disabled:opacity-60 md:text-sm"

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
      const [{ head, generation }] = pages
      return {
        head,
        generation,
        rows: pages
          .flatMap((p) => p.records)
          .sort((a, b) => catalogLabel(a).localeCompare(catalogLabel(b))),
      }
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

const rowsOf = {
  repositories: "repositories",
  machines: "providers",
  environments: "environments",
} as const

export function SandboxCatalogPage({
  section,
  action,
  id,
  machine,
  repository,
}: {
  section: Editable
  /** `view` is the page of one machine or environment. */
  action?: "new" | "edit" | "view"
  id?: string
  /** What a new environment begins with. */
  machine?: string
  repository?: string
}) {
  const discovery = useQuery(discoveryQueryOptions)
  const machines = hasFeature(discovery.data, MACHINES_FEATURE, 1)
  const assistant = useQuery({
    ...recordsQueryOptions({
      kinds: [AGENT_KIND],
      filter: { ids: [ASSISTANT_AGENT] },
      first: 1,
    }),
    enabled: machines && section === "environments",
  })
  const requested =
    section === "repositories" && !machines
      ? [kinds.repositories]
      : section === "machines" && !machines
        ? [kinds.machines, kinds.workers, kinds.environments]
        : Object.values(kinds)
  const queries = useQueries({ queries: requested.map(catalogQuery) })
  useLiveReads(
    requested,
    requested.map((kind) => ["records", [kind]]),
    queries
  )
  const rows = (kind: string) =>
    queries[requested.indexOf(kind)]?.data?.rows ?? []
  const catalog: Catalog = {
    repositories: rows(kinds.repositories),
    providers: rows(kinds.machines),
    environments: rows(kinds.environments),
    workers: rows(kinds.workers)
      .map(catalogWorker)
      .filter((worker) => worker.preset === "sandbox"),
  }
  const info = sections[section]
  const row = catalog[rowsOf[section]].find((e) => e.id === id)
  const title = !action
    ? info.label
    : action === "new"
      ? info.create
      : action === "edit"
        ? info.edit
        : row
          ? catalogLabel(row)
          : info.one
  const missing = action && action !== "new" && !row
  const canAdd =
    catalog[rowsOf[section]].length > 0 &&
    (section !== "environments" || catalog.providers.length > 0)
  return (
    <DocPage>
      <PageHeader
        title={title}
        stage={action && machines ? undefined : "alpha"}
        description={
          action === "view" || (action && machines)
            ? undefined
            : info.description
        }
        actions={
          action === "view" && row
            ? section === "environments" &&
              !(machines && machineOf(row, catalog)) && (
                <>
                  <Link
                    className={buttonVariants({
                      size: "sm",
                      variant: "outline",
                    })}
                    to="/sandboxes/environments/$id/access"
                    params={{ id: row.id }}
                  >
                    Agent access
                  </Link>
                  <Link
                    className={buttonVariants({
                      size: "sm",
                      variant: "outline",
                    })}
                    to="/sandboxes/environments/$id/edit"
                    params={{ id: row.id }}
                  >
                    Edit
                  </Link>
                </>
              )
            : machines &&
              !action &&
              canAdd && (
                <Link
                  className={buttonVariants({ size: "sm" })}
                  to={`/sandboxes/${section}/new`}
                >
                  <PlusIcon /> {info.create}
                </Link>
              )
        }
      />
      {queries.some((q) => q.isError) ? (
        <Callout className="mt-6 flex flex-wrap items-center gap-3" tone="bad">
          Couldn’t load {info.label.toLowerCase()}.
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
      ) : missing ? (
        <Callout tone="warn" className="mt-6">
          This item is no longer available.{" "}
          <Link className={link} to={info.to}>
            Back to {info.label.toLowerCase()}
          </Link>
        </Callout>
      ) : machines && assistant.isPending && section === "environments" ? (
        <Skeleton className="mt-6 h-16" />
      ) : machines ? (
        <MachineSection
          section={section}
          action={action}
          row={row}
          catalog={catalog}
          machine={machine}
          repository={repository}
          assistant={!!assistant.data?.records.some((r) => !r.deletedAt)}
        />
      ) : action === "view" && row ? (
        section === "environments" ? (
          <EnvironmentDetails key={row.id} env={row} catalog={catalog} />
        ) : (
          <Editor section={section} row={row} catalog={catalog} />
        )
      ) : action ? (
        <Editor
          key={section + "/" + action + "/" + id}
          section={section}
          row={row}
          catalog={catalog}
        />
      ) : (
        <Entries section={section} catalog={catalog} />
      )}
    </DocPage>
  )
}

/** The pages of a server that keeps machines. What is reached by worker
 * address keeps the forms below. */
function MachineSection({
  section,
  action,
  row,
  catalog,
  machine,
  repository,
  assistant,
}: {
  section: Editable
  action?: "new" | "edit" | "view"
  row?: SubstrateRecord
  catalog: Catalog
  machine?: string
  repository?: string
  assistant: boolean
}) {
  // The provider whose environments are set up by worker address.
  const [worker, setWorker] = useState(() => {
    const provider = catalog.providers.find((p) => p.id === machine)
    return provider && !isMachine(provider) ? provider.id : undefined
  })
  if (section === "repositories")
    return action ? (
      <RepositoryEditor key={row?.id} row={row} catalog={catalog} />
    ) : (
      <RepositoryList catalog={catalog} />
    )
  if (section === "machines") {
    if (!action) return <MachineList catalog={catalog} />
    if (action === "view" && row)
      return <MachineDetails key={row.id} machine={row} catalog={catalog} />
    return row && !isMachine(row) ? (
      <Editor key={row.id} section={section} row={row} catalog={catalog} />
    ) : (
      <MachineForm key={row?.id} row={row} catalog={catalog} />
    )
  }
  if (!action) return <EnvironmentList catalog={catalog} />
  const own = row && machineOf(row, catalog)
  if (action === "view" && row)
    return own ? (
      <MachineEnvironment
        key={row.id}
        env={row}
        machine={own}
        catalog={catalog}
        assistant={assistant}
      />
    ) : (
      <EnvironmentDetails key={row.id} env={row} catalog={catalog} />
    )
  if (action === "new" && !catalog.providers.length)
    return <EnvironmentList catalog={{ ...catalog, environments: [] }} />
  const only = !catalog.providers.some(isMachine)
  if (row ? !own : only || worker)
    return (
      <Editor
        key={row?.id ?? worker}
        section={section}
        row={row}
        catalog={catalog}
        provider={worker ?? (only ? catalog.providers[0].id : undefined)}
      />
    )
  return (
    <EnvironmentForm
      key={row?.id}
      row={row}
      catalog={catalog}
      machine={machine}
      repository={repository}
      assistant={assistant}
      onWorker={
        !row && catalog.providers.some((p) => !isMachine(p))
          ? setWorker
          : undefined
      }
    />
  )
}

function Entries({
  section,
  catalog,
}: {
  section: Editable
  catalog: Catalog
}) {
  const rows = catalog[rowsOf[section]]
  const info = sections[section]
  const workerNeeded = section === "machines" && !catalog.workers.length
  const providerNeeded = section === "environments" && !catalog.providers.length
  return (
    <>
      <SectionHead
        title={
          section === "repositories"
            ? "Repositories"
            : section === "machines"
              ? "Machines"
              : "On demand"
        }
        hint={rows.length}
        actions={
          <>
            {section === "machines" && <ConnectWorker />}
            {!workerNeeded && !providerNeeded && (
              <Link
                className={buttonVariants({ size: "sm" })}
                to={`/sandboxes/${section}/new`}
              >
                <PlusIcon /> {info.create}
              </Link>
            )}
          </>
        }
      />
      {workerNeeded && (
        <p className={quiet}>
          Connect a sandbox worker first, then add the machine it runs on.
        </p>
      )}
      {providerNeeded && (
        <p className={quiet}>
          <Link className={link} to="/sandboxes/machines">
            Add a machine
          </Link>{" "}
          first.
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
                    {section === "environments" ? (
                      <Link
                        className="font-medium hover:underline"
                        to="/sandboxes/environments/$id"
                        params={{ id: row.id }}
                      >
                        {catalogLabel(row)}
                      </Link>
                    ) : (
                      <span className="font-medium">{catalogLabel(row)}</span>
                    )}
                    {section !== "repositories" && (
                      <Status row={row} section={section} catalog={catalog} />
                    )}
                    {legacy && (
                      <Pill tone="neutral" dot={false}>
                        Direct connection
                      </Pill>
                    )}
                  </div>
                  <EntryDetail section={section} row={row} catalog={catalog} />
                </div>
                {section === "environments" && (
                  <WorkerLink id={row.id}>Agent access</WorkerLink>
                )}
                <Link
                  className={buttonVariants({ size: "sm", variant: "outline" })}
                  to={`/sandboxes/${section}/$id/edit`}
                  params={{ id: row.id }}
                  aria-label={`${legacy ? "Link provider to" : "Edit"} ${catalogLabel(row)}`}
                >
                  {legacy ? "Link provider" : "Edit"}
                </Link>
              </li>
            )
          })}
        </ul>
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
  const { word, tone }: Standing =
    section === "environments"
      ? workerStanding(row, catalog)
      : row.properties.enabled
        ? { word: "Enabled", tone: "ok" }
        : { word: "Paused", tone: "neutral" }
  return <Pill tone={tone}>{word}</Pill>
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
  if (section === "repositories") return <RepositorySummary row={row} />
  if (section === "machines") {
    const workers = workerIds(row)
    return (
      <>
        <p className={quiet}>{runtimeName(row)}</p>
        <ul className="space-y-1">
          {workers.map((id) => {
            const worker = catalog.workers.find((w) => w.id === id)
            const env = catalog.environments.find((e) => e.id === id)
            return (
              <li key={id} className={quiet}>
                {worker ? (
                  <WorkerLink id={id}>{worker.label}</WorkerLink>
                ) : (
                  "Missing worker"
                )}
                {env ? (
                  <>
                    {" "}
                    · {catalogLabel(env)}
                    {!env.properties.environmentProvider
                      ? " (direct connection)"
                      : refId(env.properties.environmentProvider) !== row.id
                        ? " (linked to another provider)"
                        : ""}
                  </>
                ) : (
                  worker && " · Unassigned"
                )}
              </li>
            )
          })}
        </ul>
      </>
    )
  }
  const provider = catalog.providers.find(
    (p) => p.id === refId(row.properties.environmentProvider)
  )
  const worker = catalog.workers.find((w) => w.id === row.id)
  // A direct environment can still use a worker listed by a provider.
  // Only name its runtime if the worker has one unambiguous declaration.
  const memberships = catalog.providers.filter((p) =>
    workerIds(p).includes(row.id)
  )
  const declared =
    row.properties.runtime || row.properties.environmentProvider
      ? row
      : memberships.length === 1
        ? memberships[0]
        : undefined
  return (
    <>
      <p className={quiet}>
        {provider && <>{catalogLabel(provider)} · </>}
        {declared && <>{runtimeName(declared)} · </>}
        {worker?.label ?? "Missing worker"}
      </p>
      <RepositorySummary row={row} />
      {!!row.properties.environmentProvider &&
        checkoutMismatch(row, worker) && (
          <p className="text-[13px] text-warning">
            The worker checkout differs from this environment. Check the
            repository, branch and folder.
          </p>
        )}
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
    properties.repository = field("repository")
    if (!properties.repository)
      throw new Error(
        "Enter a GitHub.com repository URL without credentials, query parameters or fragments."
      )
    properties.base = field("base")
    properties.directory = repositoryDirectory(form)
    for (const key of ["setup", "instructions", "check"])
      properties[key] = field(key) || absent
  } else {
    properties.enabled = form.has("enabled")
    if (section === "machines") {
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
      if (
        properties.enabled &&
        catalog.workers.some(
          (worker) =>
            connections.includes(worker.id) &&
            (worker.invalidCheckout ||
              (worker.checkout &&
                checkoutRuntime(worker) !== properties.runtime))
        )
      )
        throw new Error("Choose a runtime that matches every selected worker.")
    } else {
      const provider = catalog.providers.find(
        (p) => p.id === field("environmentProvider")
      )
      const worker = row?.id ?? field("worker")
      const connection = catalog.workers.find((w) => w.id === worker)
      if (!provider || !workerIds(provider).includes(worker) || !connection)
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
      properties.environmentProvider = `${kinds.machines}/${provider.id}`
      properties.runtime = provider.properties.runtime
      properties.lifecycle = "ondemand"
      properties.codeRepository = repo
        ? `${kinds.repositories}/${repo.id}`
        : absent
      for (const key of ["repository", "base", "directory"])
        properties[key] = repo?.properties[key] ?? absent
      properties.githubAccount = (repo && field("githubAccount")) || absent
      if (properties.enabled && checkoutMismatch({ properties }, connection))
        throw new Error(
          "The worker checkout differs from this environment. Check the runtime, repository, branch and folder."
        )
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
  provider,
  ...initial
}: EditorProps & { section: Editable; provider?: string }) {
  // Pin the version and choices shown at load across live catalog updates.
  const [{ row, catalog }] = useState(initial)
  const client = useQueryClient()
  const navigate = useNavigate()
  const close = () => void navigate({ to: sections[section].to, replace: true })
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
    },
    onError: (error) => {
      if (error instanceof ApiError && error.code === "conflict")
        void client.invalidateQueries({ queryKey: ["records"] })
    },
  })
  return (
    <form
      className="mt-6 grid max-w-2xl min-w-0 gap-5 text-sm [&_select]:max-w-full"
      onSubmit={(event) => {
        event.preventDefault()
        if (save.isPending) return
        const form = new FormData(event.currentTarget)
        // Keep an accidentally pasted credential out of the mutation cache.
        if (section === "repositories") {
          const url = form.get("repository")
          form.set("repository", typeof url === "string" ? githubSlug(url) : "")
        }
        save.mutate(form, { onSuccess: close })
      }}
    >
      <fieldset className="min-w-0 space-y-5" disabled={save.isPending}>
        <Field label="Name">
          <Input
            required
            maxLength={160}
            name="label"
            defaultValue={catalogText(row, "label")}
          />
        </Field>
        {section === "repositories" ? (
          <RepositoryFields row={row} />
        ) : section === "machines" ? (
          <ProviderFields row={row} catalog={catalog} />
        ) : (
          <EnvironmentFields row={row} catalog={catalog} provider={provider} />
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
            {section === "machines"
              ? "Pausing this machine blocks new work in linked environments. Direct connections keep working."
              : section === "repositories"
                ? "If you change the checkout, review each environment that uses it before starting new work."
                : !row.properties.environmentProvider
                  ? "Linking is permanent. It replaces server-managed publishing rules and can interrupt existing chats. Choose the matching checkout and review agent access before saving."
                  : "Changes can interrupt existing chats. Check agent access before starting new work."}
          </Callout>
        )}
      </fieldset>
      {save.error && (
        <Callout tone="bad">
          {save.error instanceof ApiError && save.error.code === "conflict"
            ? "Someone changed these settings. Reload this page to review the latest version."
            : save.error.message}
        </Callout>
      )}
      <div className="flex flex-wrap justify-end gap-2 border-t pt-4">
        <Button
          type="button"
          variant="outline"
          disabled={save.isPending}
          onClick={close}
        >
          Cancel
        </Button>
        <Button type="submit" disabled={save.isPending}>
          {save.isPending
            ? "Saving…"
            : section === "environments" &&
                row &&
                !row.properties.environmentProvider
              ? "Link provider"
              : "Save"}
        </Button>
      </div>
    </form>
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
      <div className="space-y-1">
        <Field label="Git repository URL">
          <Input
            name="repository"
            inputMode="url"
            required
            placeholder="https://github.com/owner/repository.git"
            spellCheck={false}
            autoCapitalize="none"
            autoComplete="off"
            aria-describedby="repository-help"
            defaultValue={githubCloneUrl(catalogText(row, "repository"))}
          />
        </Field>
        <p className={quiet} id="repository-help">
          Paste an HTTPS or SSH URL from GitHub.com. For a private repository,
          choose an SSH key or a token on the page of each environment that uses
          it.
        </p>
      </div>
      <Field label="Base branch">
        <Input
          name="base"
          required
          autoCapitalize="none"
          spellCheck={false}
          defaultValue={catalogText(row, "base") || "main"}
        />
      </Field>
      <RepositoryScope directory={catalogText(row, "directory")} />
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
              defaultValue={catalogText(row, name)}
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
          defaultValue={catalogText(row, "runtime") || "docker"}
        >
          <option value="docker">Docker</option>
          <option value="agentsubstrate">Agent Substrate</option>
        </select>
      </Field>
      <fieldset className="min-w-0">
        <legend className="mb-1 font-medium">Worker connections</legend>
        <p className={quiet}>
          Choose workers already running this runtime. Each serves one
          environment. Agents need explicit grants on each worker.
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
                {worker.checkout && (
                  <span className={quiet}>
                    {checkoutRuntime(worker) === "docker"
                      ? "Requires Docker"
                      : checkoutRuntime(worker) === "agentsubstrate"
                        ? "Requires Agent Substrate"
                        : "Unknown runtime"}
                  </span>
                )}
                {owner && (
                  <span className={quiet}>Used by {catalogLabel(owner)}</span>
                )}
              </label>
            )
          })}
        </div>
      </fieldset>
    </>
  )
}

function EnvironmentFields({
  row,
  catalog,
  provider: preferred,
}: EditorProps & { provider?: string }) {
  const initialProvider =
    refId(row?.properties.environmentProvider) ?? preferred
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
    !!row &&
    (!initialProvider ||
      (!!row.properties.repository &&
        !catalog.repositories.some(
          (r) => r.id === initialRepo && sameCheckout(row, r)
        )))
  const [repoId, setRepoId] = useState(
    needsChoice ? "" : (initialRepo ?? "@none")
  )
  const repo = catalog.repositories.find((r) => r.id === repoId)
  return (
    <>
      <Field label="Machine">
        <select
          required
          className={select}
          name="environmentProvider"
          value={providerId}
          onChange={(event) => setProviderId(event.target.value)}
        >
          <option value="">Choose a machine</option>
          {catalog.providers
            .filter((p) => !isMachine(p))
            .map((p) => (
              <option
                key={p.id}
                value={p.id}
                disabled={!!row && !workerIds(p).includes(row.id)}
              >
                {catalogLabel(p)} · {runtimeName(p)}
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
          This machine is paused. Turn off Enabled to save a paused environment.
        </Callout>
      )}
      {row && !catalog.providers.some((p) => workerIds(p).includes(row.id)) && (
        <Callout tone="warn">
          Add this worker to an{" "}
          <Link className={link} to="/sandboxes/machines">
            machine
          </Link>{" "}
          before saving.
        </Callout>
      )}
      {provider && !workers.length && (
        <Callout tone="warn">
          Each worker serves one environment. This machine has no free worker.{" "}
          <Link className={link} to="/sandboxes/machines">
            Check its connections
          </Link>
        </Callout>
      )}
      <p className={quiet}>
        The worker must match the machine and checkout. Worktree workers fetch
        the selected branch when a thread opens its workspace. Grant agents
        access after saving.
      </p>
      {row?.properties.checkoutBinding ? (
        <Callout tone="warn">
          Before changing the machine or checkout, remove the key or token under{" "}
          <Link
            to="/sandboxes/environments/$id"
            params={{ id: row.id }}
            className={link}
          >
            Private repository access
          </Link>
          .
        </Callout>
      ) : null}
      {needsChoice && row && !!row.properties.repository && (
        <Callout tone="warn">
          Current checkout is {catalogScope(row)}. Select a matching repository
          to keep it, or choose No repository to remove it.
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
              {catalogLabel(r)} · {catalogScope(r)}
            </option>
          ))}
        </select>
      </Field>
      {repo && (
        <p className={quiet + " [overflow-wrap:anywhere]"}>
          {catalogScope(repo)}
        </p>
      )}
      {!catalog.repositories.length && (
        <Link className={link} to="/sandboxes/repositories/new">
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
              ? catalogText(row, "githubAccount")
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

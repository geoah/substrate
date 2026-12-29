import { Link } from "@tanstack/react-router"
import { useState } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

import { RepositoryScope } from "@/components/agent/repository-scope"
import { SectionHead } from "@/components/identity/section-head"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { agentName } from "@/lib/agent-chat"
import {
  CHAT_AUTONOMY_REVISION,
  SANDBOX_CATALOG_REVISION,
  CHAT_SESSION_CONFIG_REVISION,
} from "@/lib/api/agents"
import {
  ACCOUNT_CONFIG_TRAIT,
  traitRecordsQueryOptions,
} from "@/lib/api/bundles"
import { walkPages } from "@/lib/api/compacted"
import { discoveryQueryOptions, hasFeature } from "@/lib/api/discovery"
import { kindsQueryOptions } from "@/lib/api/kinds"
import {
  createRecord,
  fetchRecordsPage,
  patchRecord,
  recordsQueryOptions,
} from "@/lib/api/records"
import { deleteRecord } from "@/lib/api/sync"
import type { SubstrateRecord } from "@/lib/api/types"
import {
  AGENT_KIND,
  GRANT_KIND,
  MCP_SERVER_KIND,
  CORE_AUTHORITY,
  LLM_PACKAGE_NAME,
} from "@/lib/core-kinds"
import {
  evaluateMCPToolAllowed,
  type MCPServerDetails,
} from "@/lib/mcp-providers"
import { sandboxAction } from "@/lib/sandbox"
import {
  githubCloneUrl,
  githubSlug,
  repositoryDirectory,
} from "@/lib/sandbox-catalog"
import { accountViewsOf } from "@/lib/sync"
import { refId } from "@/lib/tools"

const pkg = { authority: CORE_AUTHORITY, package: LLM_PACKAGE_NAME }
const automatable = new Set([
  "run_script",
  "workspace_open",
  "workspace_check",
  "workspace_exec",
])

export function ConnectionAccess({
  server,
  record,
}: {
  server: MCPServerDetails
  record: SubstrateRecord
}) {
  const discovery = useQuery(discoveryQueryOptions)
  if (!hasFeature(discovery.data, "agents", CHAT_AUTONOMY_REVISION)) return null
  const sessionConfigSupported = hasFeature(
    discovery.data,
    "agents",
    CHAT_SESSION_CONFIG_REVISION
  )
  return server.preset === "sandbox" ? (
    <EnvironmentSettings
      key={server.id + "/" + server.grantBinding}
      server={server}
      sessionConfigSupported={sessionConfigSupported}
    />
  ) : (
    <AccountAccess
      key={server.id + "/" + server.grantBinding}
      server={server}
      record={record}
    />
  )
}

function AccountAccess({
  server,
  record,
}: {
  server: MCPServerDetails
  record: SubstrateRecord
}) {
  const client = useQueryClient()
  const managed = record.properties.requireGrant === true
  const enable = useMutation({
    mutationFn: () =>
      patchRecord(CORE_AUTHORITY, LLM_PACKAGE_NAME, "mcpserver", server.id, {
        properties: { requireGrant: true },
        ifVersion: record.version,
      }),
    onSuccess: () =>
      client.invalidateQueries({
        queryKey: [
          "record",
          CORE_AUTHORITY,
          LLM_PACKAGE_NAME,
          "mcpserver",
          server.id,
        ],
      }),
  })
  return (
    <section aria-labelledby="account-access">
      <SectionHead
        id="account-access"
        title="Agent access"
        actions={
          !managed && (
            <Button
              size="sm"
              variant="outline"
              disabled={enable.isPending}
              onClick={() => enable.mutate()}
            >
              Require grants
            </Button>
          )
        }
      />
      <p className="max-w-prose text-[13px] text-muted-foreground">
        {managed
          ? "Choose which tools each agent can use with this account. Credentials stay on the server. The agent and connection must also allow the tool."
          : "Eligible agents can currently use this connection. Requiring grants blocks access for all agents until you grant specific tools."}
      </p>
      {enable.error && <p role="alert">{enable.error.message}</p>}
      {managed && <AgentGrants server={server} />}
    </section>
  )
}

function EnvironmentSettings({
  server,
  sessionConfigSupported,
}: {
  server: MCPServerDetails
  sessionConfigSupported: boolean
}) {
  const client = useQueryClient()
  const discovery = useQuery(discoveryQueryOptions)
  const catalog = hasFeature(discovery.data, "agents", SANDBOX_CATALOG_REVISION)
  const environments = useQuery(
    recordsQueryOptions({
      ...pkg,
      name: "environment",
      filter: { ids: [server.id] },
    })
  )
  const environment = environments.data?.records[0]
  const enabled = environment?.properties.enabled === true
  const save = useMutation({
    mutationFn: () =>
      environment
        ? patchRecord(
            CORE_AUTHORITY,
            LLM_PACKAGE_NAME,
            "environment",
            server.id,
            {
              properties: { enabled: !enabled },
              ifVersion: environment.version,
            }
          )
        : createRecord(CORE_AUTHORITY, LLM_PACKAGE_NAME, "environment", {
            id: server.id,
            properties: {
              label: server.label || server.id,
              provider: server.id,
              lifecycle: "ondemand",
              enabled: true,
            },
          }),
    onSuccess: async () => {
      // Registration writes the binding on the connection in the same transaction.
      if (!environment)
        await client.invalidateQueries({
          queryKey: [
            "record",
            CORE_AUTHORITY,
            LLM_PACKAGE_NAME,
            "mcpserver",
            server.id,
          ],
        })
      await client.invalidateQueries({ queryKey: ["records"] })
    },
  })
  return (
    <section aria-labelledby="environment-access">
      <SectionHead
        id="environment-access"
        title="On-demand environment"
        hint={environment ? (enabled ? "Enabled" : "Paused") : undefined}
        actions={
          environments.isSuccess &&
          (!catalog || environment) && (
            <Button
              size="sm"
              variant="outline"
              disabled={save.isPending}
              onClick={() => save.mutate()}
            >
              {environment
                ? enabled
                  ? "Pause environment"
                  : "Enable environment"
                : "Register environment"}
            </Button>
          )
        }
      />
      {environments.isError || save.error ? (
        <p role="alert">{(save.error ?? environments.error)?.message}</p>
      ) : null}
      {server.discoveredTools.some(
        (tool) => tool.name === "workspace_source"
      ) && (
        <p className="max-w-prose text-[13px] text-muted-foreground">
          Repository image access requires registration. Both search and scripts
          can read the entire repository, including files outside a draft. Each
          script needs your approval.
        </p>
      )}
      {catalog && (
        <p className="mt-2 text-[13px]">
          {environment ? (
            <Link
              to="/sandboxes/environments/$id"
              params={{ id: environment.id }}
              className="font-medium text-primary-text hover:underline"
            >
              Open environment
            </Link>
          ) : (
            <Link
              to="/sandboxes/environments"
              className="font-medium text-primary-text hover:underline"
            >
              Create an environment
            </Link>
          )}
        </p>
      )}
      {environment ? (
        <>
          <p className="text-[13px] text-muted-foreground">
            Choose what each agent can do here. These permissions apply across
            its chats. Connection restrictions still apply.
          </p>
          <AgentGrants server={server} />
          {sessionConfigSupported && !catalog && (
            <EnvironmentRepositorySettings
              key={environment.id}
              server={server}
              environment={environment}
            />
          )}
        </>
      ) : (
        !catalog && (
          <p className="max-w-prose text-[13px] text-muted-foreground">
            Registration immediately limits this worker to the agents and tools
            you grant here. All agents lose access until you add a grant.
          </p>
        )
      )}
    </section>
  )
}

function EnvironmentRepositorySettings({
  server,
  environment,
}: {
  server: MCPServerDetails
  environment: SubstrateRecord
}) {
  const client = useQueryClient()
  const accounts = useQuery(traitRecordsQueryOptions(ACCOUNT_CONFIG_TRAIT))
  const kinds = useQuery(kindsQueryOptions)
  const initialRepo =
    typeof environment.properties.repository === "string"
      ? environment.properties.repository
      : ""
  const initialUrl = githubCloneUrl(initialRepo) || initialRepo
  const initialBase =
    typeof environment.properties.base === "string"
      ? environment.properties.base
      : ""
  const initialDir =
    typeof environment.properties.directory === "string"
      ? environment.properties.directory
      : ""
  const initialRuntime =
    typeof environment.properties.runtime === "string"
      ? environment.properties.runtime
      : ""
  const initialGithubAccount =
    typeof environment.properties.githubAccount === "string"
      ? environment.properties.githubAccount
      : ""

  const [syncedVersion, setSyncedVersion] = useState(environment.version)
  const [repository, setRepository] = useState(initialUrl)
  const [base, setBase] = useState(initialBase)
  const [runtime, setRuntime] = useState(initialRuntime)
  const [githubAccount, setGithubAccount] = useState(initialGithubAccount)

  if (syncedVersion !== environment.version) {
    setSyncedVersion(environment.version)
    setRepository(initialUrl)
    setBase(initialBase)
    setRuntime(initialRuntime)
    setGithubAccount(initialGithubAccount)
  }

  const accountViews = accountViewsOf(
    accounts.data?.records ?? [],
    kinds.data ?? []
  )
  const hasSavedAccount =
    !githubAccount || accountViews.some((v) => v.record.id === githubAccount)

  const save = useMutation({
    mutationFn: async (form: FormData) => {
      const slug = githubSlug(repository)
      if (repository && !slug) {
        throw new Error(
          "Enter a GitHub repository URL such as https://github.com/owner/repo.git."
        )
      }
      return patchRecord(
        CORE_AUTHORITY,
        LLM_PACKAGE_NAME,
        "environment",
        server.id,
        {
          properties: {
            repository: slug || null,
            base: base.trim() || null,
            directory: slug ? repositoryDirectory(form, true) || null : null,
            runtime: runtime || null,
            githubAccount: githubAccount || null,
          },
          ifVersion: environment.version,
        }
      )
    },
    onSuccess: () => client.invalidateQueries({ queryKey: ["records"] }),
  })

  return (
    <div className="mt-6 border-t pt-4">
      <h3 className="text-sm font-medium">Repository & GitHub publishing</h3>
      <p className="mt-1 max-w-prose text-[13px] text-muted-foreground">
        Bind a repository and GitHub account so this environment can publish
        pull requests and read CI status independently of other repositories.
      </p>
      <form
        className="mt-3 max-w-md space-y-3"
        onSubmit={(event) => {
          event.preventDefault()
          save.mutate(new FormData(event.currentTarget))
        }}
      >
        <label className="block space-y-1 text-sm">
          <span>Git repository URL</span>
          <Input
            placeholder="https://github.com/owner/repo.git"
            inputMode="url"
            autoCapitalize="none"
            spellCheck={false}
            value={repository}
            onChange={(event) => setRepository(event.target.value)}
          />
        </label>
        <label className="block space-y-1 text-sm">
          <span>Base branch</span>
          <Input
            aria-label="Base branch"
            placeholder="main"
            value={base}
            onChange={(event) => setBase(event.target.value)}
          />
        </label>
        <RepositoryScope
          key={environment.version}
          directory={initialDir}
          allowUnset
        />
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label className="block space-y-1 text-sm">
            <span>Runtime</span>
            <select
              aria-label="Runtime"
              className="w-full rounded-md border bg-background px-2 py-1.5 text-base sm:text-sm"
              value={runtime}
              onChange={(event) => setRuntime(event.target.value)}
            >
              <option value="">Not specified</option>
              <option value="docker">Docker</option>
              <option value="agentsubstrate">Agent Substrate</option>
            </select>
          </label>
          <label className="block space-y-1 text-sm">
            <span>GitHub account</span>
            <select
              aria-label="GitHub account"
              className="w-full rounded-md border bg-background px-2 py-1.5 text-base sm:text-sm"
              value={githubAccount}
              onChange={(event) => setGithubAccount(event.target.value)}
            >
              <option value="">None</option>
              {!hasSavedAccount && (
                <option value={githubAccount}>{githubAccount}</option>
              )}
              {accountViews.map((v) => (
                <option key={v.record.id} value={v.record.id}>
                  {v.provider ? `${v.label} (${v.provider})` : v.label}
                </option>
              ))}
            </select>
          </label>
        </div>
        {save.error && (
          <p role="alert" className="[overflow-wrap:anywhere]">
            {save.error.message}
          </p>
        )}
        {save.isSuccess && (
          <p role="status" className="text-[13px] text-muted-foreground">
            Repository settings saved.
          </p>
        )}
        <Button size="sm" type="submit" disabled={save.isPending}>
          Save repository settings
        </Button>
      </form>
    </div>
  )
}

// A grant beyond the first page must still be editable and revocable.
function accessRows(kind: string, worker?: string) {
  return {
    queryKey: ["records", [kind], "connection-access", worker],
    queryFn: async ({ signal }: { signal: AbortSignal }) => {
      const { pages } = await walkPages(
        `connection access ${kind} ${worker ?? ""}`,
        (after: string | undefined) =>
          fetchRecordsPage(
            {
              kinds: [kind],
              first: 500,
              after,
              ...(worker
                ? {
                    filter: {
                      referencing: {
                        property: "provider",
                        ref: `${MCP_SERVER_KIND}/${worker}`,
                      },
                    },
                  }
                : { orderBy: "createdAt:desc" }),
            },
            signal
          ),
        (page) => page.cursor || undefined
      )
      return pages
        .flatMap((page) => page.records)
        .filter((row) => !row.deletedAt)
    },
  }
}

export function AgentGrants({ server }: { server: MCPServerDetails }) {
  const agents = useQuery(accessRows(AGENT_KIND))
  const grants = useQuery(accessRows(GRANT_KIND, server.id))
  const [agent, setAgent] = useState("")
  if (agents.error || grants.error)
    return (
      <p role="alert">
        Couldn’t load agent permissions. Reload this page to try again.
      </p>
    )
  if (!agents.data || !grants.data)
    return (
      <p className="mt-3 text-sm text-muted-foreground">
        Loading agent permissions…
      </p>
    )
  const sandbox = server.preset === "sandbox"
  const granted = new Set<string>()
  const stale = new Set<string>()
  for (const g of grants.data) {
    const id = refId(g.properties.agent)
    if (!id) continue
    if (server.grantBinding && g.properties.binding === server.grantBinding)
      granted.add(id)
    else stale.add(id)
  }
  const names = agents.data.map((a) => agentName(a.id))
  const grant = grants.data.find((g) => refId(g.properties.agent) === agent)
  return (
    <div className="mt-3 space-y-3">
      {sandbox && (
        <p className="text-[13px] [overflow-wrap:anywhere] text-muted-foreground">
          {granted.size
            ? "Access granted to " + [...granted].map(agentName).join(", ")
            : stale.size
              ? "No active grants."
              : "No agents have access yet."}
        </p>
      )}
      {stale.size > 0 && (
        <p
          role="status"
          className="max-w-prose text-[13px] [overflow-wrap:anywhere]"
        >
          The connection changed. Access is blocked for{" "}
          {[...stale].map(agentName).join(", ")}. Select an agent to review and
          renew access.
        </p>
      )}
      <label className="flex flex-wrap items-center gap-2 text-sm">
        Agent
        <select
          aria-label="Agent for connection"
          className="max-w-full rounded-md border bg-background px-2 py-1.5 text-base sm:text-sm"
          value={agent}
          onChange={(event) => setAgent(event.target.value)}
        >
          <option value="">Choose an agent</option>
          {agents.data.map((a) => (
            <option key={a.id} value={a.id}>
              {agentName(a.id)}
              {granted.has(a.id)
                ? " (granted)"
                : stale.has(a.id)
                  ? " (review needed)"
                  : ""}
              {(!sandbox ||
                names.indexOf(agentName(a.id)) !==
                  names.lastIndexOf(agentName(a.id))) &&
                ` · ${a.id}`}
            </option>
          ))}
        </select>
      </label>
      {agent && (
        <GrantForm
          key={`${agent}/${grant?.id}/${grant?.version}`}
          server={server}
          agent={agent}
          grant={grant}
        />
      )}
    </div>
  )
}

function toolNames(value: unknown): string[] {
  return Array.isArray(value)
    ? value.filter((x): x is string => typeof x === "string")
    : []
}

function GrantForm({
  server,
  agent,
  grant,
}: {
  server: MCPServerDetails
  agent: string
  grant?: SubstrateRecord
}) {
  const client = useQueryClient()
  const [tools, setTools] = useState(() => toolNames(grant?.properties.tools))
  const [automatic, setAutomatic] = useState(() =>
    toolNames(grant?.properties.automatic)
  )
  const names = [
    ...new Set([
      ...server.discoveredTools.map((t) => t.name),
      ...toolNames(grant?.properties.tools),
    ]),
  ].sort()
  // Keep optional desktop controls together after ordinary sandbox actions.
  if (server.preset === "sandbox")
    names.sort(
      (a, b) =>
        Number(a.startsWith("desktop_")) - Number(b.startsWith("desktop_"))
    )
  const save = useMutation({
    mutationFn: async (revoke: boolean) => {
      if (grant && revoke) {
        await deleteRecord(grant)
        return
      }
      const properties = { tools, automatic, binding: server.grantBinding }
      if (grant)
        await patchRecord(CORE_AUTHORITY, LLM_PACKAGE_NAME, "grant", grant.id, {
          properties,
          ifVersion: grant.version,
        })
      else
        await createRecord(CORE_AUTHORITY, LLM_PACKAGE_NAME, "grant", {
          properties: { ...properties, agent, provider: server.id },
        })
    },
    onSuccess: () => client.invalidateQueries({ queryKey: ["records"] }),
  })
  function toggle(list: string[], name: string, checked: boolean) {
    return checked ? [...list, name] : list.filter((x) => x !== name)
  }
  return (
    <fieldset disabled={save.isPending} className="space-y-2">
      <legend className="mb-1 text-sm font-medium">Allowed tools</legend>
      <p className="text-[13px] [overflow-wrap:anywhere] text-muted-foreground">
        {server.grantBinding
          ? server.preset === "sandbox"
            ? server.label
            : server.url
          : "Refresh the connection before granting access."}
      </p>
      {server.preset === "sandbox" && (
        <p className="max-w-prose text-[13px] text-muted-foreground">
          Choose Allow in Auto to skip the approval step for that action in Auto
          chats. Publishing and discarding changes always need review. An empty
          draft closes without it if opening one is allowed in Auto.
        </p>
      )}
      <div className="divide-y">
        {names.map((name) => {
          const tool = server.discoveredTools.find(
            (entry) => entry.name === name
          )
          const words =
            server.preset === "sandbox"
              ? (tool?.title ?? sandboxAction(name))
              : undefined
          const blocked =
            server.preset === "sandbox" &&
            (!tool ||
              !evaluateMCPToolAllowed(server.policy, tool, server.preset)
                .allowed)
          return (
            <div
              key={name}
              className="flex flex-wrap items-center justify-between gap-2 py-2 text-[13px]"
            >
              <label className="flex min-w-0 items-center gap-2">
                <input
                  type="checkbox"
                  checked={tools.includes(name)}
                  disabled={blocked && !tools.includes(name)}
                  onChange={(event) => {
                    setTools(toggle(tools, name, event.target.checked))
                    if (!event.target.checked)
                      setAutomatic(toggle(automatic, name, false))
                  }}
                />
                {words ? (
                  <span className="min-w-0 [overflow-wrap:anywhere]">
                    {words}
                  </span>
                ) : (
                  <code className="[overflow-wrap:anywhere]">{name}</code>
                )}
              </label>
              {blocked && (
                <span className="text-muted-foreground">
                  {tool ? "Blocked by connection policy" : "No longer offered"}
                </span>
              )}
              {!blocked &&
                server.preset === "sandbox" &&
                automatable.has(name) &&
                tools.includes(name) && (
                  <label className="flex items-center gap-2">
                    <input
                      type="checkbox"
                      aria-label={`Allow in Auto – ${words ?? name}`}
                      checked={automatic.includes(name)}
                      onChange={(event) =>
                        setAutomatic(
                          toggle(automatic, name, event.target.checked)
                        )
                      }
                    />
                    Allow in Auto
                  </label>
                )}
            </div>
          )
        })}
      </div>
      {!names.length && (
        <p className="text-sm">Refresh the connection to discover tools.</p>
      )}
      {save.error && (
        <p role="alert">
          Couldn’t update permissions. Review the connection and try again.
        </p>
      )}
      <div className="flex gap-2">
        <Button
          size="sm"
          disabled={!tools.length || !server.grantBinding}
          onClick={() => save.mutate(false)}
        >
          {!grant
            ? "Grant access"
            : grant.properties.binding === server.grantBinding
              ? "Save grant"
              : "Renew access"}
        </Button>
        {grant && (
          <Button size="sm" variant="outline" onClick={() => save.mutate(true)}>
            Revoke access
          </Button>
        )}
      </div>
    </fieldset>
  )
}

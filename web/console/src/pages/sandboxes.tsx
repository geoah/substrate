import { useState } from "react"
import { useQuery } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { ChevronRightIcon, PlusIcon } from "lucide-react"

import { PageHeader } from "@/components/identity/page-header"
import { DocPage } from "@/components/identity/page-layout"
import { Pill, type PillTone } from "@/components/identity/pill"
import { SectionHead } from "@/components/identity/section-head"
import { Button, buttonVariants } from "@/components/ui/button"
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible"
import { Skeleton } from "@/components/ui/skeleton"
import { useLiveRecords } from "@/hooks/use-live-records"
import { agentName, threadSubject } from "@/lib/agent-chat"
import {
  CHAT_AUTONOMY_REVISION,
  environmentsQueryOptions,
} from "@/lib/api/agents"
import { approvalViewOf } from "@/lib/api/approvals"
import { discoveryQueryOptions, hasFeature } from "@/lib/api/discovery"
import { recordQueryOptions, recordsQueryOptions } from "@/lib/api/records"
import { readReference, type Page, type SubstrateRecord } from "@/lib/api/types"
import {
  APPROVAL_KIND,
  CORE_AUTHORITY,
  ENVIRONMENT_KIND,
  LLM_PACKAGE,
  LLM_PACKAGE_NAME,
  MCP_SERVER_KIND,
} from "@/lib/core-kinds"
import { tableDateTime, shortDateTime } from "@/lib/format"
import { mcpServerDetails, type MCPServerDetails } from "@/lib/mcp-providers"
import { sandboxAction } from "@/lib/sandbox"
import { refId } from "@/lib/tools"

const TASK = `${LLM_PACKAGE}/task`
const link = "text-[13px] font-medium text-primary-text hover:underline"
const quiet = "text-[13px] text-muted-foreground"
const list = "divide-y border-y text-sm [overflow-wrap:anywhere]"

function Retry({ what, retry }: { what: string; retry: () => void }) {
  return (
    <div role="alert" className="flex flex-wrap items-center gap-2 text-sm">
      Couldn’t load {what}.
      <Button size="sm" variant="outline" onClick={retry}>
        Try again
      </Button>
    </div>
  )
}

export function SandboxesPage() {
  const discovery = useQuery(discoveryQueryOptions)
  return (
    <DocPage>
      <PageHeader
        title="Sandboxes"
        stage="alpha"
        description="Agents can run code in isolation. Each chat has its own workspace."
      />
      {discovery.isPending ? (
        <Skeleton className="mt-6 h-16" />
      ) : discovery.isError ? (
        <Retry what="server features" retry={discovery.refetch} />
      ) : hasFeature(discovery.data, "agents", CHAT_AUTONOMY_REVISION) ? (
        <SandboxOverview />
      ) : (
        <p className="mt-6 text-sm">
          This server doesn’t support sandbox activity yet.
        </p>
      )}
    </DocPage>
  )
}

function connectionStatus(
  server: MCPServerDetails,
  environment?: SubstrateRecord
): [string, PillTone, string] {
  if (!server.enabled || server.status === "disabled")
    return ["Paused", "neutral", "Resume the connection to allow new work."]
  if (environment && environment.properties.enabled !== true)
    return [
      "Paused",
      "neutral",
      "New work is paused. Saved results are still available.",
    ]
  if (server.status !== "connected")
    return [
      "Check connection",
      "bad",
      "Review the connection settings before running work.",
    ]
  if (!environment)
    return [
      "Not registered",
      "neutral",
      "Register this sandbox to manage access and record activity.",
    ]
  if (server.policy.mode !== "readwrite")
    return [
      "Read-only",
      "neutral",
      "Agents can inspect this sandbox. Running code is off.",
    ]
  return ["Enabled", "ok", "Starts on demand for agents you allow."]
}

function SandboxOverview() {
  const connections = useQuery(
    recordsQueryOptions({
      kinds: [MCP_SERVER_KIND],
      filter: { properties: { preset: { eq: "sandbox" } } },
      first: 100,
    })
  )
  const environments = useQuery(environmentsQueryOptions())
  const kinds = [APPROVAL_KIND, TASK, ENVIRONMENT_KIND, MCP_SERVER_KIND]
  useLiveRecords(
    kinds,
    kinds.map((kind) => ["records", [kind]])
  )
  const servers = connections.data?.records.map(mcpServerDetails) ?? []
  const names = new Map(servers.map((s) => [s.id, s.label]))
  return (
    <>
      <Requests names={names} />
      <section aria-labelledby="sandbox-connections">
        <SectionHead
          id="sandbox-connections"
          title="Connections"
          actions={
            <Link
              className={buttonVariants({ variant: "outline", size: "sm" })}
              to="/providers/mcp/new"
              search={{ preset: "sandbox" }}
            >
              <PlusIcon /> Connect sandbox
            </Link>
          }
        />
        {connections.isError || environments.isError ? (
          <Retry
            what="connections"
            retry={() => {
              void connections.refetch()
              void environments.refetch()
            }}
          />
        ) : !connections.data || !environments.data ? (
          <Skeleton className="h-16" />
        ) : servers.length === 0 ? (
          <p className={quiet}>
            Connect a sandbox to let agents run code on a separate machine. You
            choose who can use it.
          </p>
        ) : (
          <ul className={list}>
            {servers.map((server) => {
              const env = environments.data.records.find(
                (r) => r.id === server.id
              )
              const [status, tone, description] = connectionStatus(server, env)
              const repo =
                typeof env?.properties.repository === "string"
                  ? env.properties.repository
                  : ""
              const base =
                typeof env?.properties.base === "string"
                  ? env.properties.base
                  : ""
              const dir =
                typeof env?.properties.directory === "string"
                  ? env.properties.directory
                  : ""
              const runtime =
                env?.properties.runtime === "docker"
                  ? "Docker"
                  : env?.properties.runtime === "agentsubstrate"
                    ? "Agent Substrate"
                    : ""
              return (
                <li
                  key={server.id}
                  className="flex flex-wrap items-center justify-between gap-2 py-3"
                >
                  <div className="min-w-0 flex-1 basis-48">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-medium">{server.label}</span>
                      <Pill tone={tone}>{status}</Pill>
                      {runtime && <Pill tone="neutral">{runtime}</Pill>}
                      {repo && (
                        <Pill tone="neutral">
                          {base ? `${repo}@${base}` : repo}
                          {dir && dir !== "." ? ` · ${dir}` : ""}
                        </Pill>
                      )}
                    </div>
                    <p className={quiet}>{description}</p>
                  </div>
                  <Link
                    className={link}
                    to="/providers/mcp/$id"
                    params={{ id: server.id }}
                    aria-label={`Manage ${server.label}`}
                  >
                    Manage
                  </Link>
                </li>
              )
            })}
          </ul>
        )}
      </section>
      <RecentWork names={names} />
    </>
  )
}

function ChatLink({
  thread,
  review = false,
}: {
  thread?: string
  review?: boolean
}) {
  if (!thread) return null
  return (
    <Link className={link} to="/agents" search={{ thread }}>
      {review ? "Review in chat" : "Open chat"}
    </Link>
  )
}

function Requests({ names }: { names: Map<string, string> }) {
  const query = useQuery(
    recordsQueryOptions({
      kinds: [APPROVAL_KIND],
      first: 100,
      orderBy: "updatedAt:desc",
      filter: {
        properties: {
          mcp: { exists: true },
          state: { in: ["pending", "approved", "running"] },
        },
      },
    })
  )
  if (query.isError)
    return <Retry what="sandbox requests" retry={query.refetch} />
  if (!query.data) return <Skeleton className="mt-6 h-12" />
  const requests = query.data.records.flatMap((r) => {
    const view = approvalViewOf(r)
    if (!view.mcp?.sandbox || view.mcp.tool.startsWith("desktop_")) return []
    const name = names.get(refId(view.mcp.server) ?? "")
    const pending = view.state === "pending"
    return (
      <li
        key={r.id}
        className="flex flex-wrap items-center justify-between gap-2 py-3"
      >
        <div className="min-w-0 flex-1 basis-48">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-medium">
              {sandboxAction(view.mcp.tool) ?? "Use a sandbox"}
            </span>
            <Pill tone={pending ? "warn" : "neutral"}>
              {pending
                ? "Needs approval"
                : view.state === "running"
                  ? "Running"
                  : "Approved"}
            </Pill>
          </div>
          <p className={quiet}>
            {[agentName(view.agent), name, tableDateTime(r.updatedAt)]
              .filter(Boolean)
              .join(" · ")}
          </p>
        </div>
        <ChatLink thread={refId(r.properties.thread)} review={pending} />
      </li>
    )
  })
  if (!requests.length && !query.data.cursor) return null
  return (
    <section aria-labelledby="sandbox-requests">
      <SectionHead id="sandbox-requests" title="Current requests" />
      {requests.length > 0 && <ul className={list}>{requests}</ul>}
      {query.data.cursor && (
        <p className={quiet}>
          Only the latest 100 tool requests were checked. Older requests remain
          in their chats.
        </p>
      )}
    </section>
  )
}

function RecentWork({ names }: { names: Map<string, string> }) {
  const [first, setFirst] = useState(10)
  const query = useQuery(
    recordsQueryOptions({
      kinds: [TASK],
      first,
      orderBy: "updatedAt:desc",
      expand: ["workspace", "thread"],
      filter: { properties: { workspace: { exists: true } } },
    })
  )
  return (
    <section aria-labelledby="sandbox-work">
      <SectionHead
        id="sandbox-work"
        title="Recent work"
        hint="Latest update per task"
      />
      {query.isError ? (
        <Retry what="recent work" retry={query.refetch} />
      ) : !query.data ? (
        <Skeleton className="h-24" />
      ) : !query.data.records.length ? (
        <p className={quiet}>
          No work recorded yet. Activity appears here when a registered sandbox
          reports a result or saves progress.
        </p>
      ) : (
        <ul className={list}>
          {query.data.records.map((task) => (
            <WorkItem
              key={task.id}
              task={task}
              names={names}
              included={query.data.included}
            />
          ))}
        </ul>
      )}
      {query.data?.cursor && first === 100 && (
        <p className={quiet}>Showing the latest 100 tasks.</p>
      )}
      {query.data?.cursor && first < 100 && (
        <Button
          size="sm"
          variant="outline"
          className="mt-3"
          disabled={query.isFetching}
          onClick={() => setFirst(first + 10)}
        >
          Show older work
        </Button>
      )}
    </section>
  )
}

function taskStatus(phase: unknown): [string, PillTone] {
  switch (phase) {
    case "completed":
      return ["Completed", "ok"]
    case "checking":
      return ["Checking", "accent"]
    case "interrupted":
      return ["Interrupted", "warn"]
    case "failed":
    case "check failed":
      return ["Failed", "bad"]
    case "opened":
      return ["Opened", "neutral"]
    case "edited":
      return ["Changes saved", "neutral"]
    case "checked":
    case "verified":
      return ["Checks passed", "ok"]
    case "published":
      return ["Pull request opened", "ok"]
    case "closed":
      return ["Discarded", "neutral"]
    default:
      return ["Outcome unconfirmed", "warn"]
  }
}

function WorkItem({
  task,
  names,
  included,
}: {
  task: SubstrateRecord
  names: Map<string, string>
  included: Page["included"]
}) {
  const p = task.properties
  const workspace = included?.[readReference(p.workspace)?.path ?? ""]
  const name = names.get(refId(workspace?.properties.environment) ?? "")
  const thread = included?.[readReference(p.thread)?.path ?? ""]
  const script = p.operation === "run_script"
  const repoScript = p.operation === "workspace_run"
  const exec = p.operation === "workspace_exec"
  const title = script
    ? (threadSubject(thread) ?? "Run a script")
    : repoScript
      ? (threadSubject(thread) ?? "Run against repository")
      : exec
        ? (threadSubject(thread) ?? "Run a command")
        : typeof p.goal === "string" &&
            p.goal &&
            !p.goal.startsWith("workspace_")
          ? p.goal
          : "Work on files"
  const kindLabel = repoScript
    ? "Repository script"
    : script
      ? "Script"
      : exec
        ? "Workspace command"
        : "Working copy"
  const [label, tone] = taskStatus(p.phase)
  const agent = refId(p.agent)
  return (
    <li className="py-3">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
        <h3 className="line-clamp-2 min-w-0 flex-1 basis-48 font-medium">
          {title}
        </h3>
        <Pill tone={tone}>{label}</Pill>
      </div>
      <p className={quiet}>
        {[
          agent && agentName(agent),
          kindLabel,
          name,
          tableDateTime(task.updatedAt),
        ]
          .filter(Boolean)
          .join(" · ")}
      </p>
      {typeof p.completed === "string" && p.completed && (
        <p className="mt-1 line-clamp-2">{p.completed}</p>
      )}
      <Collapsible className="group/details mt-1">
        <div className="flex flex-wrap items-center gap-x-4">
          <ChatLink
            thread={refId(workspace?.properties.thread) ?? refId(p.thread)}
          />
          <CollapsibleTrigger className="inline-flex min-h-7 cursor-pointer items-center gap-1 text-[12.5px] text-muted-foreground hover:text-foreground">
            <ChevronRightIcon className="size-3.5 group-data-open/details:rotate-90" />
            Developer details
          </CollapsibleTrigger>
        </div>
        <CollapsibleContent>
          <WorkDetails task={task} />
        </CollapsibleContent>
      </Collapsible>
    </li>
  )
}

function WorkDetails({ task }: { task: SubstrateRecord }) {
  const p = task.properties
  const artifact = refId(p.result)
  const facts = [
    ["Task", task.id],
    ["Workspace", refId(p.workspace)],
    ["Agent", refId(p.agent)],
    ["Started with", p.operation],
    ["Thread", refId(p.thread)],
    ["Worker task", p.remoteId],
    ["Revision", p.revision],
    ["Phase", p.phase],
    [
      "Expires",
      typeof p.expiresAt === "string" ? shortDateTime(p.expiresAt) : undefined,
    ],
  ]
  return (
    <div className="mt-1 rounded-lg bg-panel p-3 text-[13px]">
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1">
        {facts.map(([key, value]) =>
          typeof value === "string" || typeof value === "number" ? (
            <div key={String(key)} className="contents">
              <dt className="text-muted-foreground">{String(key)}</dt>
              <dd>
                {key === "Expires" || key === "Revision" ? (
                  value
                ) : (
                  <code>{value}</code>
                )}
              </dd>
            </div>
          ) : null
        )}
      </dl>
      {artifact && <Receipt key={artifact} id={artifact} task={task.id} />}
    </div>
  )
}

function Receipt({ id, task }: { id: string; task: string }) {
  const query = useQuery(
    recordQueryOptions(CORE_AUTHORITY, LLM_PACKAGE_NAME, "artifact", id)
  )
  if (query.isPending) return <Skeleton className="mt-2 h-8" />
  if (query.isError)
    return <Retry what="the saved result" retry={query.refetch} />
  const p = query.data.properties
  if (refId(p.task) !== task) return <p>Saved result unavailable.</p>
  return (
    <div className="mt-3 space-y-1 border-t pt-2">
      <div className="font-medium">
        Last saved result
        {typeof p.exitCode === "number" && ` · Exit code ${p.exitCode}`}
      </div>
      {typeof p.operation === "string" && <code>{p.operation}</code>}
      {typeof p.output === "string" && p.output && (
        <pre className="max-h-64 overflow-auto whitespace-pre-wrap">
          {p.output}
        </pre>
      )}
      {p.truncated === true && (
        <p className={quiet}>Only part of the output was saved.</p>
      )}
    </div>
  )
}

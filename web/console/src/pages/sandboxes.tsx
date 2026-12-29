import { useState, type ComponentProps } from "react"
import { useNow } from "@/hooks/use-now"
import { useQueries, useQuery, useQueryClient } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { ChevronRightIcon, PlusIcon } from "lucide-react"

import { SandboxCatalogPage } from "./sandbox-catalog"
import { githubCloneUrl } from "@/lib/sandbox-catalog"
import { sandboxSections } from "@/lib/sandbox-sections"
import { ChatLink, OpenDrafts, Retry } from "@/components/agent/open-drafts"
import { ApprovalCard } from "@/components/agent/approval-card"
import { ApprovalReview } from "@/components/agent/approval-review"
import { ExternalLink } from "@/components/external-link"
import { PageHeader } from "@/components/identity/page-header"
import { DocPage } from "@/components/identity/page-layout"
import { Pill, type PillTone } from "@/components/identity/pill"
import { SectionHead } from "@/components/identity/section-head"
import { Button, buttonVariants } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible"
import { Skeleton } from "@/components/ui/skeleton"
import { Spinner } from "@/components/ui/spinner"
import { useLiveReads } from "@/hooks/use-live-reads"
import { agentName, threadSubject } from "@/lib/agent-chat"
import {
  activeWatchesQueryOptions,
  cancelWorkspaceWatch,
  CHAT_AUTONOMY_REVISION,
  environmentsQueryOptions,
  openDraftsQueryOptions,
  recentWorkQueryOptions,
  toolRequestsQueryOptions,
  SANDBOX_CATALOG_REVISION,
  WORKSPACE_WATCH_REVISION,
} from "@/lib/api/agents"
import { APPROVAL_NAME, approvalViewOf } from "@/lib/api/approvals"
import { discoveryQueryOptions, hasFeature } from "@/lib/api/discovery"
import { recordQueryOptions, recordsQueryOptions } from "@/lib/api/records"
import { readReference, type Page, type SubstrateRecord } from "@/lib/api/types"
import {
  APPROVAL_KIND,
  CORE_AUTHORITY,
  ENVIRONMENT_KIND,
  LLM_PACKAGE_NAME,
  MCP_SERVER_KIND,
  TASK_KIND,
  WATCH_KIND,
} from "@/lib/core-kinds"
import { tableDateTime, shortDateTime } from "@/lib/format"
import { mcpServerDetails, type MCPServerDetails } from "@/lib/mcp-providers"
import {
  followsPull,
  sandboxAction,
  watchKindLabel,
  watchStatus,
  watchSummary,
  workStatus,
} from "@/lib/sandbox"
import { refId } from "@/lib/tools"
import { extractPullRequestLink, safeHttpsUrl } from "@/lib/workspace-diff"

const link = "text-[13px] font-medium text-primary-text hover:underline"
const quiet = "text-[13px] text-muted-foreground"
const list = "divide-y border-y text-sm [overflow-wrap:anywhere]"
/** How many tasks the page shows before anybody asks for older ones. */
const WORK_SHOWN = 10

function RepositoryLink({ url }: { url: string }) {
  return (
    <ExternalLink href={url.replace(/\.git$/, "")} className={link}>
      {url}
    </ExternalLink>
  )
}

export function SandboxSectionPage(
  props: ComponentProps<typeof SandboxCatalogPage>
) {
  const discovery = useQuery(discoveryQueryOptions)
  if (hasFeature(discovery.data, "agents", SANDBOX_CATALOG_REVISION))
    return <SandboxCatalogPage {...props} />
  return <SandboxesPage />
}

export function SandboxesPage() {
  const discovery = useQuery(discoveryQueryOptions)
  const catalog = hasFeature(discovery.data, "agents", SANDBOX_CATALOG_REVISION)
  return (
    <DocPage>
      <PageHeader
        title={catalog ? "Sandbox activity" : "Sandboxes"}
        stage="alpha"
        description={
          catalog
            ? "Each chat keeps a private workspace across turns. Its commands run where its environment is."
            : "Agents can run code in isolation. Each chat has its own workspace."
        }
      />
      {discovery.isPending ? (
        <Skeleton className="mt-6 h-16" />
      ) : discovery.isError ? (
        <Retry what="server features" retry={discovery.refetch} />
      ) : hasFeature(discovery.data, "agents", CHAT_AUTONOMY_REVISION) ? (
        <SandboxOverview
          catalog={catalog}
          watchesEnabled={hasFeature(
            discovery.data,
            "agents",
            WORKSPACE_WATCH_REVISION
          )}
        />
      ) : (
        <p className="mt-6 text-sm">
          This server doesn’t support sandbox activity yet.
        </p>
      )}
      <ApprovalReview />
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

function SandboxOverview({
  watchesEnabled,
  catalog,
}: {
  watchesEnabled: boolean
  catalog: boolean
}) {
  const connections = useQuery(
    recordsQueryOptions({
      kinds: [MCP_SERVER_KIND],
      filter: { properties: { preset: { eq: "sandbox" } } },
      first: 100,
    })
  )
  const environments = useQuery(environmentsQueryOptions())
  const kinds = watchesEnabled
    ? [APPROVAL_KIND, TASK_KIND, ENVIRONMENT_KIND, MCP_SERVER_KIND, WATCH_KIND]
    : [APPROVAL_KIND, TASK_KIND, ENVIRONMENT_KIND, MCP_SERVER_KIND]
  // The reads of the parts below, so that the watch begins at the oldest.
  const parts = useQueries({
    queries: [
      toolRequestsQueryOptions(),
      recentWorkQueryOptions(WORK_SHOWN),
      ...(watchesEnabled ? [activeWatchesQueryOptions()] : []),
      ...(catalog ? [openDraftsQueryOptions()] : []),
    ],
  })
  useLiveReads(
    kinds,
    [
      ...kinds.map((kind) => ["records", [kind]]),
      // The card and the page of a request read its own record.
      ["record", CORE_AUTHORITY, LLM_PACKAGE_NAME, APPROVAL_NAME],
    ],
    [connections, environments, ...parts]
  )
  const servers = connections.data?.records.map(mcpServerDetails) ?? []
  const direct = new Set(
    environments.data?.records.flatMap((e) =>
      e.properties.runtime === "host" ? [e.id] : []
    )
  )
  const place = (id: string, label: string): [string, string] => [
    id,
    direct.has(id) ? `${label}, directly on the machine` : label,
  ]
  const names = new Map(servers.map((s) => place(s.id, s.label)))
  return (
    <>
      {catalog && (
        <nav
          aria-label="Sandbox configuration"
          className="mt-4 flex flex-wrap gap-x-4 gap-y-1"
        >
          {sandboxSections.map((item) => (
            <Link key={item.to} className={link} to={item.to}>
              {item.label}
            </Link>
          ))}
        </nav>
      )}
      <Requests names={names} />
      <ActiveWatches names={names} enabled={watchesEnabled} />
      {catalog ? (
        <OpenDrafts
          names={
            new Map(
              environments.data?.records.map((e) =>
                place(
                  e.id,
                  typeof e.properties.label === "string"
                    ? e.properties.label
                    : e.id
                )
              )
            )
          }
        />
      ) : (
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
              Connect a sandbox to let agents run code on a separate machine.
              You choose who can use it.
            </p>
          ) : (
            <ul className={list}>
              {servers.map((server) => {
                const env = environments.data.records.find(
                  (r) => r.id === server.id
                )
                const [status, tone, description] = connectionStatus(
                  server,
                  env
                )
                const repo =
                  typeof env?.properties.repository === "string"
                    ? githubCloneUrl(env.properties.repository)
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
                      </div>
                      {repo && (
                        <p className={quiet}>
                          <RepositoryLink url={repo} />
                          {base && ` · Branch ${base}`}
                          {dir === "."
                            ? " · Whole repository"
                            : dir && ` · Folder ${dir}`}
                        </p>
                      )}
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
      )}
      <RecentWork names={names} watchesEnabled={watchesEnabled} />
    </>
  )
}

function Requests({ names }: { names: Map<string, string> }) {
  const [expandedId, setExpandedId] = useState<string | null>(null)
  const query = useQuery(toolRequestsQueryOptions())
  // Two helpers ask for the same thing: the goal of each one's draft tells
  // them apart.
  const work = useQuery(recentWorkQueryOptions(WORK_SHOWN))
  const goals = new Map(
    (work.data?.records ?? []).flatMap((t) =>
      typeof t.properties.remoteId === "string"
        ? [[t.properties.remoteId, draftGoal(t.properties.goal)]]
        : []
    )
  )
  if (query.isError)
    return <Retry what="sandbox requests" retry={query.refetch} />
  if (!query.data) return <Skeleton className="mt-6 h-12" />
  const requests = query.data.records.flatMap((r) => {
    const view = approvalViewOf(r)
    if (!view.mcp?.sandbox || view.mcp.tool.startsWith("desktop_")) return []
    const name = names.get(refId(view.mcp.server) ?? "")
    const pending = view.state === "pending"
    const expanded = expandedId === r.id
    const args = view.rawArguments
    const goal =
      draftGoal(args?.goal) ??
      (typeof args?.task === "string" ? goals.get(args.task) : undefined)
    return (
      <li key={r.id} className="py-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="min-w-0 flex-1 basis-48">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-medium">
                {view.line?.action ??
                  sandboxAction(view.mcp.tool) ??
                  "Use a sandbox"}
              </span>
              <Pill tone={pending ? "warn" : "neutral"}>
                {pending
                  ? "Needs approval"
                  : view.state === "running"
                    ? "Running"
                    : "Approved"}
              </Pill>
            </div>
            {goal && <p className="[overflow-wrap:anywhere]">{goal}</p>}
            <p className={quiet}>
              {[agentName(view.agent), name, tableDateTime(r.updatedAt)]
                .filter(Boolean)
                .join(" · ")}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {pending && (
              <Button
                size="sm"
                variant="outline"
                aria-expanded={expanded}
                onClick={() => setExpandedId(expanded ? null : r.id)}
              >
                {expanded ? "Hide review" : "Review & decide"}
              </Button>
            )}
            <ChatLink thread={refId(r.properties.thread)} review={pending} />
          </div>
        </div>
        {pending && expanded && (
          <div className="mt-2.5">
            <ApprovalCard id={r.id} />
          </div>
        )}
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

function ActiveWatches({
  names,
  enabled,
}: {
  names: Map<string, string>
  enabled: boolean
}) {
  const client = useQueryClient()
  const [cancelingId, setCancelingId] = useState<string | null>(null)
  const [cancelError, setCancelError] = useState<string | null>(null)
  const now = useNow(30000)
  const query = useQuery(activeWatchesQueryOptions(enabled))

  if (!enabled) return null
  if (query.isError)
    return <Retry what="active watches" retry={query.refetch} />
  const watches = query.data?.records ?? []
  if (!watches.length) return null

  async function cancelWatch(watch: SubstrateRecord) {
    setCancelingId(watch.id)
    setCancelError(null)
    try {
      await cancelWorkspaceWatch(watch.id, watch.version)
      await client.invalidateQueries()
    } catch (err) {
      setCancelError(err instanceof Error ? err.message : String(err))
      void client.invalidateQueries()
    } finally {
      setCancelingId(null)
    }
  }

  return (
    <section aria-labelledby="sandbox-watches">
      <SectionHead
        id="sandbox-watches"
        title="Active watches"
        hint="Work in the background of a sandbox, and pull requests followed until they are merged or closed"
      />
      {cancelError && (
        <Callout tone="bad" size="compact" className="mb-3">
          Couldn’t stop it: {cancelError}
        </Callout>
      )}
      <ul className={list}>
        {watches.map((watch) => {
          const p = watch.properties
          const cancelRequested = p.cancelRequested === true
          const [label, tone] = watchStatus(watch)
          const serverLabel = names.get(refId(p.server) ?? "")
          const repo =
            typeof p.repository === "string" ? githubCloneUrl(p.repository) : ""
          const prUrl = safeHttpsUrl(p.prUrl)
          const prNum =
            typeof p.prNumber === "number" &&
            Number.isInteger(p.prNumber) &&
            p.prNumber > 0
              ? p.prNumber
              : null
          const summary = watchSummary(watch, now)
          const stop = followsPull(watch) ? "Stop following" : "Cancel"
          const thread = refId(p.rootThread) ?? refId(p.thread)
          const busy = cancelingId === watch.id || cancelRequested
          return (
            <li
              key={watch.id}
              className="flex flex-wrap items-center justify-between gap-2 py-3"
            >
              <div className="min-w-0 flex-1 basis-56">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-medium">{watchKindLabel(p.kind)}</span>
                  <Pill tone={tone} live={!cancelRequested}>
                    {label}
                  </Pill>
                  {repo && <RepositoryLink url={repo} />}
                  {prUrl && prNum && (
                    <ExternalLink href={prUrl} className={link}>
                      PR #{prNum}
                    </ExternalLink>
                  )}
                </div>
                {summary && <p className="mt-0.5 text-[13px]">{summary}</p>}
                <p className={quiet}>
                  {[
                    agentName(refId(p.agent) ?? ""),
                    serverLabel,
                    tableDateTime(watch.updatedAt),
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </p>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <Button
                  size="sm"
                  variant="outline"
                  disabled={busy}
                  onClick={() => void cancelWatch(watch)}
                >
                  {cancelingId === watch.id && <Spinner className="size-3" />}
                  {cancelRequested ? "Stopping…" : stop}
                </Button>
                <ChatLink thread={thread} />
              </div>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

function RecentWork({
  names,
  watchesEnabled,
}: {
  names: Map<string, string>
  watchesEnabled: boolean
}) {
  const [first, setFirst] = useState(WORK_SHOWN)
  const active = useQuery(activeWatchesQueryOptions(watchesEnabled))
  const query = useQuery(recentWorkQueryOptions(first))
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
              watches={active.data?.records ?? []}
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

/** The goal a draft was opened for, unless it only names the tool. */
function draftGoal(goal: unknown): string | undefined {
  return typeof goal === "string" && goal && !goal.startsWith("workspace_")
    ? goal
    : undefined
}

function WorkItem({
  task,
  names,
  included,
  watches,
}: {
  task: SubstrateRecord
  names: Map<string, string>
  included: Page["included"]
  watches: SubstrateRecord[]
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
        : (draftGoal(p.goal) ?? "Work on files")
  const kindLabel = repoScript
    ? "Repository script"
    : script
      ? "Script"
      : exec
        ? "Workspace command"
        : "Working copy"
  const standing = workStatus(task, watches)
  const agent = refId(p.agent)
  const prLink =
    p.phase === "published"
      ? (extractPullRequestLink(p.evidence) ??
        extractPullRequestLink(p.completed))
      : null
  return (
    <li className="py-3">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
        <h3 className="line-clamp-2 min-w-0 flex-1 basis-48 font-medium">
          {title}
        </h3>
        <Pill tone={standing.tone} live={standing.live}>
          {standing.words}
        </Pill>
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
          {prLink && (
            <ExternalLink href={prLink.url} className={link}>
              PR #{prLink.number}
            </ExternalLink>
          )}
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

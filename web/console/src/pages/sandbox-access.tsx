import { useQuery } from "@tanstack/react-query"
import { Link, useParams } from "@tanstack/react-router"

import { PageHeader } from "@/components/identity/page-header"
import { DocPage } from "@/components/identity/page-layout"
import { SectionHead } from "@/components/identity/section-head"
import { AgentGrants } from "@/components/providers/connection-access"
import { Callout } from "@/components/ui/callout"
import { Skeleton } from "@/components/ui/skeleton"
import { useLiveReads } from "@/hooks/use-live-reads"
import { SANDBOX_CATALOG_REVISION } from "@/lib/api/agents"
import { discoveryQueryOptions, hasFeature } from "@/lib/api/discovery"
import { recordsQueryOptions } from "@/lib/api/records"
import { readReference, type SubstrateRecord } from "@/lib/api/types"
import {
  AGENT_KIND,
  ENVIRONMENT_KIND,
  GRANT_KIND,
  LLM_PACKAGE,
  MCP_SERVER_KIND,
} from "@/lib/core-kinds"
import {
  catalogMatches,
  catalogWorker,
  githubCloneUrl,
  workerMatches,
} from "@/lib/sandbox-catalog"
import { SandboxesPage } from "./sandboxes"

const link = "text-[13px] font-medium text-primary-text hover:underline"
const quiet = "text-[13px] text-muted-foreground"

export function SandboxAccessPage() {
  const { id } = useParams({ strict: false })
  const discovery = useQuery(discoveryQueryOptions)
  if (!id || !hasFeature(discovery.data, "agents", SANDBOX_CATALOG_REVISION))
    return <SandboxesPage />
  return (
    <DocPage>
      <PageHeader
        title="Agent access"
        stage="alpha"
        description="Choose which tools each agent can use in this environment across all its chats."
      />
      <AccessSettings key={id} id={id} />
    </DocPage>
  )
}

function AccessSettings({ id }: { id: string }) {
  const query = recordsQueryOptions({
    kinds: [ENVIRONMENT_KIND],
    filter: { ids: [id] },
    expand: ["provider", "environmentProvider", "codeRepository"],
  })
  const read = useQuery(query)
  const { data, isPending, isError } = read
  // The grants and agents under it are read after this one has answered.
  useLiveReads(
    [
      ENVIRONMENT_KIND,
      MCP_SERVER_KIND,
      GRANT_KIND,
      AGENT_KIND,
      LLM_PACKAGE + "/environmentprovider",
      LLM_PACKAGE + "/coderepository",
    ],
    [query.queryKey, ["records", [GRANT_KIND]], ["records", [AGENT_KIND]]],
    [read]
  )
  if (isPending) return <Skeleton className="mt-6 h-16" />
  const env = data?.records.find((e) => e.id === id && !e.deletedAt)
  const p = env?.properties
  const path = MCP_SERVER_KIND + "/" + id
  const server = data?.included?.[path]
  if (
    isError ||
    !env ||
    !p ||
    readReference(p.provider)?.path !== path ||
    !server ||
    server.id !== id ||
    server.kind !== MCP_SERVER_KIND ||
    server.deletedAt ||
    server.properties.preset !== "sandbox"
  )
    return (
      <Callout className="mt-6" tone="bad">
        Couldn’t load this environment and its worker.{" "}
        <Link to="/sandboxes/environments" className={link}>
          Back to environments
        </Link>
      </Callout>
    )
  const linked = (ref: unknown) =>
    data?.included?.[readReference(ref)?.path ?? ""]
  const provider = linked(p.environmentProvider)
  const worker = catalogWorker(server)
  const available =
    p.enabled === true &&
    p.lifecycle === "ondemand" &&
    worker.enabled &&
    worker.status === "connected" &&
    catalogMatches(env, provider, linked(p.codeRepository)) &&
    workerMatches(env, server, worker)
  const url = typeof p.repository === "string" && githubCloneUrl(p.repository)
  return (
    <div className="max-w-2xl [overflow-wrap:anywhere]">
      <SectionHead
        title={(typeof p.label === "string" && p.label) || worker.label}
        actions={
          <Link
            className={link}
            to="/sandboxes/environments/$id/edit"
            params={{ id }}
          >
            {p.environmentProvider ? "Edit environment" : "Link provider"}
          </Link>
        }
      />
      <p className={quiet}>
        {typeof provider?.properties.label === "string" &&
          provider.properties.label + " · "}
        {worker.label}
      </p>
      {url && (
        <p className={quiet}>
          {url}
          {typeof p.base === "string" && " · Branch " + p.base}
          {typeof p.directory === "string" &&
            (p.directory === "."
              ? " · Whole repository"
              : " · Folder " + p.directory)}
        </p>
      )}
      {!available && (
        <Callout tone="warn" className="mt-3">
          This environment is unavailable. You can still review or revoke
          permissions.
        </Callout>
      )}
      {url && <Publishing env={env} />}
      <SectionHead
        title="Permissions"
        actions={
          <Link className={link} to="/providers/mcp/$id" params={{ id }}>
            Worker settings
          </Link>
        }
      />
      <AgentGrants key={worker.grantBinding} server={worker} />
    </div>
  )
}

function Publishing({ env }: { env: SubstrateRecord }) {
  const githubAccount = env.properties.githubAccount
  return (
    <>
      <SectionHead
        title="GitHub publishing"
        actions={
          <Link
            className={link}
            to="/sandboxes/environments/$id/edit"
            params={{ id: env.id }}
          >
            Edit environment
          </Link>
        }
      />
      <p className={quiet}>
        {githubAccount
          ? "A GitHub account is linked for approved publishing and CI checks."
          : "No GitHub account is selected. Choose one in the environment settings to enable publishing and CI checks."}
      </p>
      <p className={quiet + " mt-1"}>
        For pull requests, grant <strong>Compare changes</strong> and{" "}
        <strong>Open a pull request</strong>. The worker must allow comparisons
        without approval. Grant <strong>Check pull request status</strong> to
        follow CI.
      </p>
    </>
  )
}

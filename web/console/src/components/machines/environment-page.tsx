/** One environment on a machine: how it stands, what it is made of, who may
 * use it and the drafts in it. */

import { useState, type ReactNode } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Link, useNavigate } from "@tanstack/react-router"

import {
  PullRequests,
  RepositoryAccess,
} from "@/components/agent/environment-details"
import { EnvironmentVariables } from "@/components/agent/environment-variables"
import { OpenDrafts } from "@/components/agent/open-drafts"
import { WorkWithoutAsking } from "@/components/agent/work-without-asking"
import { ExternalLink } from "@/components/external-link"
import { Facts } from "@/components/identity/facts"
import { SectionHead } from "@/components/identity/section-head"
import { EnvironmentState } from "@/components/machines/environment-state"
import { Button, buttonVariants } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { ConfirmDialog } from "@/components/ui/confirm-dialog"
import { Spinner } from "@/components/ui/spinner"
import { agentName } from "@/lib/agent-chat"
import { grantsQueryOptions } from "@/lib/api/agents"
import { splitKind } from "@/lib/api/http"
import { mcpServersQueryOptions } from "@/lib/api/mcp"
import { patchRecord } from "@/lib/api/records"
import { deleteRecord } from "@/lib/api/sync"
import type { SubstrateRecord } from "@/lib/api/types"
import {
  ASSISTANT_AGENT,
  CODE_REPOSITORY_KIND,
  ENVIRONMENT_KIND,
  ENVIRONMENT_PROVIDER_KIND,
} from "@/lib/core-kinds"
import { letAgentWork } from "@/lib/machine-writes"
import { environmentNeeds } from "@/lib/machines"
import {
  catalogLabel,
  catalogText,
  githubCloneUrl,
  runtimeName,
  sandboxChoice,
  type Catalog,
} from "@/lib/sandbox-catalog"
import { listWords, refId } from "@/lib/tools"

const quiet = "text-[13px] text-muted-foreground"
const link = "font-medium text-primary-text hover:underline"

/** "2 processors, 4 GB memory"; empty where nothing is set. */
function limits(env: SubstrateRecord): string {
  const { cpus, memoryGiB } = env.properties
  return [
    typeof cpus === "number" &&
      `${cpus} ${cpus === 1 ? "processor" : "processors"}`,
    typeof memoryGiB === "number" && `${memoryGiB} GB memory`,
  ]
    .filter(Boolean)
    .join(", ")
}

/** The agents that hold a grant, each once. */
function agentsOf(grants: readonly SubstrateRecord[] = []): string[] {
  return [
    ...new Set(
      grants
        .filter((g) => !g.deletedAt)
        .map((g) => refId(g.properties.agent) ?? "")
        .filter(Boolean)
    ),
  ]
}

export function MachineEnvironment({
  env,
  machine,
  catalog,
  assistant,
}: {
  env: SubstrateRecord
  machine: SubstrateRecord
  catalog: Catalog
  assistant: boolean
}) {
  const [tokenOpen, setTokenOpen] = useState(false)
  const grants = useQuery(grantsQueryOptions(env.id)).data?.records ?? []
  const servers = useQuery(mcpServersQueryOptions()).data?.records
  // The agents whose new chats offer this environment.
  const agents = agentsOf(grants).filter((agent) =>
    sandboxChoice(
      env,
      Object.fromEntries([
        [`${ENVIRONMENT_PROVIDER_KIND}/${machine.id}`, machine],
        ...catalog.repositories.map((r) => [
          `${CODE_REPOSITORY_KIND}/${r.id}`,
          r,
        ]),
      ]) as Record<string, SubstrateRecord>,
      servers?.find((s) => s.id === env.id),
      grants,
      agent
    )
  )
  const talksTo =
    assistant && agents.includes(ASSISTANT_AGENT) ? ASSISTANT_AGENT : agents[0]
  const packages = env.properties.packages
  const facts: Array<[string, ReactNode]> = [
    [
      "Machine",
      <span key="machine">
        <Link
          className={link}
          to="/sandboxes/machines/$id"
          params={{ id: machine.id }}
        >
          {catalogLabel(machine)}
        </Link>
        , {runtimeName(env)}
      </span>,
    ],
    ["Repository", <Repository key="repository" env={env} />],
    [
      "Internet",
      env.properties.runtime === "host" || env.properties.network === true
        ? "Commands can reach it"
        : "Only while it gets ready",
    ],
  ]
  if (limits(env)) facts.push(["A command gets", `At most ${limits(env)}`])
  if (catalogText(env, "image"))
    facts.push(["Image", catalogText(env, "image")])
  if (Array.isArray(packages) && packages.length)
    facts.push(["Packages", packages.join(", ")])
  return (
    <div className="[overflow-wrap:anywhere]">
      <div className="mt-6">
        <EnvironmentState
          env={env}
          machine={machine}
          onEnterToken={() => setTokenOpen(true)}
        />
      </div>
      <div className="mt-6">
        <Facts rows={facts} />
      </div>
      <OpenDrafts
        names={new Map()}
        environment={env.id}
        start={
          talksTo && (
            <Link
              className={"text-[13px] " + link}
              to="/agents"
              search={{ agent: talksTo, environment: env.id }}
            >
              Start a chat here
            </Link>
          )
        }
      />
      <WhoMayUse env={env} assistant={assistant} />
      <EnvironmentVariables
        env={env}
        needed={
          machine.properties.status !== "confirm" &&
          environmentNeeds(env).includes("variables")
        }
      />
      <RepositoryAccess
        env={env}
        catalog={catalog}
        open={tokenOpen}
        onOpenChange={setTokenOpen}
      />
      <PullRequests env={env} />
      <ManageEnvironment env={env} />
    </div>
  )
}

function Repository({ env }: { env: SubstrateRecord }) {
  const slug = catalogText(env, "repository")
  const url = githubCloneUrl(slug).replace(/\.git$/, "")
  const directory = catalogText(env, "directory")
  const row = refId(env.properties.codeRepository)
  return (
    <>
      {url ? (
        <ExternalLink href={url} className={link}>
          {slug}
        </ExternalLink>
      ) : (
        slug
      )}
      <span className={quiet}>
        , branch {catalogText(env, "base")}
        {directory && directory !== "." && `, folder ${directory}`}
      </span>
      {row && (
        <Link
          className={"ml-3 text-[13px] " + link}
          to="/sandboxes/repositories/$id/edit"
          params={{ id: row }}
          aria-label="Edit repository"
        >
          Edit
        </Link>
      )}
    </>
  )
}

function WhoMayUse({
  env,
  assistant,
}: {
  env: SubstrateRecord
  assistant: boolean
}) {
  const client = useQueryClient()
  const grants = useQuery(grantsQueryOptions(env.id))
  const held = (grants.data?.records ?? []).filter((g) => !g.deletedAt)
  const agents = agentsOf(held)
  const mossGrant = held.find(
    (g) => refId(g.properties.agent) === ASSISTANT_AGENT
  )
  const allow = useMutation({
    mutationFn: () => letAgentWork(ASSISTANT_AGENT, env.id, false),
    onSuccess: () => client.invalidateQueries({ queryKey: ["records"] }),
  })
  const moss = agentName(ASSISTANT_AGENT)
  return (
    <section aria-labelledby="environment-agents">
      <SectionHead
        id="environment-agents"
        title="Who may use it"
        actions={
          <Link
            className={"text-[13px] " + link}
            to="/sandboxes/environments/$id/access"
            params={{ id: env.id }}
          >
            Change
          </Link>
        }
      />
      {grants.isError ? (
        <p className={quiet}>Couldn’t load who may use it.</p>
      ) : grants.data ? (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <p className="min-w-0 flex-1 basis-60 text-sm">
            {agents.length
              ? `${listWords(agents.map(agentName))}. Agents work in drafts here. They open a pull request only with your approval.`
              : "No agent yet."}
          </p>
          {assistant && !agents.includes(ASSISTANT_AGENT) && (
            <Button
              size="sm"
              disabled={allow.isPending}
              onClick={() => allow.mutate()}
            >
              {allow.isPending && <Spinner className="size-3.5" />}
              Let {moss} use it
            </Button>
          )}
        </div>
      ) : null}
      {assistant && mossGrant && (
        <WorkWithoutAsking agent={ASSISTANT_AGENT} grant={mossGrant} />
      )}
      {allow.error && (
        <Callout tone="bad" className="mt-3">
          {allow.error.message}
        </Callout>
      )}
    </section>
  )
}

function ManageEnvironment({ env }: { env: SubstrateRecord }) {
  const client = useQueryClient()
  const navigate = useNavigate()
  const [removing, setRemoving] = useState(false)
  const name = catalogLabel(env)
  const paused = env.properties.enabled !== true
  const toggle = useMutation({
    mutationFn: () => {
      const { authority, pkg, name: kind } = splitKind(ENVIRONMENT_KIND)
      return patchRecord(authority, pkg, kind, env.id, {
        properties: { enabled: paused },
      })
    },
    onSuccess: () => client.invalidateQueries({ queryKey: ["records"] }),
  })
  const remove = useMutation({
    mutationFn: () => deleteRecord(env),
    onSuccess: async () => {
      void navigate({ to: "/sandboxes/environments", replace: true })
      await client.invalidateQueries({ queryKey: ["records"] })
    },
  })
  return (
    <section aria-labelledby="environment-manage">
      <SectionHead id="environment-manage" title="Manage" />
      <div className="flex flex-wrap items-center gap-2">
        <Link
          className={buttonVariants({ size: "sm", variant: "outline" })}
          to="/sandboxes/environments/$id/edit"
          params={{ id: env.id }}
        >
          Edit
        </Link>
        <Button
          size="sm"
          variant="outline"
          disabled={toggle.isPending}
          onClick={() => toggle.mutate()}
        >
          {paused ? "Resume" : "Pause"}
        </Button>
        <Button
          size="sm"
          variant="outline"
          className="text-destructive"
          onClick={() => setRemoving(true)}
        >
          Remove
        </Button>
      </div>
      {toggle.error && (
        <Callout tone="bad" className="mt-3">
          {toggle.error.message}
        </Callout>
      )}
      <ConfirmDialog
        open={removing}
        title={`Remove ${name}?`}
        consequence="Its open drafts are lost, and its files leave the machine. Your repository and its pull requests stay."
        confirm="Remove"
        destructive
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => remove.mutate()}
        onClose={() => {
          setRemoving(false)
          remove.reset()
        }}
      />
    </section>
  )
}

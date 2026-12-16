/** About this agent: who it is, what it runs on, what it can see and change
 * (edited here, by collection, as on its page), which tools it reaches for,
 * and the way to edit it. Everything is read off the agent record, the llm
 * provider rows and model records it runs on (lib/llm-models.ts) and the
 * write policies that name it; technical mode adds the references and the
 * declaration itself. */

import { useState } from "react"
import { Link, useNavigate } from "@tanstack/react-router"
import {
  BotIcon,
  ChevronRightIcon,
  CopyIcon,
  GaugeIcon,
  PencilIcon,
  WrenchIcon,
} from "lucide-react"

import { AgentCreateDialog } from "@/components/agent/agent-create-dialog"
import { AgentManifest } from "@/components/agent/agent-manifest"
import { AllowRules } from "@/components/agent/always-allow"
import { GrantsEditor } from "@/components/agent/grants-editor"
import { MCPAccessEditor } from "@/components/agent/mcp-access-editor"
import { AddKeyButton, RunsOnLine } from "@/components/agent/model-key-link"
import { AgentMark } from "@/components/agent/agent-mark"
import { IdText } from "@/components/identity/id-text"
import { Button } from "@/components/ui/button"
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible"
import { useAgentRuns } from "@/hooks/use-agent-runs"
import {
  agentName,
  agentSubagents,
  agentTools,
  tallyWords,
  threadTally,
  toolRoute,
} from "@/lib/agent-chat"
import { standingAllows } from "@/lib/agent-rules"
import { CORE_AUTHORITY, CORE_PACKAGE_NAME, LLM_PACKAGE } from "@/lib/api/http"
import type { SubstrateRecord } from "@/lib/api/types"
import { LLM_MODEL_KIND } from "@/lib/core-kinds"
import { rowName } from "@/lib/llm-models"
import { toolName } from "@/lib/tools"

function Section({
  label,
  children,
}: {
  label: string
  children: React.ReactNode
}) {
  return (
    <section className="flex flex-col gap-1.5 text-[13px]">
      <h3 className="text-[11.5px] font-medium text-faint">{label}</h3>
      {children}
    </section>
  )
}

/** One policy as words: what it does to which writes. */
function policyWords(policy: SubstrateRecord): string {
  const action =
    typeof policy.properties.action === "string"
      ? policy.properties.action
      : "allow"
  const selector = policy.properties.selector as
    Record<string, unknown> | undefined
  const kinds = Array.isArray(selector?.kinds)
    ? (selector.kinds as unknown[]).join(", ")
    : ""
  const ops = Array.isArray(selector?.ops)
    ? (selector.ops as unknown[]).join("/")
    : ""
  return `${action}${ops ? ` ${ops}` : ""} ${kinds || "*"}`
}

export function AgentPanel({
  agent,
  policies,
  threadId,
  threadRecord,
}: {
  agent: SubstrateRecord
  /** The write policies that speak for this agent. */
  policies: SubstrateRecord[]
  /** Active thread id when inspected from an open chat. */
  threadId?: string
  /** Active thread record when inspected from an open chat. */
  threadRecord?: SubstrateRecord
}) {
  const navigate = useNavigate()
  const [duplicating, setDuplicating] = useState(false)
  const read = useAgentRuns([agent])
  const runs = read.of(agent)
  const nameOf = (rowId: string) => rowName(read.keys.rows, rowId)
  const description =
    typeof agent.properties.description === "string"
      ? agent.properties.description
      : ""
  const tools = agentTools(agent)
  const subagents = agentSubagents(agent)
  const allowed = standingAllows(policies, agent.id)
  const threadTallyText = threadRecord
    ? tallyWords(threadTally(threadRecord)).join(" · ")
    : ""

  return (
    <div className="flex flex-col gap-5 p-4">
      <section className="flex flex-col gap-2 pr-9">
        <div className="flex items-center gap-2.5">
          <AgentMark id={agent.id} size="lg" />
          <div className="min-w-0">
            <div className="text-[15px] font-semibold">
              {agentName(agent.id)}
            </div>
            <div className="text-[12.5px] text-muted-foreground">
              <RunsOnLine
                providerId={runs.row}
                name={runs.row ? nameOf(runs.row) : undefined}
                model={runs.label ?? runs.model}
              />
            </div>
          </div>
        </div>
        {runs.canRun === false && (runs.keyRow || runs.runsOn) && (
          <div className="flex flex-col items-start gap-1.5">
            <p className="text-[12.5px] text-warning">
              {runs.runsOn
                ? "None of the models it runs on can run yet."
                : `No API key for ${nameOf(runs.keyRow ?? "")} yet.`}
            </p>
            {runs.keyRow && (
              <AddKeyButton
                providerId={runs.keyRow}
                name={nameOf(runs.keyRow)}
                size="xs"
              />
            )}
          </div>
        )}
        {description && (
          <p className="text-[13px] text-muted-foreground">{description}</p>
        )}
      </section>

      <div className="flex flex-col gap-3.5 rounded-xl border border-border/80 bg-background p-3.5">
        <GrantsEditor agent={agent} layout="stacked" />
        <MCPAccessEditor agent={agent} layout="stacked" />
        {allowed.length > 0 && (
          <Section label="Always allowed">
            <AllowRules agent={agent.id} rules={allowed} />
          </Section>
        )}
      </div>
      {subagents.length > 0 && (
        <Section label="Can ask">
          <div className="flex flex-wrap gap-1.5">
            {subagents.map((id) => (
              <span
                key={id}
                className="inline-flex items-center gap-1.5 rounded-full border border-border/80 bg-background px-2.5 py-0.5 text-[12.5px]"
              >
                <AgentMark id={id} size="xs" />
                <span>{agentName(id)}</span>
              </span>
            ))}
          </div>
        </Section>
      )}
      <Section label="Tools it can use">
        {tools.length === 0 ? (
          <p className="text-muted-foreground">
            None. It answers from what you tell it.
          </p>
        ) : (
          <Collapsible
            defaultOpen={false}
            className="group/tools flex flex-col gap-2"
          >
            <CollapsibleTrigger className="inline-flex cursor-pointer items-center gap-1.5 self-start text-[12.5px] text-muted-foreground hover:text-foreground">
              <WrenchIcon className="size-3.5 text-faint" />
              <span>
                {tools.length} {tools.length === 1 ? "tool" : "tools"}
              </span>
              <ChevronRightIcon className="size-3.5 text-faint transition-transform group-data-open/tools:rotate-90" />
            </CollapsibleTrigger>
            <CollapsibleContent>
              <ul className="flex flex-col gap-1.5 pt-0.5">
                {tools.map((tool) => {
                  const route = toolRoute(tool.function)
                  return (
                    <li key={tool.function} className="flex items-start gap-2">
                      <WrenchIcon className="mt-[3px] size-3.5 shrink-0 text-faint" />
                      <span className="min-w-0">
                        {route ? (
                          <Link
                            to="/tools/$authority/$pkg/$name"
                            params={route}
                            className="underline-offset-2 hover:underline"
                          >
                            {toolName(tool.function)}
                          </Link>
                        ) : (
                          toolName(tool.function)
                        )}
                      </span>
                    </li>
                  )
                })}
              </ul>
            </CollapsibleContent>
          </Collapsible>
        )}
      </Section>

      <Collapsible
        defaultOpen={false}
        className="group/dev rounded-xl border border-border/80 bg-background"
      >
        <CollapsibleTrigger className="flex w-full cursor-pointer items-center justify-between gap-2 px-3.5 py-2.5 text-left text-[12.5px] font-medium text-muted-foreground hover:text-foreground">
          <span className="inline-flex items-center gap-1.5">
            <BotIcon className="size-3.5 text-faint" />
            Developer details
          </span>
          <ChevronRightIcon className="size-3.5 shrink-0 text-faint transition-transform group-data-open/dev:rotate-90" />
        </CollapsibleTrigger>
        <CollapsibleContent className="flex flex-col gap-3 border-t border-border/70 px-3.5 py-3">
          <div className="flex flex-col gap-1.5 text-[12px]">
            {threadId && (
              <>
                <span className="text-faint">Thread</span>
                <IdText value={`${LLM_PACKAGE}/thread/${threadId}`} copy />
              </>
            )}
            {threadTallyText && (
              <>
                <span className="text-faint">Run tally</span>
                <span className="text-[12px] text-muted-foreground tabular-nums">
                  {threadTallyText}
                </span>
              </>
            )}
            <span className="text-faint">Agent</span>
            <IdText
              value={`${CORE_AUTHORITY}/${CORE_PACKAGE_NAME}/agent/${agent.id}`}
            />
            {runs.runsOn && (
              <>
                <span className="text-faint">Runs on</span>
                {runs.runsOn.entries.map((entry) => (
                  <IdText
                    key={entry.id}
                    value={`${LLM_MODEL_KIND}/${entry.id}`}
                  />
                ))}
              </>
            )}
            {runs.model && (
              <>
                <span className="text-faint">Model</span>
                <IdText value={runs.model} />
              </>
            )}
            {runs.row && (
              <>
                <span className="text-faint">Provider</span>
                <IdText value={`${LLM_PACKAGE}/provider/${runs.row}`} />
              </>
            )}
            <span className="text-faint">Write policies</span>
            {policies.length === 0 ? (
              <span className="text-muted-foreground">
                None: its writes land as it makes them.
              </span>
            ) : (
              policies.map((policy) => (
                <span
                  key={policy.id}
                  className="font-mono text-[11.5px] [overflow-wrap:anywhere] text-muted-foreground"
                >
                  {policy.id}: {policyWords(policy)}
                </span>
              ))
            )}
          </div>
          <AgentManifest agent={agent} />
          <Button
            size="sm"
            variant="outline"
            render={
              <Link
                to="/data/$authority/$pkg/$name/$id"
                params={{
                  authority: CORE_AUTHORITY,
                  pkg: CORE_PACKAGE_NAME,
                  name: "agent",
                  id: agent.id,
                }}
              >
                <PencilIcon />
                Edit agent
              </Link>
            }
          />
        </CollapsibleContent>
      </Collapsible>

      <div className="flex flex-wrap gap-1.5">
        <Button
          size="sm"
          variant="outline"
          className="flex-1 justify-center"
          onClick={() => setDuplicating(true)}
        >
          <CopyIcon />
          Duplicate agent
        </Button>
        <Button
          size="sm"
          variant="outline"
          className="flex-1 justify-center"
          render={
            <Link to="/agents/$id" params={{ id: agent.id }}>
              <GaugeIcon />
              Runs and permissions
            </Link>
          }
        />
      </div>
      <AgentCreateDialog
        open={duplicating}
        onOpenChange={setDuplicating}
        source={agent}
        onCreated={(id) =>
          void navigate({ to: "/agents", search: { agent: id } })
        }
      />
    </div>
  )
}

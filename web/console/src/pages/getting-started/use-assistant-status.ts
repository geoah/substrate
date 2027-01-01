import { useQuery, useQueryClient } from "@tanstack/react-query"

import { useModelKeys } from "@/hooks/use-model-keys"
import { agentCapInForce, agentSpendCap, capWords } from "@/lib/agent-runs"
import {
  agentOverrideQueryOptions,
  heldAgentOverride,
  llmModelsQueryOptions,
  llmProvidersQueryOptions,
} from "@/lib/api/agents"
import { operatorDefaultsQueryOptions } from "@/lib/api/operator"
import { recordQueryOptions } from "@/lib/api/records"
import {
  ASSISTANT_AGENT,
  CORE_AUTHORITY,
  CORE_PACKAGE_NAME,
} from "@/lib/core-kinds"
import { agentRuns } from "@/lib/llm-models"
import { modelName } from "@/lib/operator-defaults"

/** A key alone doesn't say which model a new chat will use. Resolve the
 * agent's preference and fallbacks just as a new conversation does. */
export function useAssistantStatus() {
  const client = useQueryClient()
  const keys = useModelKeys()
  // useModelKeys exposes an operator error only on the first read. Keep
  // listening for refresh failures without starting another request.
  const operator = useQuery({ ...operatorDefaultsQueryOptions, enabled: false })
  const agent = useQuery(
    recordQueryOptions(
      CORE_AUTHORITY,
      CORE_PACKAGE_NAME,
      "agent",
      ASSISTANT_AGENT
    )
  )
  const models = useQuery(llmModelsQueryOptions())
  const overrides = useQuery(agentOverrideQueryOptions(ASSISTANT_AGENT))
  const failure =
    agent.error ??
    models.error ??
    overrides.error ??
    keys.error ??
    operator.error
  const cached = !!(
    agent.data &&
    models.data &&
    overrides.data &&
    keys.rows &&
    keys.read !== undefined
  )
  function retry() {
    return Promise.all([
      agent.refetch(),
      models.refetch(),
      overrides.refetch(),
      operator.refetch(),
      client.refetchQueries({ queryKey: llmProvidersQueryOptions().queryKey }),
    ])
  }
  const pending =
    keys.pending || agent.isPending || models.isPending || overrides.isPending
  const held = heldAgentOverride(overrides.data ?? [], ASSISTANT_AGENT)
  const runs =
    agent.data &&
    agentRuns(agent.data, {
      ...keys,
      models: models.data?.records,
      overrides: held && [held],
    })
  const row = keys.rows?.find((r) => r.id === runs?.row)
  const cap = agentCapInForce(
    agent.data && agentSpendCap(agent.data),
    overrides.data ?? []
  )
  const cents = cap.source === "none" ? undefined : cap.cents
  const error =
    (!cached ? failure?.message : null) ??
    (pending
      ? null
      : !runs?.runsOn
        ? "This version of Moss can’t switch chat models. Update Substrate to continue."
        : (overrides.data?.length ?? 0) > 1
          ? "Resolve the duplicate settings for Moss before making changes."
          : null)
  const ready = !!(
    !pending &&
    !error &&
    runs?.canRun &&
    row &&
    keys.resolves(row.id) &&
    cents !== 0
  )
  const summary =
    ready && row
      ? [
          modelName(row),
          runs?.label ?? runs?.model,
          cents !== undefined && `${capWords(cents)} per day`,
        ]
          .filter(Boolean)
          .join(" · ")
      : "Choose a provider, a chat model and a daily budget for Moss."
  return {
    ready,
    pending,
    error,
    refreshError: cached && failure ? failure.message : null,
    retry,
    summary,
    modelId: ready ? runs?.runsOn?.chosen?.id : undefined,
    keys,
    held,
    runs,
    cents,
    row,
    models: models.data?.records ?? [],
  }
}

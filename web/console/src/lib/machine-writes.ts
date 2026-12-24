/** The writes behind the forms for machines, repositories and environments
 * that take more than one record or an id of the console's choosing. */

import { splitKind } from "@/lib/api/http"
import { createNamed } from "@/lib/api/named"
import { createRecord, fetchRecord } from "@/lib/api/records"
import { deleteRecord } from "@/lib/api/sync"
import type { SubstrateRecord } from "@/lib/api/types"
import {
  AGENT_KIND,
  ENVIRONMENT_KIND,
  GRANT_KIND,
  MCP_SERVER_KIND,
} from "@/lib/core-kinds"
import { AUTOMATIC_TOOLS, WORK_TOOLS } from "@/lib/machines"

/** An environment on a machine. Its id is also that of its connection, so
 * `taken` holds the ids of both. */
export function createEnvironment(
  label: string,
  taken: Iterable<string>,
  properties: Record<string, unknown>
): Promise<SubstrateRecord> {
  return createNamed(ENVIRONMENT_KIND, label, taken, "environment", {
    ...properties,
    label,
  })
}

/** The connection to a worker that runs already. */
export function createWorkerConnection(
  label: string,
  taken: Iterable<string>,
  url: string,
  token: Record<string, unknown>
): Promise<SubstrateRecord> {
  return createNamed(MCP_SERVER_KIND, label, taken, "worker", {
    label,
    preset: "sandbox",
    url,
    transport: "streamablehttp",
    toolPrefix: "sandbox",
    auth: { type: "bearer" },
    ...token,
    enabled: true,
    policy: {
      mode: "readwrite",
      trustReadOnlyHint: false,
      allowedTools: ["sandbox_info"],
      timeoutSeconds: 180,
    },
  })
}

/** Lets an agent work in an environment: in drafts, with commands, and with
 * the owner's word before anything is published. */
export async function letAgentWork(
  agent: string,
  environment: string
): Promise<void> {
  // The permission names the connection as it stands, which the server made
  // with the environment.
  const at = splitKind(MCP_SERVER_KIND)
  const server = await fetchRecord(at.authority, at.pkg, at.name, environment)
  const binding = server.properties.grantBinding
  if (typeof binding !== "string" || !binding)
    throw new Error("The environment has no connection yet. Try again.")
  const { authority, pkg, name } = splitKind(GRANT_KIND)
  await createRecord(authority, pkg, name, {
    properties: {
      agent: `${AGENT_KIND}/${agent}`,
      provider: `${MCP_SERVER_KIND}/${environment}`,
      tools: WORK_TOOLS,
      automatic: AUTOMATIC_TOOLS,
      binding,
    },
  })
}

/** Removes a machine and what runs there: its environments first, because
 * the server keeps a machine that still has some. */
export async function removeMachine(
  machine: SubstrateRecord,
  environments: readonly SubstrateRecord[]
): Promise<void> {
  for (const env of environments) await deleteRecord(env)
  await deleteRecord(machine)
}

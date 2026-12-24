/** The sandbox a chat works in, as its task, watch and environment records
 * tell it. */

import { useQuery } from "@tanstack/react-query"

import { useNow } from "@/hooks/use-now"
import {
  environmentsQueryOptions,
  threadTasksQueryOptions,
  threadWatchesQueryOptions,
} from "@/lib/api/agents"
import { readReference, type SubstrateRecord } from "@/lib/api/types"
import {
  liveWorkspace,
  sandboxStanding,
  taskStatus,
  type SandboxStanding,
  type WatchStatusTone,
} from "@/lib/sandbox"
import { githubCloneUrl, sandboxPlace } from "@/lib/sandbox-catalog"
import { refId } from "@/lib/tools"
import { safeHttpsUrl } from "@/lib/workspace-diff"

export interface ThreadWorkspaceInput {
  thread: string
  environmentId?: string
  watchesEnabled?: boolean
  /** The owner may end the draft's sandbox from here. */
  manageWorkspace?: boolean
}

export interface ThreadWorkspace {
  /** The environment the chat works in, and the machine it is on. */
  place?: { id: string; words: string }
  repository?: { url: string; base: string }
  /** The workspace's own name, where no repository is known. */
  name?: string
  phase?: [string, WatchStatusTone]
  checking: boolean
  /** All of it in a word or two, for one line. */
  standing?: SandboxStanding
  revision?: number
  pullRequest?: { number: number; url: string }
  draft?: SubstrateRecord
  /** What still runs or is followed for this chat. */
  watches: SubstrateRecord[]
}

function pullRequestOf(watch: SubstrateRecord) {
  const url = safeHttpsUrl(watch.properties.prUrl)
  const number = watch.properties.prNumber
  if (
    !url ||
    typeof number !== "number" ||
    !Number.isInteger(number) ||
    number <= 0
  )
    return undefined
  return { number, url }
}

function repositoryOf(records: (SubstrateRecord | undefined)[]) {
  for (const record of records) {
    if (!record) continue
    const { repository, base } = record.properties
    if (typeof repository !== "string" || !repository) continue
    return {
      url: githubCloneUrl(repository) || "Invalid GitHub repository",
      base: typeof base === "string" ? base : "",
    }
  }
  return undefined
}

/** Undefined while the chat has neither opened a sandbox nor follows
 * anything. */
export function useThreadWorkspace({
  thread,
  environmentId,
  watchesEnabled = false,
  manageWorkspace = false,
}: ThreadWorkspaceInput): ThreadWorkspace | undefined {
  const tasks = useQuery(threadTasksQueryOptions(thread))
  const watched = useQuery(threadWatchesQueryOptions(thread, watchesEnabled))
  const environments = useQuery(
    environmentsQueryOptions(Boolean(environmentId), true)
  )
  const now = useNow(30000)

  const taskRecords = tasks.data?.records ?? []
  const latest = taskRecords.find((r) =>
    Boolean(readReference(r.properties.workspace))
  )
  const watchRecords = watched.data?.records ?? []
  const watches = watchRecords.filter((w) => w.properties.state === "active")
  if (!latest && watches.length === 0) return undefined

  const environment = environmentId
    ? environments.data?.records.find((r) => r.id === environmentId)
    : undefined
  const revision = latest?.properties.revision
  return {
    place: environment && {
      id: environment.id,
      words: sandboxPlace(environment, environments.data?.included).words,
    },
    repository: repositoryOf([environment, watches[0] ?? watchRecords[0]]),
    name: latest && (refId(latest.properties.workspace) ?? latest.id),
    phase: latest && taskStatus(latest.properties.phase),
    checking: latest?.properties.phase === "checking",
    standing: sandboxStanding(latest?.properties.phase, watches, now),
    revision: typeof revision === "number" ? revision : undefined,
    pullRequest: watchRecords.map(pullRequestOf).find(Boolean),
    draft: manageWorkspace
      ? taskRecords.find((r) => liveWorkspace(r, now))
      : undefined,
    watches,
  }
}

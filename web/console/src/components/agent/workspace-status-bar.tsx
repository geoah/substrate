import { useState } from "react"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"

import { useNow } from "@/hooks/use-now"
import { WorkspaceLease } from "./workspace-lease"
import { ExternalLink } from "@/components/external-link"
import { Pill } from "@/components/identity/pill"
import { Button } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { Spinner } from "@/components/ui/spinner"
import {
  cancelWorkspaceWatch,
  environmentsQueryOptions,
  threadTasksQueryOptions,
  threadWatchesQueryOptions,
} from "@/lib/api/agents"
import { readReference, type SubstrateRecord } from "@/lib/api/types"
import {
  followsPull,
  liveWorkspace,
  taskStatus,
  watchKindLabel,
  watchTrouble,
} from "@/lib/sandbox"
import { githubCloneUrl } from "@/lib/sandbox-catalog"
import { refId } from "@/lib/tools"
import { safeHttpsUrl } from "@/lib/workspace-diff"

function prLinkFromWatch(watch: SubstrateRecord) {
  const url = safeHttpsUrl(watch.properties.prUrl)
  const num = watch.properties.prNumber
  if (!url || typeof num !== "number" || !Number.isInteger(num) || num <= 0) {
    return null
  }
  return { number: num, url }
}

function repositoryDetails(
  envRecord: SubstrateRecord | undefined,
  watchRecord: SubstrateRecord | undefined
) {
  for (const record of [envRecord, watchRecord]) {
    if (!record) continue
    const { repository, base } = record.properties
    if (typeof repository !== "string" || !repository) continue
    return {
      url: githubCloneUrl(repository) || "Invalid GitHub repository",
      base: typeof base === "string" ? base : "",
    }
  }
  return null
}

export function WorkspaceStatusBar({
  thread,
  environmentId,
  watchesEnabled = false,
  manageWorkspace = false,
}: {
  thread: string
  environmentId?: string
  watchesEnabled?: boolean
  manageWorkspace?: boolean
}) {
  const client = useQueryClient()
  const [cancelingId, setCancelingId] = useState<string | null>(null)
  const [cancelError, setCancelError] = useState<string | null>(null)

  const tasks = useQuery(threadTasksQueryOptions(thread))
  const watches = useQuery(threadWatchesQueryOptions(thread, watchesEnabled))
  const environments = useQuery(
    environmentsQueryOptions(Boolean(environmentId))
  )

  const taskRecords = tasks.data?.records ?? []
  const now = useNow(30000)
  const draft = manageWorkspace
    ? taskRecords.find((r) => liveWorkspace(r, now))
    : undefined
  const latestTask = taskRecords.find((r) =>
    Boolean(readReference(r.properties.workspace))
  )
  const watchRecords = watches.data?.records ?? []
  const activeWatches = watchRecords.filter(
    (w) => w.properties.state === "active"
  )

  if (!latestTask && activeWatches.length === 0) return null

  const envRecord = environmentId
    ? environments.data?.records.find((r) => r.id === environmentId)
    : undefined
  const repo = repositoryDetails(envRecord, activeWatches[0] ?? watchRecords[0])
  const prLink =
    watchRecords.map(prLinkFromWatch).find((item) => item !== null) ?? null

  const phaseInfo = latestTask ? taskStatus(latestTask.properties.phase) : null
  const revision =
    typeof latestTask?.properties.revision === "number"
      ? latestTask.properties.revision
      : undefined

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
    <div
      data-slot="workspace-status-bar"
      className="px-3.5 pt-2 sm:px-4 md:px-6"
    >
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-panel/70 px-3 py-1.5 text-[12.5px]">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          {repo && (
            <span className="min-w-0 font-mono text-xs [overflow-wrap:anywhere] text-foreground">
              {repo.url}
            </span>
          )}
          {repo?.base && (
            <span className="min-w-0 text-xs [overflow-wrap:anywhere] text-muted-foreground">
              Branch {repo.base}
            </span>
          )}
          {phaseInfo && (
            <Pill
              tone={phaseInfo[1]}
              live={latestTask?.properties.phase === "checking"}
            >
              {phaseInfo[0]}
            </Pill>
          )}
          {revision !== undefined && (
            <span className="font-mono text-xs text-muted-foreground">
              rev {revision}
            </span>
          )}
          {prLink && (
            <ExternalLink
              href={prLink.url}
              className="text-xs font-medium text-primary-text hover:underline"
            >
              PR #{prLink.number}
            </ExternalLink>
          )}
          {draft && (
            <WorkspaceLease
              draft={draft}
              canEnd={activeWatches.every(followsPull)}
            />
          )}
          {activeWatches.map((w) => {
            const p = w.properties
            const cancelRequested = p.cancelRequested === true
            const follows = followsPull(w)
            const summary =
              watchTrouble(w, now) ??
              (typeof p.lastSummary === "string" ? p.lastSummary : "")
            const busy = cancelingId === w.id || cancelRequested
            const stop = follows ? "Stop following" : "Cancel"
            return (
              <span
                key={w.id}
                className="inline-flex min-w-0 flex-wrap items-center gap-1.5"
              >
                <Pill
                  tone={cancelRequested ? "warn" : "accent"}
                  live={!cancelRequested}
                >
                  {follows
                    ? "Following the pull request"
                    : `${watchKindLabel(p.kind)} running`}
                </Pill>
                {summary && (
                  <span className="max-w-xs truncate text-muted-foreground">
                    {summary}
                  </span>
                )}
                <Button
                  size="sm"
                  variant="ghost"
                  className="h-6 px-2 text-xs"
                  disabled={busy}
                  aria-label={
                    follows ? stop : `${stop} ${watchKindLabel(p.kind)}`
                  }
                  onClick={() => void cancelWatch(w)}
                >
                  {cancelingId === w.id && <Spinner className="size-3" />}
                  {cancelRequested ? "Stopping…" : stop}
                </Button>
              </span>
            )
          })}
          {!repo && latestTask && (
            <span className="font-mono text-xs text-muted-foreground">
              {refId(latestTask.properties.workspace) ?? latestTask.id}
            </span>
          )}
        </div>
        <Link
          to="/sandboxes"
          className="shrink-0 text-xs font-medium text-primary-text hover:underline"
        >
          Sandboxes
        </Link>
      </div>
      {cancelError && (
        <Callout tone="bad" size="compact" className="mt-1.5">
          Couldn’t stop it: {cancelError}
        </Callout>
      )}
    </div>
  )
}

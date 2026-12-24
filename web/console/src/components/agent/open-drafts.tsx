/** The drafts that agents have open, each with its chat and what is left of
 * its time. */

import type { ReactNode } from "react"
import { useQuery } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"

import { WorkspaceLease } from "@/components/agent/workspace-lease"
import { Pill } from "@/components/identity/pill"
import { SectionHead } from "@/components/identity/section-head"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { useLiveReads } from "@/hooks/use-live-reads"
import { useNow } from "@/hooks/use-now"
import { threadSubject } from "@/lib/agent-chat"
import {
  activeWatchesQueryOptions,
  openDraftsQueryOptions,
} from "@/lib/api/agents"
import { readReference } from "@/lib/api/types"
import { TASK_KIND, WATCH_KIND } from "@/lib/core-kinds"
import { liveWorkspace, workStatus } from "@/lib/sandbox"
import { refId } from "@/lib/tools"

const LIVE = [TASK_KIND, WATCH_KIND]
const link = "text-[13px] font-medium text-primary-text hover:underline"
const quiet = "text-[13px] text-muted-foreground"
const list = "divide-y border-y text-sm [overflow-wrap:anywhere]"

export function Retry({ what, retry }: { what: string; retry: () => void }) {
  return (
    <div role="alert" className="flex flex-wrap items-center gap-2 text-sm">
      Couldn’t load {what}.
      <Button size="sm" variant="outline" onClick={retry}>
        Try again
      </Button>
    </div>
  )
}

export function ChatLink({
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

/** The working copies that agents have open: everywhere, or in the one
 * environment named. */
export function OpenDrafts({
  names,
  environment,
  start,
}: {
  /** What each environment is called. */
  names: Map<string, string>
  environment?: string
  /** Begins a chat in that environment, where one can. */
  start?: ReactNode
}) {
  const now = useNow(30000)
  const query = useQuery(openDraftsQueryOptions())
  const active = useQuery(activeWatchesQueryOptions())
  const watches = active.data?.records ?? []
  // The page of all activity hears both kinds itself.
  useLiveReads(
    environment ? LIVE : [],
    LIVE.map((kind) => ["records", [kind]]),
    [query, active]
  )
  const drafts =
    query.data?.records.filter((task) => {
      if (!liveWorkspace(task, now)) return false
      if (!environment) return true
      const path = readReference(task.properties.workspace)?.path ?? ""
      const workspace = query.data.included?.[path]
      return refId(workspace?.properties.environment) === environment
    }) ?? []
  return (
    <section aria-labelledby="thread-workspaces">
      <SectionHead
        id="thread-workspaces"
        title={environment ? "Open drafts" : "Thread workspaces"}
        actions={start}
      />
      {query.isError ? (
        <Retry what="workspaces" retry={query.refetch} />
      ) : !query.data ? (
        <Skeleton className="h-16" />
      ) : !drafts.length ? (
        <p className={quiet}>
          {environment
            ? "None. An agent opens one in a chat with this environment."
            : "No active workspaces. Choose an environment in a chat to start work."}
        </p>
      ) : (
        <ul className={list}>
          {drafts.map((task) => {
            const records = query.data?.included
            const workspace =
              records?.[readReference(task.properties.workspace)?.path ?? ""]
            const thread =
              records?.[readReference(task.properties.thread)?.path ?? ""]
            const standing = workStatus(task, watches)
            return (
              <li
                key={task.id}
                className="flex flex-wrap items-center justify-between gap-3 py-3"
              >
                <div className="min-w-0 flex-1 basis-48">
                  <h3 className="font-medium">
                    {threadSubject(thread) ||
                      (typeof task.properties.goal === "string"
                        ? task.properties.goal
                        : "Working copy")}
                  </h3>
                  <div className="mt-1 flex flex-wrap items-center gap-2">
                    <Pill tone={standing.tone} live={standing.live}>
                      {standing.words}
                    </Pill>
                    {!environment && (
                      <span className={quiet}>
                        {names.get(
                          refId(workspace?.properties.environment) ?? ""
                        )}
                      </span>
                    )}
                    <ChatLink
                      thread={
                        refId(workspace?.properties.thread) ??
                        refId(task.properties.thread)
                      }
                    />
                  </div>
                </div>
                <WorkspaceLease
                  draft={task}
                  canEnd={
                    Boolean(thread?.properties.environmentBinding) &&
                    thread?.properties.status !== "running"
                  }
                />
              </li>
            )
          })}
        </ul>
      )}
      {query.data?.cursor && (
        <p className={quiet}>
          Showing workspaces from the latest 100 checkouts.
        </p>
      )}
    </section>
  )
}

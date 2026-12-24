import { useState } from "react"
import { useQueryClient } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"

import { WorkspaceLease } from "./workspace-lease"
import { ExternalLink } from "@/components/external-link"
import { Pill } from "@/components/identity/pill"
import { Button } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { Spinner } from "@/components/ui/spinner"
import { useNow } from "@/hooks/use-now"
import type { ThreadWorkspace } from "@/hooks/use-thread-workspace"
import { cancelWorkspaceWatch } from "@/lib/api/agents"
import type { SubstrateRecord } from "@/lib/api/types"
import {
  followsPull,
  watchDoing,
  watchKindLabel,
  watchSummary,
} from "@/lib/sandbox"
import { lowerFirst } from "@/lib/kind-names"

/** The sandbox a chat works in: where it stands, and how to end it or what
 * still runs in it. */
export function WorkspaceFacts({ workspace }: { workspace: ThreadWorkspace }) {
  const client = useQueryClient()
  const [cancelingId, setCancelingId] = useState<string | null>(null)
  const [cancelError, setCancelError] = useState<string | null>(null)
  const now = useNow(30000)
  const { repository, phase, revision, pullRequest, draft, watches } = workspace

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
    <section
      aria-label="Sandbox"
      className="flex flex-col gap-2 px-3 py-2.5 text-[12.5px]"
    >
      {workspace.place && (
        <Link
          to="/sandboxes/environments/$id"
          params={{ id: workspace.place.id }}
          className="self-start [overflow-wrap:anywhere] text-foreground hover:underline"
        >
          {workspace.place.words}
        </Link>
      )}
      <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1.5">
        {repository ? (
          <span className="min-w-0 font-mono text-xs [overflow-wrap:anywhere] text-foreground">
            {repository.url}
          </span>
        ) : (
          workspace.name && (
            <span className="min-w-0 font-mono text-xs [overflow-wrap:anywhere] text-muted-foreground">
              {workspace.name}
            </span>
          )
        )}
        {repository?.base && (
          <span className="min-w-0 text-xs [overflow-wrap:anywhere] text-muted-foreground">
            Branch {repository.base}
          </span>
        )}
        {phase && (
          <Pill tone={phase.tone} live={phase.live}>
            {phase.words}
          </Pill>
        )}
        {revision !== undefined && (
          <span className="font-mono text-xs text-muted-foreground">
            rev {revision}
          </span>
        )}
        {pullRequest && (
          <ExternalLink
            href={pullRequest.url}
            className="text-xs font-medium text-primary-text hover:underline"
          >
            PR #{pullRequest.number}
          </ExternalLink>
        )}
      </div>
      {watches.map((w) => {
        const p = w.properties
        const cancelRequested = p.cancelRequested === true
        const follows = followsPull(w)
        const summary = watchSummary(w, now)
        const busy = cancelingId === w.id || cancelRequested
        const stop = follows ? "Stop following" : "Cancel"
        return (
          <div
            key={w.id}
            className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1"
          >
            <Pill
              tone={cancelRequested ? "warn" : "accent"}
              live={!cancelRequested}
            >
              {follows
                ? "Following the pull request"
                : `${watchKindLabel(p.kind)} ${lowerFirst(watchDoing(w))}`}
            </Pill>
            {summary && (
              <span className="min-w-0 [overflow-wrap:anywhere] text-muted-foreground">
                {summary}
              </span>
            )}
            <Button
              size="sm"
              variant="outline"
              disabled={busy}
              aria-label={follows ? stop : `${stop} ${watchKindLabel(p.kind)}`}
              onClick={() => void cancelWatch(w)}
            >
              {cancelingId === w.id && <Spinner className="size-3" />}
              {cancelRequested ? "Stopping…" : stop}
            </Button>
          </div>
        )
      })}
      {cancelError && (
        <Callout tone="bad" size="compact">
          Couldn’t stop it: {cancelError}
        </Callout>
      )}
      <div className="flex flex-wrap items-center justify-between gap-2">
        {draft && (
          <WorkspaceLease draft={draft} canEnd={watches.every(followsPull)} />
        )}
        <Link
          to="/sandboxes"
          className="text-xs font-medium text-primary-text hover:underline"
        >
          Sandboxes
        </Link>
      </div>
    </section>
  )
}

/** Keep Stop in reach even when the approval scrolls out of the transcript.
 * Conversation's live watch invalidates approval lists as the worker answers. */
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { MonitorIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Spinner } from "@/components/ui/spinner"
import { useNow } from "@/hooks/use-now"
import {
  desktopSessionsQueryOptions,
  requestDesktopStop,
  type DesktopSession,
} from "@/lib/api/approvals"
import { serverNow } from "@/lib/api/http"
import { APPROVAL_KIND } from "@/lib/core-kinds"
import { shortTime } from "@/lib/format"

export function DesktopSessions({ thread }: { thread: string }) {
  const sessions = useQuery({
    ...desktopSessionsQueryOptions(thread),
    // Reconcile a pending stop even if the feed drops during the request.
    refetchInterval: ({ state }) =>
      state.data?.some(
        (s) => s.requested && Date.parse(s.expiresAt) > serverNow().getTime()
      )
        ? 3000
        : false,
  })
  if (sessions.isError && !sessions.data)
    return (
      <div role="alert" className="flex items-center gap-2 px-4 text-[13px]">
        Couldn’t check for open desktops.
        <Button
          size="sm"
          variant="outline"
          onClick={() => void sessions.refetch()}
        >
          Retry
        </Button>
      </div>
    )
  if (!sessions.data?.length) return null
  return (
    <section
      aria-label="Sandbox desktops"
      className="max-h-40 overflow-y-auto px-3.5 sm:px-4 md:px-6"
    >
      {sessions.data.map((s) => (
        <DesktopControl key={s.id} session={s} />
      ))}
    </section>
  )
}

function DesktopControl({ session }: { session: DesktopSession }) {
  const client = useQueryClient()
  const now = useNow(1000)
  const stop = useMutation({
    mutationFn: requestDesktopStop,
    onSettled: () =>
      client.invalidateQueries({ queryKey: ["records", [APPROVAL_KIND]] }),
  })
  if (Date.parse(session.expiresAt) <= now) return null
  const waiting = stop.isPending || session.requested
  return (
    <div className="flex flex-wrap items-center gap-2 border-t py-2 text-[13px]">
      <MonitorIcon className="size-4 text-muted-foreground" />
      <div className="min-w-0 flex-1 [overflow-wrap:anywhere]">
        <span className="font-medium capitalize">{session.app} desktop</span>{" "}
        <span className="text-muted-foreground">
          expires at{" "}
          <time dateTime={session.expiresAt}>
            {shortTime(session.expiresAt, true)}
          </time>
        </span>
        <div className="font-mono text-xs text-muted-foreground">
          {session.server}
        </div>
        {!waiting && (stop.isError || session.failed) && (
          <p role="alert" className="text-destructive">
            Couldn’t confirm the desktop stopped. Try again.
          </p>
        )}
      </div>
      <Button
        size="sm"
        variant="outline"
        disabled={waiting}
        onClick={() => stop.mutate(session)}
      >
        {waiting && <Spinner aria-hidden className="size-3" />}
        {waiting ? "Stopping desktop…" : "Stop desktop"}
      </Button>
    </div>
  )
}

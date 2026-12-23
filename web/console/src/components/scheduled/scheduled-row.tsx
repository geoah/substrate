/** One thing an agent scheduled: what it is, when it runs next, whose it is
 * and how it last went. It unfolds to what a run does, what ends it, and the
 * owner's two hands on it, first: hold it or let it go on, stop it for
 * good. */

import { useState, type ReactNode } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { ChevronDownIcon } from "lucide-react"

import { AgentRef } from "@/components/agent/agent-ref"
import { ChangeLabel, ChangeValue } from "@/components/change-request"
import { Pill } from "@/components/identity/pill"
import { RecordRef } from "@/components/identity/record-ref"
import { Button } from "@/components/ui/button"
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible"
import { ConfirmDialog } from "@/components/ui/confirm-dialog"
import { Spinner } from "@/components/ui/spinner"
import { toast } from "@/components/ui/toast"
import { useTechnicalDetails } from "@/hooks/use-console-preferences"
import { agentName, changeSpecs } from "@/lib/agent-chat"
import { kindsQueryOptions } from "@/lib/api/kinds"
import {
  pauseScheduled,
  SCHEDULED_KEY,
  stopScheduled,
} from "@/lib/api/scheduled"
import { SCHEDULED_ACTION_KIND } from "@/lib/core-kinds"
import { kindByIdentity } from "@/lib/definition"
import { relativeTime, tableDateTime } from "@/lib/format"
import { splitRecordPath } from "@/lib/record-path"
import {
  endWords,
  gatedRequest,
  hasTrouble,
  isActive,
  outcomeWords,
  ranLast,
  REPORT_WORDS,
  resumeWords,
  scheduledStatus,
  whenWords,
  type ScheduledAction,
  type ScheduledWork,
} from "@/lib/scheduled"
import { cn } from "@/lib/utils"

const LINK =
  "hit-area min-w-0 rounded-sm outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring/50"

/** A chat by its title, cut to one line. */
export function ChatLink({
  thread,
  className = "text-primary-text",
  children,
}: {
  thread: string
  className?: string
  children: string
}) {
  return (
    <Link to="/agents" search={{ thread }} className={cn(LINK, className)}>
      <span className="block truncate">{children}</span>
    </Link>
  )
}

export function ScheduledRow({
  action,
  chatTitle,
  under,
  now,
}: {
  action: ScheduledAction
  /** What the chat it comes from is called; undefined where that is gone. */
  chatTitle: string | undefined
  /** What the heading above the row already says. */
  under?: "chat" | "agent"
  now: number
}) {
  const status = scheduledStatus(action)
  const outcome = outcomeWords(action)
  const request = gatedRequest(action)
  const chat = under !== "chat" && action.chat
  return (
    <li className="px-3.5 py-3">
      <Collapsible>
        <CollapsibleTrigger className="group/row flex w-full cursor-pointer items-start gap-3 rounded-sm text-left outline-none focus-visible:ring-2 focus-visible:ring-ring/50">
          <span className="min-w-0 flex-1">
            <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <span className="min-w-0 text-sm font-medium [overflow-wrap:anywhere]">
                {action.title}
              </span>
              {status && (
                <Pill tone={status.tone} live={action.state === "running"}>
                  {status.label}
                </Pill>
              )}
            </span>
            <span className="mt-0.5 block text-[13px] text-muted-foreground">
              {whenWords(action, now)}
            </span>
          </span>
          <ChevronDownIcon
            aria-hidden
            className="mt-0.5 size-4 shrink-0 text-faint transition-transform duration-150 group-data-[panel-open]/row:rotate-180"
          />
        </CollapsibleTrigger>
        {(under !== "agent" || chat || action.lastRunAt) && (
          <div className="mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-1.5 text-[13px] text-muted-foreground">
            {(under !== "agent" || chat) && (
              <span className="flex max-w-full min-w-0 items-center gap-1.5">
                {under !== "agent" && (
                  <AgentRef
                    id={action.agent}
                    className="shrink-0 text-muted-foreground"
                  />
                )}
                {chat && (
                  <>
                    <span className="shrink-0">
                      {under === "agent" ? "In" : "in"}
                    </span>
                    {chatTitle ? (
                      <ChatLink thread={chat}>{chatTitle}</ChatLink>
                    ) : (
                      "a deleted chat"
                    )}
                  </>
                )}
              </span>
            )}
            {action.lastRunAt && (
              <span
                title={tableDateTime(action.lastRunAt)}
                className="flex items-center gap-1"
              >
                {action.lastChat ? (
                  <ChatLink thread={action.lastChat}>Last run</ChatLink>
                ) : ranLast(action) ? (
                  "Last run"
                ) : (
                  "Last checked"
                )}
                <span>{relativeTime(action.lastRunAt, now)}</span>
              </span>
            )}
          </div>
        )}
        {outcome && (
          <p
            className={cn(
              "mt-1.5 text-[13px]",
              hasTrouble(action) ? "text-destructive" : "text-muted-foreground"
            )}
          >
            {outcome}
            {request && (
              <>
                {". "}
                <Link
                  to="/change-requests/$id"
                  params={{ id: request }}
                  className={cn(LINK, "text-primary-text")}
                >
                  Review it
                </Link>
              </>
            )}
          </p>
        )}
        <CollapsibleContent>
          <div className="mt-3 flex flex-col gap-3 border-t pt-3 text-[13px]">
            {isActive(action) && <ScheduledActions action={action} now={now} />}
            <ScheduledFacts
              action={action}
              reports={chatTitle !== undefined}
              now={now}
            />
          </div>
        </CollapsibleContent>
      </Collapsible>
    </li>
  )
}

function ScheduledActions({
  action,
  now,
}: {
  action: ScheduledAction
  now: number
}) {
  const client = useQueryClient()
  const [stopping, setStopping] = useState(false)
  const change = useMutation({
    // Without a network it fails here and now, never sent later by itself.
    networkMode: "always",
    mutationFn: (to: "pause" | "resume" | "stop") =>
      to === "stop"
        ? stopScheduled(action)
        : pauseScheduled(action, to === "pause"),
    onSuccess: (_, to) => {
      if (to !== "stop") return
      setStopping(false)
      toast.add({ type: "success", title: `“${action.title}” is stopped.` })
    },
    onSettled: () => client.invalidateQueries({ queryKey: SCHEDULED_KEY }),
  })
  const sending = change.isPending ? change.variables : undefined
  const error = change.isError
    ? `That didn’t go through: ${change.error.message}`
    : undefined
  const running = action.state === "running"
  const hold = action.paused ? "resume" : "pause"
  const overdue = resumeWords(action, now)
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap gap-1.5">
        {/* The engine writes the hold back when a run ends, so one put on
            it meanwhile would be lost. */}
        {!running && (
          <Button
            size="sm"
            variant="outline"
            disabled={change.isPending}
            // It turns into its opposite, so it keeps the focus.
            focusableWhenDisabled
            className="data-disabled:pointer-events-none data-disabled:opacity-50"
            onClick={() => change.mutate(hold)}
          >
            {sending === hold && <Spinner className="size-3" />}
            {action.paused ? "Resume" : "Pause"}
          </Button>
        )}
        <Button
          size="sm"
          variant="ghost"
          disabled={change.isPending}
          onClick={() => {
            change.reset()
            setStopping(true)
          }}
        >
          Stop for good
        </Button>
      </div>
      {overdue && <p className="text-muted-foreground">{overdue}</p>}
      {!stopping && error && (
        <p role="alert" className="text-destructive">
          {error}
        </p>
      )}
      <ConfirmDialog
        open={stopping}
        title={`Stop “${action.title}” for good?`}
        consequence={
          (running ? "The run under way still finishes. " : "") +
          "It never runs again. To have it back, ask the agent to schedule it once more."
        }
        confirm="Stop for good"
        destructive
        pending={sending === "stop"}
        error={error}
        onConfirm={() => change.mutate("stop")}
        onClose={() => {
          setStopping(false)
          change.reset()
        }}
      />
    </div>
  )
}

function Fact({ label, children }: { label: ReactNode; children: ReactNode }) {
  return (
    <div>
      <dt className="text-[12px] text-faint">{label}</dt>
      <dd className="mt-0.5 [overflow-wrap:anywhere]">{children}</dd>
    </div>
  )
}

function PathRef({ path }: { path: string }) {
  const record = splitRecordPath(path)
  return record ? <RecordRef kind={record.kind} id={record.id} /> : <>{path}</>
}

function ScheduledFacts({
  action,
  reports,
  now,
}: {
  action: ScheduledAction
  /** There is a chat to tell. */
  reports: boolean
  now: number
}) {
  const [technical] = useTechnicalDetails()
  const { work, subject, recurrence } = action
  const ends = endWords(action, now)
  const target = work?.type === "change" ? work.target : undefined
  return (
    <dl className="flex flex-col gap-3">
      {work && <WorkFact work={work} />}
      {subject && subject !== target && (
        <Fact label="About">
          <PathRef path={subject} />
        </Fact>
      )}
      {action.lastError && (
        <Fact
          label={hasTrouble(action) ? "What went wrong" : "Why it was skipped"}
        >
          {action.lastError}
        </Fact>
      )}
      {isActive(action) && ends.length > 0 && (
        <Fact label="Ends">
          {ends.map((words) => (
            <span key={words} className="block">
              {words}
            </span>
          ))}
        </Fact>
      )}
      {isActive(action) && reports && (
        <Fact label="Reports">{REPORT_WORDS[action.notify]}</Fact>
      )}
      <Fact label="Scheduled">{tableDateTime(action.createdAt)}</Fact>
      {technical && recurrence && (
        <Fact label="Rule">
          <span className="font-mono text-[12px]">
            {recurrence.rrule} {recurrence.timezone}
          </span>
        </Fact>
      )}
      {technical && (
        <Fact label="Record">
          <RecordRef
            kind={SCHEDULED_ACTION_KIND}
            id={action.id}
            title={action.title}
          />
        </Fact>
      )}
    </dl>
  )
}

/** What a run does, in full: the request it puts to an agent, or the record
 * it changes and what it writes there. */
function WorkFact({ work }: { work: ScheduledWork }) {
  const kinds = useQuery({
    ...kindsQueryOptions,
    enabled: work.type === "change",
  })
  if (work.type === "ask")
    return (
      <Fact label={`Asks ${agentName(work.agent)}`}>
        <span className="whitespace-pre-wrap">{work.prompt}</span>
      </Fact>
    )
  const kind = splitRecordPath(work.target)?.kind ?? ""
  const specs = changeSpecs(kindByIdentity(kinds.data ?? [], kind))
  return (
    <Fact label={work.removes ? "Deletes" : "Changes"}>
      <PathRef path={work.target} />
      {!work.removes && (
        <span className="mt-1 flex flex-col gap-1">
          {Object.entries(work.properties).map(([name, value]) => (
            <span key={name} className="flex flex-wrap items-center gap-x-2">
              <ChangeLabel name={name} spec={specs.get(name)} />
              <ChangeValue value={value} spec={specs.get(name)} />
            </span>
          ))}
        </span>
      )}
    </Fact>
  )
}

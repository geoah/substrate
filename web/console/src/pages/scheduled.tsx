/** Scheduled (`/scheduled`): what runs by itself. The owner's agents put it
 * off, to do once later or again and again, or a package runs it on a
 * schedule; each has a section of its own. What the list shows, and in which order, is in
 * the address, so a view of it can be kept or sent. */

import { useMemo, useState, type ReactNode } from "react"
import { useQuery } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import {
  parseAsBoolean,
  parseAsString,
  parseAsStringLiteral,
  useQueryStates,
} from "nuqs"

import { AgentRef } from "@/components/agent/agent-ref"
import { PageHeader } from "@/components/identity/page-header"
import { DocPage } from "@/components/identity/page-layout"
import { SectionHead } from "@/components/identity/section-head"
import { JobRow, PackageMark } from "@/components/scheduled/job-row"
import { ChatLink, ScheduledRow } from "@/components/scheduled/scheduled-row"
import { ScheduledToolbar } from "@/components/scheduled/scheduled-toolbar"
import { Button, buttonVariants } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { Spinner } from "@/components/ui/spinner"
import { useLiveRecords } from "@/hooks/use-live-records"
import { useNow } from "@/hooks/use-now"
import { agentName } from "@/lib/agent-chat"
import {
  activeScheduledQueryOptions,
  ENDED_MAX,
  ENDED_STEP,
  endedScheduledQueryOptions,
  SCHEDULED_KEY,
} from "@/lib/api/scheduled"
import {
  triggerRecordsQueryOptions,
  triggerStatusesQueryOptions,
} from "@/lib/api/sync"
import type { SubstrateRecord } from "@/lib/api/types"
import { SCHEDULED_ACTION_KIND, TRIGGER_KIND } from "@/lib/core-kinds"
import {
  filterJobs,
  packageJobs,
  packageName,
  sortJobs,
  type PackageJob,
} from "@/lib/package-jobs"
import {
  filterScheduled,
  filtersOn,
  groupScheduled,
  GROUPS,
  NO_FILTERS,
  originWords,
  REPEATS,
  scheduledAction,
  SHOWS,
  SORTS,
  sortScheduled,
  SOURCES,
  type ScheduledAction,
  type ScheduledView,
} from "@/lib/scheduled"

const LIST = "divide-y overflow-hidden rounded-surface border bg-background"

const VIEW = {
  show: parseAsStringLiteral(SHOWS).withDefault("active"),
  from: parseAsStringLiteral(SOURCES).withDefault("any"),
  repeats: parseAsStringLiteral(REPEATS).withDefault("any"),
  agent: parseAsString.withDefault(""),
  package: parseAsString.withDefault(""),
  trouble: parseAsBoolean.withDefault(false),
  q: parseAsString.withDefault(""),
  group: parseAsStringLiteral(GROUPS).withDefault("none"),
  sort: parseAsStringLiteral(SORTS).withDefault("next"),
}

/** The two lists the page reads, as one. Both are read from the start, so the
 * ended ones are there when they are asked for. */
function useScheduled(show: ScheduledView["show"]) {
  const [endedRead, setEndedRead] = useState(ENDED_STEP)
  const active = useQuery(activeScheduledQueryOptions())
  const ended = useQuery(endedScheduledQueryOptions(endedRead))
  // What was read of the ended ones stays while more are read, and where that
  // fails.
  const [endedPage, setEndedPage] = useState(ended.data)
  if (ended.data && ended.data !== endedPage) setEndedPage(ended.data)
  useLiveRecords([SCHEDULED_ACTION_KIND], [SCHEDULED_KEY])
  const { actions, chats } = useMemo(() => {
    // The two are read apart, so one that just ended may be in both. None
    // comes back, so there the ended list is right.
    const records = new Map<string, SubstrateRecord>()
    const chats = new Map<string, SubstrateRecord>()
    for (const page of [active.data, endedPage]) {
      for (const record of page?.records ?? []) records.set(record.id, record)
      for (const thread of Object.values(page?.included ?? {}))
        chats.set(thread.id, thread)
    }
    return { actions: [...records.values()].map(scheduledAction), chats }
  }, [active.data, endedPage])
  // Its own list is what a view needs, and both before it may say that nothing
  // ever was.
  const none = actions.length === 0
  const lacksActive = !active.data && (show !== "ended" || none)
  const lacksEnded = !endedPage && (show !== "active" || none)
  const olderFailed = ended.isError && !ended.data
  return {
    actions,
    /** The chats that still exist. */
    chats,
    /** The read the view still waits for. */
    lacks: lacksActive ? active : lacksEnded ? ended : undefined,
    /** More ended ones than were read: how to read them, or that this is as
     * many as the page holds. */
    older: endedPage?.cursor
      ? {
          failed: olderFailed,
          full: endedRead >= ENDED_MAX && !olderFailed,
          reading: ended.isPlaceholderData,
          read: () =>
            olderFailed
              ? void ended.refetch()
              : setEndedRead((n) => Math.min(ENDED_MAX, n * 2)),
        }
      : undefined,
  }
}

type Scheduled = ReturnType<typeof useScheduled>

/** What the packages run on a schedule. Their next and last runs move with no
 * record changing, so those are read again each minute. */
function usePackageJobs() {
  const triggers = useQuery(triggerRecordsQueryOptions)
  const statuses = useQuery({
    ...triggerStatusesQueryOptions,
    refetchInterval: 60_000,
  })
  useLiveRecords(
    [TRIGGER_KIND],
    [
      ["records", [TRIGGER_KIND]],
      ["triggers", "status"],
    ]
  )
  const jobs = useMemo(
    () => packageJobs(triggers.data ?? [], statuses.data ?? []),
    [triggers.data, statuses.data]
  )
  return { jobs, jobsLack: triggers.data ? undefined : triggers }
}

type Jobs = ReturnType<typeof usePackageJobs>

export function ScheduledPage() {
  const [view, setView] = useQueryStates(VIEW)
  const { actions, chats, lacks, older } = useScheduled(view.show)
  const { jobs, jobsLack } = usePackageJobs()
  return (
    <DocPage className="pb-16">
      <PageHeader
        title="Scheduled"
        stage="beta"
        description="What your agents have put off, and what your packages run by themselves."
      />
      {actions.length > 0 || jobs.length > 0 || jobsLack?.isError ? (
        <ScheduledList
          actions={actions}
          chats={chats}
          jobs={jobs}
          jobsLack={jobsLack}
          lacks={lacks}
          view={view}
          onChange={(next) => void setView(next)}
          older={view.show === "active" ? undefined : older}
        />
      ) : lacks ? (
        <Unread read={lacks} />
      ) : (
        <NothingYet />
      )}
    </DocPage>
  )
}

/** In the list's place while it is read, and where that failed. */
function Unread({
  read,
}: {
  read: { isError: boolean; refetch: () => Promise<unknown> }
}) {
  return read.isError ? (
    <div role="alert" className="mt-6 flex flex-wrap items-center gap-2">
      <span className="text-sm">Couldn’t load what is scheduled.</span>
      <Button size="sm" variant="outline" onClick={() => void read.refetch()}>
        Try again
      </Button>
    </div>
  ) : (
    <div className="mt-6 flex flex-col gap-1.5">
      {Array.from({ length: 3 }, (_, i) => (
        <Skeleton key={i} className="h-[76px] rounded-surface" />
      ))}
    </div>
  )
}

function NothingYet() {
  return (
    <div className="mt-6 rounded-surface border bg-background px-4 py-5 text-[13px]">
      <p className="text-sm font-medium">Nothing is scheduled yet</p>
      <p className="mt-1 max-w-prose text-muted-foreground">
        Ask an agent to do something later, or again and again, such as “Every
        weekday at 8, tell me what is due this week.” It then shows up here,
        where you can pause it or stop it.
      </p>
      <Link
        to="/agents"
        className={buttonVariants({
          variant: "outline",
          size: "sm",
          className: "mt-3",
        })}
      >
        Ask an agent
      </Link>
    </div>
  )
}

function ScheduledList({
  actions,
  chats,
  lacks,
  jobs,
  jobsLack,
  view,
  onChange,
  older,
}: Pick<Scheduled, "actions" | "chats" | "lacks" | "older"> &
  Jobs & {
    view: ScheduledView
    onChange: (next: Partial<ScheduledView>) => void
  }) {
  const now = useNow(30_000)
  const chatOf = (action: ScheduledAction) => chats.get(action.chat ?? "")
  const chatTitle = (action: ScheduledAction) => {
    const chat = chatOf(action)
    return chat && originWords(chat)
  }
  const listed = sortScheduled(
    filterScheduled(actions, view, chatTitle),
    view.sort
  )
  const listedJobs = sortJobs(filterJobs(jobs, view), view.sort)
  // Those to choose from are the agents and the packages of the list before
  // it is narrowed.
  const wide = { ...view, ...NO_FILTERS, q: "" }
  const agents = [
    ...new Set(
      filterScheduled(actions, wide, chatTitle).map((action) => action.agent)
    ),
  ].sort((a, b) => agentName(a).localeCompare(agentName(b)))
  const packages = [
    ...new Set(filterJobs(jobs, wide).map((job) => job.package)),
  ].sort((a, b) => packageName(a).localeCompare(packageName(b)))

  const rows = (of: ScheduledAction[], under?: "chat" | "agent") => (
    <ul className={LIST}>
      {of.map((action) => (
        <ScheduledRow
          key={action.id}
          action={action}
          chatTitle={chatTitle(action)}
          under={under}
          now={now}
        />
      ))}
    </ul>
  )
  const jobRows = (of: PackageJob[], named = true) => (
    <ul className={LIST}>
      {of.map((job) => (
        <JobRow key={job.id} job={job} named={named} now={now} />
      ))}
    </ul>
  )

  const by = view.group === "none" ? undefined : view.group
  const narrowed = filtersOn(view) > 0 || view.q.trim() !== ""
  // Where a package has a job too, the agents' part is a section of its own,
  // and stays there while it is empty by itself.
  const parted = packages.length > 0 || view.from === "packages"
  const agentsAsked = view.from !== "packages" && !view.package
  const packagesAsked =
    view.from !== "agents" && !view.agent && view.show !== "ended"
  const agentsRead = lacks && agentsAsked ? lacks : undefined
  // Nothing says it waits for the jobs, unless they alone were asked for.
  const jobsRead =
    jobsLack && packagesAsked && (jobsLack.isError || view.from === "packages")
      ? jobsLack
      : undefined
  const empty = listed.length === 0 && listedJobs.length === 0
  return (
    <>
      <ScheduledToolbar
        view={view}
        agents={agents}
        packages={packages}
        onChange={onChange}
      />
      {empty && !agentsRead && !jobsRead && (narrowed || !parted) ? (
        <NothingListed view={view} onChange={onChange} />
      ) : (
        <>
          {agentsRead ? (
            <Unread read={agentsRead} />
          ) : by && listed.length > 0 ? (
            groupScheduled(listed, (action) =>
              by === "agent" ? action.agent : (chatOf(action)?.id ?? "")
            ).map(({ key, held }) => (
              <Section
                key={key}
                id={key}
                count={held.length}
                title={
                  by === "agent" ? (
                    <AgentRef id={key} size="sm" />
                  ) : key ? (
                    <ChatLink thread={key} className="text-foreground">
                      {chatTitle(held[0]) ?? ""}
                    </ChatLink>
                  ) : (
                    "Without a chat"
                  )
                }
              >
                {rows(held, by)}
              </Section>
            ))
          ) : parted && (listed.length > 0 || (agentsAsked && !narrowed)) ? (
            <Section id="agents" title="Agents" count={listed.length}>
              {listed.length > 0 ? (
                rows(listed)
              ) : actions.length > 0 ? (
                <NothingListed view={view} onChange={onChange} />
              ) : (
                <NothingYet />
              )}
            </Section>
          ) : (
            listed.length > 0 && <div className="mt-4">{rows(listed)}</div>
          )}
          {jobsRead ? (
            <Section id="packages" title="Packages">
              <Unread read={jobsRead} />
            </Section>
          ) : listedJobs.length === 0 ? null : by === "agent" ? (
            groupScheduled(listedJobs, (job) => job.package).map(
              ({ key, held }) => (
                <Section
                  key={key}
                  id={key}
                  count={held.length}
                  title={<PackageMark id={key} />}
                >
                  {jobRows(held, false)}
                </Section>
              )
            )
          ) : (
            <Section id="packages" title="Packages" count={listedJobs.length}>
              {jobRows(listedJobs)}
            </Section>
          )}
        </>
      )}
      {!agentsRead && agentsAsked && older && (
        <div className="mt-3 flex flex-wrap items-center gap-2 text-[13px] text-muted-foreground">
          {older.failed && <span role="alert">Couldn’t load older ones.</span>}
          {older.full ? (
            `Only the last ${ENDED_MAX} that ended are listed.`
          ) : (
            <Button
              size="sm"
              variant="outline"
              disabled={older.reading}
              onClick={older.read}
            >
              {older.reading && <Spinner className="size-3" />}
              {older.failed ? "Try again" : "Show older"}
            </Button>
          )}
        </div>
      )}
    </>
  )
}

/** A part of the list under a heading of its own. */
function Section({
  id,
  title,
  count,
  children,
}: {
  id: string
  title: ReactNode
  count?: number
  children: ReactNode
}) {
  return (
    <section aria-labelledby={`scheduled-${id}`}>
      <SectionHead
        id={`scheduled-${id}`}
        className="mt-6"
        title={title}
        hint={count || undefined}
      />
      {children}
    </section>
  )
}

/** Why the list is empty, and the way back to one that is not. */
function NothingListed({
  view,
  onChange,
}: {
  view: ScheduledView
  onChange: (next: Partial<ScheduledView>) => void
}) {
  const narrowed = filtersOn(view) > 0 || view.q.trim() !== ""
  return (
    <div className="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-surface border bg-background px-4 py-5 text-[13px] text-muted-foreground">
      <span>
        {narrowed
          ? "Nothing here matches."
          : view.show === "ended"
            ? "Nothing has ended yet."
            : "Nothing is scheduled right now."}
      </span>
      {narrowed ? (
        <Button
          size="sm"
          variant="outline"
          onClick={() => onChange({ ...NO_FILTERS, q: "" })}
        >
          Clear filters
        </Button>
      ) : (
        view.show === "active" && (
          <Button
            size="sm"
            variant="outline"
            onClick={() => onChange({ show: "ended" })}
          >
            Show ended ones
          </Button>
        )
      )}
    </div>
  )
}

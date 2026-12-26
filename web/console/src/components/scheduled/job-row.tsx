/** One thing a package runs on a schedule: what it is, when it runs next,
 * which package brought it and how it goes. It unfolds to what it does, with
 * the way to the page of the tool or the agent it runs. */

import { useQuery } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { ChevronDownIcon } from "lucide-react"

import { ActorMark } from "@/components/identity/actor-ref"
import { Pill } from "@/components/identity/pill"
import { RecordRef } from "@/components/identity/record-ref"
import { Fact } from "@/components/scheduled/scheduled-row"
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible"
import { useTechnicalDetails } from "@/hooks/use-console-preferences"
import { agentName, packageIdentity } from "@/lib/actor-identity"
import { sinceWords } from "@/lib/agent-chat"
import { CORE_AUTHORITY, CORE_PACKAGE_NAME, splitKind } from "@/lib/api/http"
import { recordQueryOptions } from "@/lib/api/records"
import { TRIGGER_KIND } from "@/lib/core-kinds"
import { tableDateTime } from "@/lib/format"
import { jobStatus, jobWhenWords, type PackageJob } from "@/lib/package-jobs"
import { toolDescription, toolName } from "@/lib/tools"

/** A package by its mark and name. */
export function PackageMark({ id }: { id: string }) {
  const identity = packageIdentity(id)
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      <ActorMark identity={identity} size="xs" />
      <span className="truncate">{identity.name}</span>
    </span>
  )
}

export function JobRow({
  job,
  named = true,
  now,
}: {
  job: PackageJob
  /** The row names its package; false under a heading that does. */
  named?: boolean
  now: number
}) {
  const status = jobStatus(job)
  return (
    <li className="px-3.5 py-3">
      <Collapsible>
        <CollapsibleTrigger className="group/row flex w-full cursor-pointer items-start gap-3 rounded-sm text-left outline-none focus-visible:ring-2 focus-visible:ring-ring/50">
          <span className="min-w-0 flex-1">
            <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <span className="min-w-0 text-sm font-medium [overflow-wrap:anywhere]">
                {job.title}
              </span>
              {status && (
                <Pill tone={status.tone} live={job.running}>
                  {status.label}
                </Pill>
              )}
            </span>
            <span className="mt-0.5 block text-[13px] text-muted-foreground">
              {jobWhenWords(job, now)}
            </span>
          </span>
          <ChevronDownIcon
            aria-hidden
            className="mt-0.5 size-4 shrink-0 text-faint transition-transform duration-150 group-data-[panel-open]/row:rotate-180"
          />
        </CollapsibleTrigger>
        {(named || job.lastRunAt) && (
          <div className="mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-1.5 text-[13px] text-muted-foreground">
            {named && <PackageMark id={job.package} />}
            {job.lastRunAt && (
              <span title={tableDateTime(job.lastRunAt)}>
                Last run {sinceWords(job.lastRunAt, now)}
              </span>
            )}
          </div>
        )}
        {job.trouble && (
          <p className="mt-1.5 text-[13px] [overflow-wrap:anywhere] text-destructive">
            {job.trouble}
          </p>
        )}
        {!job.trouble && job.held && (
          <p className="mt-1.5 text-[13px] text-muted-foreground">{job.held}</p>
        )}
        <CollapsibleContent>
          <JobFacts job={job} />
        </CollapsibleContent>
      </Collapsible>
    </li>
  )
}

const LINK =
  "hit-area rounded-sm text-primary-text outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring/50"

/** What a run does. The tool's or the agent's record is read once the row is
 * open. */
function JobFacts({ job }: { job: PackageJob }) {
  const [technical] = useTechnicalDetails()
  const { type, id } = job.runs
  const read = useQuery(
    recordQueryOptions(
      CORE_AUTHORITY,
      CORE_PACKAGE_NAME,
      type === "agent" ? "agent" : "function",
      id
    )
  )
  const written = read.data?.properties.description
  const description = typeof written === "string" ? written : ""
  const does =
    type === "tool" ? toolDescription({ ref: id, description }) : description
  const given = Object.entries(job.arguments)
  const { authority, pkg, name } = splitKind(id)
  return (
    <dl className="mt-3 flex flex-col gap-3 border-t pt-3 text-[13px]">
      {does && <Fact label="What it does">{does}</Fact>}
      <Fact label="Runs">
        {type === "agent" ? (
          <Link to="/agents/$id" params={{ id }} className={LINK}>
            {agentName(id)}
          </Link>
        ) : (
          <Link
            to="/tools/$authority/$pkg/$name"
            params={{ authority, pkg, name }}
            className={LINK}
          >
            {toolName(id)}
          </Link>
        )}
      </Fact>
      {technical && given.length > 0 && (
        <Fact label="With">
          {given.map(([key, value]) => (
            <span key={key} className="block font-mono text-[12px]">
              {key}: {JSON.stringify(value)}
            </span>
          ))}
        </Fact>
      )}
      {technical && (
        <Fact label="Rule">
          <span className="font-mono text-[12px]">
            {job.recurrence.rrule} {job.recurrence.timezone}
          </span>
        </Fact>
      )}
      {technical && (
        <Fact label="Record">
          <RecordRef kind={TRIGGER_KIND} id={job.id} title={job.title} />
        </Fact>
      )}
    </dl>
  )
}

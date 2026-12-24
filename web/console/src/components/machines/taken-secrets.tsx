/** What applying a request costs the environments it touches, and after that
 * the way to their pages. Nothing where it costs none. */

import { useQuery } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"

import { environmentsQueryOptions } from "@/lib/api/agents"
import type { SubstrateRecord } from "@/lib/api/types"
import {
  changeOp,
  changeTarget,
  decisionOf,
  proposedDiff,
} from "@/lib/changerequests"
import { secretsWords } from "@/lib/machines"
import { catalogLabel } from "@/lib/sandbox-catalog"
import { mayTakeSecrets, stillTaken, wouldTake } from "@/lib/taken-secrets"
import { listWords } from "@/lib/tools"
import { cn } from "@/lib/utils"

export function SecretsTaken({
  request,
  record,
  properties = proposedDiff(request).properties,
  className,
}: {
  request: SubstrateRecord
  /** The request's target as it is now, for one that nobody decided. */
  record?: SubstrateRecord
  /** What would be applied, where the owner changed it. */
  properties?: Record<string, unknown>
  className?: string
}) {
  const target = changeTarget(request)
  const decision = decisionOf(request)
  const concerns =
    changeOp(request) === "patch" &&
    decision !== "rejected" &&
    mayTakeSecrets(target, properties)
  const { data } = useQuery(environmentsQueryOptions(concerns, true))
  if (!concerns || !target || !data) return null
  if (decision === "accepted") {
    const waiting = stillTaken(target, data.records, data.included)
    if (!waiting.length) return null
    return (
      <ul className={cn("space-y-1 text-[13px]", className)}>
        {waiting.map(({ env, what }) => (
          <li key={env.id} className="[overflow-wrap:anywhere]">
            No command runs in {catalogLabel(env)} until you save{" "}
            {secretsWords([what])} again.{" "}
            <Link
              className="font-medium text-primary-text hover:underline"
              to="/sandboxes/environments/$id"
              params={{ id: env.id }}
            >
              Open {catalogLabel(env)}
            </Link>
          </li>
        ))}
      </ul>
    )
  }
  if (decision !== "proposed" || !record) return null
  const lost = wouldTake(
    target,
    record,
    properties,
    data.records,
    data.included
  )
  if (!lost.length) return null
  return (
    <p className={cn("text-[13px] [overflow-wrap:anywhere]", className)}>
      If you apply this, no command runs in{" "}
      {listWords(lost.map(({ env }) => catalogLabel(env)))} until you save{" "}
      {secretsWords(lost.map(({ what }) => what))} again.
    </p>
  )
}

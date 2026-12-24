/** Where the preparation of an environment on a machine stands: what it does
 * now, when it was ready, or why it failed. */

import { useEffect, useRef } from "react"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"

import { ExternalLink } from "@/components/external-link"
import { Pill } from "@/components/identity/pill"
import { EnvironmentNeeds } from "@/components/machines/environment-needs"
import { Button } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { Spinner } from "@/components/ui/spinner"
import { useNow } from "@/hooks/use-now"
import { durationWords } from "@/lib/agent-runs"
import { prepareEnvironment } from "@/lib/api/machines"
import type { SubstrateRecord } from "@/lib/api/types"
import { shortDateTime } from "@/lib/format"
import {
  environmentNeeds,
  environmentStanding,
  machineStanding,
  preparationReport,
} from "@/lib/machines"
import {
  catalogLabel,
  catalogText,
  githubCommitUrl,
} from "@/lib/sandbox-catalog"
import { refId } from "@/lib/tools"

const quiet = "text-[13px] text-muted-foreground"
const link = "font-medium text-primary-text hover:underline"

/** The server puts what the owner has to save before what the preparation
 * does. */
const ASKS = /\b(save|enter) \S.* again\./i

export function EnvironmentState({
  env,
  machine,
  onEnterToken,
}: {
  env: SubstrateRecord
  machine: SubstrateRecord
  /** Opens the form for the repository's key or token on this page. */
  onEnterToken: () => void
}) {
  const client = useQueryClient()
  const status = catalogText(env, "status")
  const now = useNow(status === "preparing" ? 1000 : 30_000)
  const standing = environmentStanding(env, machine)
  const { reason, output } = preparationReport(env)
  const at = catalogText(env, "statusAt")
  const since = Date.parse(at)
  const commit = catalogText(env, "commit")
  const commitUrl = githubCommitUrl(catalogText(env, "repository"), commit)
  const reachable =
    machine.properties.enabled === true &&
    machine.properties.status === "connected"
  const paused = env.properties.enabled !== true
  const repository = refId(env.properties.codeRepository)
  const needs = environmentNeeds(env).length > 0
  const needy = status === "ready" && needs
  const prepare = useMutation({
    mutationFn: () => prepareEnvironment(env.id),
    onSettled: () => client.invalidateQueries({ queryKey: ["records"] }),
  })
  const machineLink = (
    <Link
      className={link}
      to="/sandboxes/machines/$id"
      params={{ id: machine.id }}
    >
      {catalogLabel(machine)}
    </Link>
  )

  let words
  if (paused)
    words = (
      <p>
        Agents can’t start work here until you resume it. What already runs goes
        on to its end.
      </p>
    )
  else if (machine.properties.enabled !== true)
    words = (
      <p>
        {machineLink} is paused. Agents can’t start work here until you resume
        the machine. What already runs goes on to its end.
      </p>
    )
  else if (status === "preparing")
    words = (
      <>
        <p>{reason || "Getting the code and its tools ready."}</p>
        {!Number.isNaN(since) && (
          <p className={quiet}>
            For {durationWords(Math.max(1000, now - since))} so far. The first
            time takes longest.
          </p>
        )}
      </>
    )
  else if (needy) words = reason && <p>{reason}</p>
  else if (status === "ready")
    words = (
      <>
        <p>
          Agents can work here.{" "}
          {(at || commit) && (
            <span className={quiet}>
              Ready{at && ` since ${shortDateTime(at)}`}
              {commit && (
                <>
                  , prepared from{" "}
                  {commitUrl ? (
                    <ExternalLink href={commitUrl} className={link}>
                      {commit.slice(0, 7)}
                    </ExternalLink>
                  ) : (
                    commit.slice(0, 7)
                  )}
                </>
              )}
              .
            </span>
          )}
        </p>
        {reason && <p className={quiet}>{reason}</p>}
      </>
    )
  else if (status === "failed")
    words = (
      <>
        <p>{reason || "The preparation failed."}</p>
        {repository && (
          <p>
            The branch and the commands are settings of the repository.{" "}
            <Link
              className={link}
              to="/sandboxes/repositories/$id/edit"
              params={{ id: repository }}
            >
              Change them
            </Link>
          </p>
        )}
        {output && <Output text={output} />}
      </>
    )
  else if (status === "unreachable")
    words = (
      <p>
        {machineLink} has not answered
        {at ? ` since ${shortDateTime(at)}` : ""}. The environment comes back
        with it.
      </p>
    )
  else if (!reachable)
    words = (
      <p>
        It gets ready once {machineLink} is connected (now:{" "}
        {machineStanding(machine).word.toLowerCase()}).
      </p>
    )
  else words = <p>{reason || "It gets ready in a moment."}</p>

  const canPrepare = !paused && reachable && status !== "preparing"
  return (
    <section
      aria-label="State"
      className="space-y-3 rounded-surface border bg-background p-4 text-sm [overflow-wrap:anywhere]"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Pill tone={standing.tone} live={standing.live}>
          {standing.word}
        </Pill>
        {canPrepare && !!status && (
          <Button
            size="sm"
            variant={status === "failed" && !needs ? "default" : "outline"}
            disabled={prepare.isPending}
            onClick={() => prepare.mutate()}
          >
            {prepare.isPending && <Spinner className="size-3.5" />}
            Prepare again
          </Button>
        )}
      </div>
      <div className="space-y-1" role="status">
        {words}
      </div>
      <EnvironmentNeeds
        env={env}
        machine={machine}
        said={
          standing.word !== "Paused" &&
          (needy ? !!reason : ASKS.test(reason) && status !== "unreachable")
        }
        onEnterToken={onEnterToken}
      />
      {prepare.error && (
        <Callout tone="bad">
          Couldn’t start the preparation: {prepare.error.message}
        </Callout>
      )}
    </section>
  )
}

/** The end of what the setup printed. Its last lines say what went wrong, so
 * it opens at its end. */
function Output({ text }: { text: string }) {
  const box = useRef<HTMLPreElement>(null)
  useEffect(() => {
    if (box.current) box.current.scrollTop = box.current.scrollHeight
  }, [text])
  return (
    <div className="pt-2">
      <p className={quiet + " mb-1"}>The end of what it printed</p>
      <pre
        ref={box}
        tabIndex={0}
        aria-label="Output of the preparation"
        className="max-h-72 overflow-auto rounded-lg bg-panel px-3 py-2.5 font-mono text-[12.5px] leading-relaxed whitespace-pre-wrap"
      >
        {text}
      </pre>
    </div>
  )
}

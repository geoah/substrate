/** One machine's own page: how it stands and the way out where it does not,
 * what can run there, its environments, and how to be rid of it. */

import { useState, type ReactNode } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Link, useNavigate } from "@tanstack/react-router"
import { CheckIcon, MinusIcon, PlusIcon } from "lucide-react"

import { CatalogRows } from "@/components/machines/catalog-list"
import { NeedsList } from "@/components/machines/environment-needs"
import { InstallCommand } from "@/components/machines/machine-connect"
import { MachineState } from "@/components/machines/machine-state"
import { CopyBox, MoreOptions } from "@/components/machines/parts"
import { Facts } from "@/components/identity/facts"
import { Pill } from "@/components/identity/pill"
import { SectionHead } from "@/components/identity/section-head"
import { RowList } from "@/components/providers/provider-marks"
import { Button, buttonVariants } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { ConfirmDialog } from "@/components/ui/confirm-dialog"
import { Spinner } from "@/components/ui/spinner"
import {
  useInstallCommand,
  type InstallCommandState,
} from "@/hooks/use-install-command"
import { useNow } from "@/hooks/use-now"
import { useTryMachine } from "@/hooks/use-try-machine"
import { activeWatchesQueryOptions } from "@/lib/api/agents"
import { discoveryQueryOptions } from "@/lib/api/discovery"
import { splitKind } from "@/lib/api/http"
import { patchRecord } from "@/lib/api/records"
import type { SubstrateRecord } from "@/lib/api/types"
import { ENVIRONMENT_PROVIDER_KIND } from "@/lib/core-kinds"
import { relativeTime } from "@/lib/format"
import { removeMachine } from "@/lib/machine-writes"
import {
  agentVersion,
  isAway,
  isMachine,
  machineHardware,
  machineRuntimes,
  machineSystem,
  otherVersion,
  REMOVE_OVER_SSH,
  sshSettings,
  uninstallCommand,
  updateCommand,
} from "@/lib/machines"
import { followsPull } from "@/lib/sandbox"
import {
  catalogLabel,
  catalogText,
  environmentsOn,
  providerStanding,
  runtimeName,
  standingOf,
  workerIds,
  type Catalog,
} from "@/lib/sandbox-catalog"
import { listWords, refId } from "@/lib/tools"

const quiet = "text-[13px] text-muted-foreground"
const link = "font-medium text-primary-text hover:underline"

const ABOUT_HOST =
  "Nothing contains a command there. It can do whatever the machine’s user can do."

export function MachineDetails({
  machine,
  catalog,
}: {
  machine: SubstrateRecord
  catalog: Catalog
}) {
  const now = useNow(30_000)
  const standing = providerStanding(machine, catalog.workers)
  const environments = environmentsOn(machine, catalog.environments)
  const own = isMachine(machine)
  const paused = machine.properties.enabled !== true
  const connected = own && !paused && machine.properties.status === "connected"
  const away = isAway(machine)
  const install = useInstallCommand(machine.id)
  // Asked for under ‘Connect it again’, the command stays there, although it
  // takes the machine back to waiting.
  const [again, setAgain] = useState(false)
  const reconnects =
    connected || away || again || machine.properties.status === "error"
  const seen = catalogText(machine, "lastSeen")
  const ssh = sshSettings(machine)
  const facts: Array<[string, ReactNode]> = [
    [
      "State",
      <span key="state" className="flex flex-wrap items-center gap-x-2.5">
        <Pill tone={standing.tone} live={standing.live}>
          {standing.word}
        </Pill>
        {/* The server notes a connected machine's answer only as it connects. */}
        {own && seen && !away && !connected && (
          <span className={quiet}>
            Last answer {relativeTime(seen, Math.max(now, Date.parse(seen)))}
          </span>
        )}
      </span>,
    ],
  ]
  const hardware = machineHardware(machine)
  const system = machineSystem(machine)
  if (hardware) facts.push(["Hardware", hardware])
  if (system) facts.push(["System", system])
  if (!own) {
    facts.push(["Runs commands in", runtimeName(machine)])
    facts.push([
      "Workers",
      <WorkerLinks key="workers" machine={machine} catalog={catalog} />,
    ])
  } else
    facts.push([
      "Connects",
      ssh.host
        ? `Over SSH as ${ssh.user}, to ${ssh.host}${ssh.port === 22 ? "" : `, port ${ssh.port}`}`
        : "With the program you installed on it",
    ])
  const server = useQuery(discoveryQueryOptions).data?.server?.version
  if (connected && agentVersion(machine))
    facts.push([
      "Program",
      <ProgramVersion key="program" machine={machine} server={server} />,
    ])
  const runtimes = machineRuntimes(machine)
  const detail = catalogText(machine, "statusDetail").trim()
  const left = machine.properties.removing
  const removing = Array.isArray(left) ? left.length : 0

  return (
    <div className="[overflow-wrap:anywhere]">
      {own && (
        <div className="mt-6 empty:hidden">
          <MachineState
            machine={machine}
            environments={environments}
            install={reconnects ? undefined : install}
          />
        </div>
      )}
      {/* What is saved before the key is confirmed has to be saved again. */}
      {own && machine.properties.status !== "confirm" && (
        <div className="mt-6 empty:hidden">
          <NeedsList environments={environments} />
        </div>
      )}
      <div className="mt-6">
        <Facts rows={facts} />
      </div>
      {runtimes.length > 0 && (
        <section aria-labelledby="machine-runtimes">
          <SectionHead id="machine-runtimes" title="Where commands can run" />
          <RowList>
            {runtimes.map((runtime) => (
              <div
                key={runtime.id}
                className="flex items-start gap-3 bg-background px-4 py-3 text-sm"
              >
                {runtime.available ? (
                  <CheckIcon
                    aria-label="Available"
                    className="mt-0.5 size-4 shrink-0 text-ok"
                  />
                ) : (
                  <MinusIcon
                    aria-label="Not available"
                    className="mt-0.5 size-4 shrink-0 text-faint"
                  />
                )}
                <div className="min-w-0">
                  <p className={runtime.available ? "font-medium" : quiet}>
                    {runtime.label}
                    {runtime.available && runtime.version && (
                      <span className={"font-normal " + quiet}>
                        , version {runtime.version}
                      </span>
                    )}
                  </p>
                  {(!runtime.available || runtime.id === "host") && (
                    <p className={quiet + " mt-0.5"}>
                      {runtime.available
                        ? ABOUT_HOST
                        : runtime.detail || "Not found on this machine."}
                    </p>
                  )}
                </div>
              </div>
            ))}
          </RowList>
        </section>
      )}
      <section aria-labelledby="machine-environments">
        <SectionHead
          id="machine-environments"
          title="Environments"
          actions={
            environments.length > 0 &&
            !paused && (
              <Link
                className={buttonVariants({ size: "sm", variant: "outline" })}
                to="/sandboxes/environments/new"
                search={{ machine: machine.id }}
              >
                <PlusIcon /> Add environment
              </Link>
            )
          }
        />
        {environments.length ? (
          <CatalogRows
            to="/sandboxes/environments/$id"
            rows={environments.map((env) => ({
              id: env.id,
              label: catalogLabel(env),
              standing: standingOf(env, catalog),
              lines: [`${catalogText(env, "repository")}, ${runtimeName(env)}`],
            }))}
          />
        ) : (
          <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
            <p className={quiet + " min-w-0 flex-1 basis-60"}>
              None yet. An environment is one repository, ready to work on here.
            </p>
            {(connected || (!own && !paused)) && (
              <Link
                className={buttonVariants({ size: "sm" })}
                to="/sandboxes/environments/new"
                search={{ machine: machine.id }}
              >
                <PlusIcon /> Add environment
              </Link>
            )}
          </div>
        )}
        {connected && detail && <p className={quiet + " mt-3"}>{detail}</p>}
        {removing > 0 && (
          <p className={quiet + " mt-3"}>
            {removing === 1
              ? "A removed environment still has"
              : `${removing} removed environments still have`}{" "}
            files on this machine. Substrate deletes them{" "}
            {connected ? "now." : "when the machine is connected again."}
          </p>
        )}
      </section>
      <ManageMachine
        machine={machine}
        environments={environments}
        connected={connected}
        install={
          machine.properties.connect === "agent" && !paused && reconnects
            ? install
            : undefined
        }
        onAgain={() => setAgain(true)}
      />
    </div>
  )
}

/** The version of Substrate's program there, and what brings the server's. */
function ProgramVersion({
  machine,
  server,
}: {
  machine: SubstrateRecord
  server?: string
}) {
  const version = `Version ${agentVersion(machine)}`
  if (!otherVersion(machine, server)) return version
  if (machine.properties.connect === "ssh")
    return `${version}. This server has version ${server} and brings it by itself once no command runs there.`
  return (
    <div className="space-y-2">
      <p>
        {version}. This server has version {server}. Run this on the machine to
        update it. Commands that run there then end.
      </p>
      <CopyBox value={updateCommand(window.location.origin)} what="command" />
      <p className={quiet}>
        Did you give the program a name with{" "}
        <code className="font-mono">--name</code>? Then add{" "}
        <code className="font-mono">-s -- --name</code> and that name.
      </p>
    </div>
  )
}

function WorkerLinks({
  machine,
  catalog,
}: {
  machine: SubstrateRecord
  catalog: Catalog
}) {
  const ids = workerIds(machine)
  if (!ids.length) return "None"
  return (
    <ul className="space-y-1">
      {ids.map((id) => (
        <li key={id}>
          <Link className={link} to="/providers/mcp/$id" params={{ id }}>
            {catalog.workers.find((w) => w.id === id)?.label ??
              "Missing connection"}
          </Link>
        </li>
      ))}
    </ul>
  )
}

/** What takes Substrate's program off a machine. */
function RemovalCommand({
  byItself,
}: {
  /** The owner installed it with the command. */
  byItself: boolean
}) {
  return (
    <>
      <CopyBox
        value={
          byItself ? uninstallCommand(window.location.origin) : REMOVE_OVER_SSH
        }
        what={byItself ? "command" : "commands"}
      />
      <p className={quiet}>
        {byItself ? (
          <>
            Did you give the program a name with{" "}
            <code className="font-mono">--name</code>? Then add the same{" "}
            <code className="font-mono">--name</code> to this command, or it
            takes off another one.
          </>
        ) : (
          "If this user has the program of another Substrate there too, they take that off as well."
        )}
      </p>
    </>
  )
}

function ManageMachine({
  machine,
  environments,
  connected,
  install,
  onAgain,
}: {
  machine: SubstrateRecord
  environments: readonly SubstrateRecord[]
  connected: boolean
  /** The command that connects it again, where that is of use. */
  install?: InstallCommandState
  /** They opened that. */
  onAgain: () => void
}) {
  const client = useQueryClient()
  const navigate = useNavigate()
  const attempt = useTryMachine(machine.id)
  const [asking, setAsking] = useState<"pause" | "remove">()
  const own = isMachine(machine)
  const ssh = sshSettings(machine)
  const byItself = machine.properties.connect === "agent"
  const name = catalogLabel(machine)
  const paused = machine.properties.enabled !== true
  const count = environments.length
  const toggle = useMutation({
    mutationFn: () => {
      const {
        authority,
        pkg,
        name: kind,
      } = splitKind(ENVIRONMENT_PROVIDER_KIND)
      return patchRecord(authority, pkg, kind, machine.id, {
        properties: { enabled: paused },
      })
    },
    onSuccess: async () => {
      setAsking(undefined)
      await client.invalidateQueries({ queryKey: ["records"] })
    },
  })
  const remove = useMutation({
    mutationFn: () => removeMachine(machine, environments),
    onSuccess: async () => {
      void navigate({ to: "/sandboxes/machines", replace: true })
      await client.invalidateQueries({ queryKey: ["records"] })
    },
    onError: () => client.invalidateQueries({ queryKey: ["records"] }),
  })
  const off = paused
    ? { is: "is paused", first: "resume it" }
    : { is: "is not connected", first: "connect it again" }
  const them = count === 1 ? "it" : "them"
  const active = useQuery({
    ...activeWatchesQueryOptions(!!count && asking === "remove"),
    staleTime: 0,
  })
  const busy = environments.filter((env) =>
    active.data?.records.some(
      (watch) =>
        !followsPull(watch) && refId(watch.properties.server) === env.id
    )
  )
  // The server deletes an environment's files only over a live connection.
  const left = !own
    ? ""
    : count && connected
      ? `The files of ${count === 1 ? "this environment" : "these environments"} can stay on the machine if you do it this way. To have them deleted there too, remove the environment${count === 1 ? "" : "s"} first, wait a minute, and then remove the machine.`
      : count
        ? `${name} ${off.is}, so the files of ${count === 1 ? "this environment" : "these environments"} stay on it. To have them deleted there too, ${off.first}, remove ${them} first, and then remove the machine.`
        : !connected && machine.properties.lastSeen
          ? `${name} ${off.is}, so files of environments that you removed meanwhile may still be on it.`
          : ""
  const error = attempt.error ?? (asking ? null : toggle.error)
  return (
    <section aria-labelledby="machine-manage">
      <SectionHead id="machine-manage" title="Manage" />
      <div className="flex flex-wrap items-center gap-2">
        {own && connected && (
          <Button
            size="sm"
            variant="outline"
            disabled={attempt.isPending}
            onClick={() => attempt.mutate()}
          >
            {attempt.isPending && <Spinner className="size-3.5" />}
            {attempt.isPending ? "Trying…" : "Try now"}
          </Button>
        )}
        <Link
          className={buttonVariants({ size: "sm", variant: "outline" })}
          to="/sandboxes/machines/$id/edit"
          params={{ id: machine.id }}
        >
          Edit
        </Link>
        <Button
          size="sm"
          variant="outline"
          disabled={toggle.isPending}
          onClick={() => (paused ? toggle.mutate() : setAsking("pause"))}
        >
          {paused ? "Resume" : "Pause"}
        </Button>
        <Button
          size="sm"
          variant="outline"
          className="text-destructive"
          onClick={() => setAsking("remove")}
        >
          Remove
        </Button>
        {attempt.data?.status === "connected" && !attempt.isPending && (
          <span role="status" className={quiet}>
            {name} answered.
          </span>
        )}
      </div>
      {error && (
        <Callout tone="bad" className="mt-3">
          {error.message}
        </Callout>
      )}
      {install && (
        <div className="mt-5">
          <MoreOptions label="Connect it again" onOpen={onAgain}>
            <InstallCommand
              machine={machine}
              install={install}
              environments={environments}
            />
          </MoreOptions>
        </div>
      )}
      {own && (
        <div className="mt-3">
          <MoreOptions label="Take the program off the machine">
            <div className="space-y-3">
              {byItself ? (
                <p className="text-sm">
                  Run this on <strong>{name}</strong>. It stops Substrate’s
                  program and deletes it, and asks before it deletes a draft.
                </p>
              ) : (
                <p className="text-sm">
                  {count > 0 && "Remove the environments here first. "}
                  {!paused && "Pause the machine. "}Then run this on{" "}
                  <strong>{name}</strong> as <strong>{ssh.user}</strong>. It
                  stops Substrate’s program and deletes it with its files,
                  drafts too.
                </p>
              )}
              <RemovalCommand byItself={byItself} />
            </div>
          </MoreOptions>
        </div>
      )}
      <ConfirmDialog
        open={asking === "pause"}
        title={`Pause ${name}?`}
        consequence="Agents can’t start work there until you resume it. What already runs goes on to its end. Nothing is deleted."
        confirm="Pause"
        pending={toggle.isPending}
        error={toggle.error?.message}
        onConfirm={() => toggle.mutate()}
        onClose={() => setAsking(undefined)}
      />
      <ConfirmDialog
        open={asking === "remove"}
        title={`Remove ${name}?`}
        consequence={
          count
            ? `${count === 1 ? "This environment goes" : "These environments go"} with it, and so do the drafts in ${count === 1 ? "it" : "them"}: ${listWords(environments.map(catalogLabel))}. Your repositories stay.`
            : "Agents can’t work there any more. Your repositories stay."
        }
        confirm="Remove"
        destructive
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => remove.mutate()}
        onClose={() => {
          setAsking(undefined)
          remove.reset()
        }}
      >
        {busy.length > 0 && (
          <p className="text-sm">
            A command still runs or waits in {listWords(busy.map(catalogLabel))}
            . Its result is lost.
          </p>
        )}
        {left && <p className="text-sm">{left}</p>}
        {own && (connected || !!machine.properties.lastSeen) && (
          <div className="space-y-3 text-sm">
            <p>
              Substrate’s program stays on the machine and goes on running. Copy{" "}
              {byItself ? "this command" : "these commands"} now, as this page
              goes too. Run {byItself ? "it" : "them"} on {name}
              {!byItself && ` as ${ssh.user}`} after the removal.
            </p>
            <RemovalCommand byItself={byItself} />
          </div>
        )}
      </ConfirmDialog>
    </section>
  )
}

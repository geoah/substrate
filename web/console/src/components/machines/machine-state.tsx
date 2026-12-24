/** What stands between a machine and its first or next connection, with the
 * way out. A connected or paused machine needs nothing here. */

import type { ReactNode } from "react"
import { Link } from "@tanstack/react-router"

import { HostKey, InstallCommand } from "@/components/machines/machine-connect"
import { CopyBox } from "@/components/machines/parts"
import { Button, buttonVariants } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { Spinner } from "@/components/ui/spinner"
import type { InstallCommandState } from "@/hooks/use-install-command"
import { useTryMachine } from "@/hooks/use-try-machine"
import type { SubstrateRecord } from "@/lib/api/types"
import { shortDateTime } from "@/lib/format"
import { isAway, sshSettings } from "@/lib/machines"
import { catalogLabel, catalogText } from "@/lib/sandbox-catalog"

function Waiting({ children }: { children: ReactNode }) {
  return (
    <p
      role="status"
      className="flex items-start gap-2.5 rounded-lg bg-panel px-3.5 py-3 text-sm"
    >
      <Spinner className="mt-0.5 size-4 shrink-0 text-primary-text" />
      <span className="min-w-0">{children}</span>
    </p>
  )
}

export function MachineState({
  machine,
  environments,
  install,
}: {
  machine: SubstrateRecord
  /** What runs on the machine. */
  environments?: readonly SubstrateRecord[]
  /** Shows the command here. Without it the page shows it elsewhere. */
  install?: InstallCommandState
}) {
  const attempt = useTryMachine(machine.id)
  const status = catalogText(machine, "status")
  const detail = catalogText(machine, "statusDetail").trim()
  // The line to add to the machine, where the server asks for that.
  const key = /(?:ssh-|ecdsa-)\S+ AAAA.*$/m.exec(detail)?.[0]
  const name = catalogLabel(machine)
  const overSSH = machine.properties.connect === "ssh"
  if (machine.properties.enabled !== true || status === "connected") return null
  if (status === "confirm") return <HostKey machine={machine} />
  if (status === "error")
    return (
      <Callout tone="bad" className="space-y-3 p-4 text-sm">
        <p className="font-semibold">{name} is not connected</p>
        {detail && (
          <p className="[overflow-wrap:anywhere] whitespace-pre-line text-foreground">
            {key ? detail.replace(key, "").trim() : detail}
          </p>
        )}
        {key && (
          <div className="text-foreground">
            <CopyBox value={key} what="line" />
          </div>
        )}
        {attempt.error && (
          <p className="text-foreground">
            Couldn’t try again: {attempt.error.message}
          </p>
        )}
        <div className="flex flex-wrap gap-2">
          <Button
            size="sm"
            variant="outline"
            disabled={attempt.isPending}
            onClick={() => attempt.mutate()}
          >
            {attempt.isPending && <Spinner className="size-3.5" />}
            {attempt.isPending ? "Trying…" : "Try now"}
          </Button>
          {overSSH && (
            <Link
              className={buttonVariants({ size: "sm", variant: "ghost" })}
              to="/sandboxes/machines/$id/edit"
              params={{ id: machine.id }}
            >
              Change the settings
            </Link>
          )}
        </div>
      </Callout>
    )
  if (overSSH)
    return (
      <Waiting>
        {detail || `Signing in to ${name} at ${sshSettings(machine).host}.`}
      </Waiting>
    )
  if (isAway(machine))
    return (
      <Callout tone="warn" className="space-y-1 p-4 text-sm">
        <p className="font-semibold">{name} is not connected</p>
        <p className="text-foreground">
          It last answered on {shortDateTime(catalogText(machine, "lastSeen"))}.
          It comes back by itself once the machine is on and has internet.
        </p>
      </Callout>
    )
  return (
    <div className="space-y-5">
      {install && (
        <InstallCommand
          machine={machine}
          install={install}
          environments={environments}
        />
      )}
      <Waiting>
        {detail || `Waiting for ${name} to connect.`} This page shows it as soon
        as it does.
      </Waiting>
    </div>
  )
}

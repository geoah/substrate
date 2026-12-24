/** The way of a new machine to its first connection: the command to run on
 * it, or the key it shows over SSH. The machine's own page and the end of the
 * form that adds one show the same. */

import { useState } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

import { CopyBox } from "@/components/machines/parts"
import { Button } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { ConfirmDialog } from "@/components/ui/confirm-dialog"
import { Spinner } from "@/components/ui/spinner"
import type { InstallCommandState } from "@/hooks/use-install-command"
import { splitKind } from "@/lib/api/http"
import { patchRecord } from "@/lib/api/records"
import type { SubstrateRecord } from "@/lib/api/types"
import { ENVIRONMENT_PROVIDER_KIND } from "@/lib/core-kinds"
import {
  authorizeKeyCommand,
  environmentSecrets,
  fingerprintCommand,
  hostKeyFingerprint,
  secretsWords,
  sshSettings,
} from "@/lib/machines"
import { catalogLabel, catalogText } from "@/lib/sandbox-catalog"
import { secretRef } from "@/lib/secrets"
import { listWords } from "@/lib/tools"

const quiet = "text-[13px] text-muted-foreground"

/** The command that connects a machine, and how to make another. */
export function InstallCommand({
  machine,
  install: { command, make },
  environments = [],
}: {
  machine: SubstrateRecord
  install: InstallCommandState
  /** What runs on the machine. */
  environments?: readonly SubstrateRecord[]
}) {
  const atStake = environments.filter((env) => environmentSecrets(env).length)
  const [asking, setAsking] = useState(false)
  const name = catalogLabel(machine)
  const renews = !!command || !!machine.properties.tokenHash
  const known = !!machine.properties.lastSeen
  const failed = make.error && (
    <Callout tone="bad" className="mt-3">
      Couldn’t make the command: {make.error.message}
    </Callout>
  )
  return (
    <div className="space-y-3">
      {command ? (
        <>
          <p className="text-sm">
            Run this on <strong>{name}</strong>, as an ordinary user:
          </p>
          <CopyBox value={command} what="command" />
          <p className={quiet}>
            It installs Substrate’s program, which connects to this server and
            starts again with the machine. The command holds a token for this
            machine alone, so you see it only now.
          </p>
          {known && (
            <p className={quiet}>
              Did you give the program there a name with{" "}
              <code className="font-mono">--name</code>? Then add the same{" "}
              <code className="font-mono">--name</code> to this command.
            </p>
          )}
        </>
      ) : (
        <p className="text-sm">
          {known ? (
            <>
              If Substrate’s program is gone from <strong>{name}</strong>, one
              command installs it anew and connects it.
            </>
          ) : (
            <>
              One command on <strong>{name}</strong> installs Substrate’s
              program and connects it.
            </>
          )}
        </p>
      )}
      <Button
        type="button"
        size="sm"
        variant={command ? "ghost" : "default"}
        className={command ? "-ml-2" : undefined}
        disabled={make.isPending}
        onClick={() => (renews ? setAsking(true) : make.mutate(undefined))}
      >
        {make.isPending && <Spinner className="size-3.5" />}
        {renews ? "Make a new command" : "Show the command"}
      </Button>
      {!asking && failed}
      <ConfirmDialog
        open={asking}
        title="Make a new command?"
        consequence={
          known
            ? `${name} disconnects until you run the new command there. Chats that work on it can’t go on after that, and you can’t get to their drafts from a chat any more. The drafts’ files stay on the machine. Publish first what you want to keep. New chats can start.`
            : `The last command stops working. If ${name} connected with it, it disconnects until you run the new one there.`
        }
        confirm="Make a new command"
        pending={make.isPending}
        error={make.error?.message}
        onConfirm={() =>
          void make.mutateAsync(undefined).then(
            () => setAsking(false),
            () => {}
          )
        }
        onClose={() => setAsking(false)}
      >
        {atStake.length > 0 && (
          <p className={quiet}>
            The secrets of {listWords(atStake.map(catalogLabel))} were saved for
            the last command. Save{" "}
            {secretsWords(atStake.map(environmentSecrets))} again after this.
            The page of this machine lists it.
          </p>
        )}
      </ConfirmDialog>
    </div>
  )
}

function useFingerprint(key: string) {
  return useQuery({
    queryKey: ["host-key-fingerprint", key],
    queryFn: () => hostKeyFingerprint(key),
    enabled: !!key,
    staleTime: Infinity,
  }).data
}

function KeyText({ value }: { value: string }) {
  const print = useFingerprint(value)
  return (
    <p className="rounded-lg border bg-background px-3 py-2.5 font-mono text-[13px] break-all">
      {print || value}
    </p>
  )
}

/** The key that a machine showed over SSH and nobody confirmed yet. A first
 * key is a question. Another key than the confirmed one is a warning. */
export function HostKey({ machine }: { machine: SubstrateRecord }) {
  const client = useQueryClient()
  const [asking, setAsking] = useState(false)
  const offered = catalogText(machine, "offeredHostKey")
  const ssh = sshSettings(machine)
  const name = catalogLabel(machine)
  const changed = !!ssh.hostKey && ssh.hostKey !== offered
  const accept = useMutation({
    mutationFn: () => {
      const {
        authority,
        pkg,
        name: kind,
      } = splitKind(ENVIRONMENT_PROVIDER_KIND)
      return patchRecord(authority, pkg, kind, machine.id, {
        ifVersion: machine.version,
        properties: {
          ssh: { ...ssh, key: secretRef(ssh.key), hostKey: offered },
        },
      })
    },
    onSuccess: async () => {
      setAsking(false)
      await client.invalidateQueries({ queryKey: ["records"] })
    },
    onError: () => client.invalidateQueries({ queryKey: ["records"] }),
  })
  if (!offered) return null
  const error =
    accept.error && "Couldn’t save it, because this machine changed. Try again."
  if (changed)
    return (
      <Callout tone="bad" role="alert" className="space-y-3 p-4 text-sm">
        <p className="font-semibold">
          {name} shows another key than the one you confirmed
        </p>
        <p className="text-foreground">
          Substrate stopped connecting. This is expected only if you installed
          the machine anew. Otherwise another computer may be answering in its
          place.
        </p>
        <div className="space-y-1.5 text-foreground">
          <p className={quiet}>The key you confirmed</p>
          <KeyText value={ssh.hostKey} />
          <p className={quiet}>The key it shows now</p>
          <KeyText value={offered} />
        </div>
        <Button size="sm" variant="outline" onClick={() => setAsking(true)}>
          Trust the new key…
        </Button>
        <ConfirmDialog
          open={asking}
          title={`Trust the new key of ${name}?`}
          consequence="Do this only if you know why the key changed. Substrate then sends your code and secrets to whatever answers with the new key. Chats that work on this machine can’t go on after that. New chats can."
          confirm="Trust the new key"
          destructive
          pending={accept.isPending}
          error={error}
          onConfirm={() => accept.mutate()}
          onClose={() => {
            setAsking(false)
            accept.reset()
          }}
        >
          <CopyBox value={fingerprintCommand(offered)} what="command" />
          <p className={quiet}>
            Run this on the machine itself. It must print the new key.
          </p>
        </ConfirmDialog>
      </Callout>
    )
  return (
    <div className="space-y-3 rounded-surface border bg-background p-4 text-sm">
      <h3 className="text-[15px] font-semibold">Is this your machine?</h3>
      <p>
        {name} answered at {ssh.host} and showed this key:
      </p>
      <KeyText value={offered} />
      <p>To be sure, run this on the machine itself. It must print the same:</p>
      <CopyBox value={fingerprintCommand(offered)} what="command" />
      {error && <Callout tone="bad">{error}</Callout>}
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <Button disabled={accept.isPending} onClick={() => accept.mutate()}>
          {accept.isPending && <Spinner className="size-3.5" />}
          It’s the same, connect
        </Button>
        <span className={quiet}>If it differs, check the address.</span>
      </div>
    </div>
  )
}

/** The public half of an SSH key and the command that lets it in. */
export function AuthorizeKey({
  publicKey,
  user,
}: {
  publicKey: string
  user?: string
}) {
  return (
    <div className="space-y-2">
      <p className="text-sm">
        Run this once on the machine
        {user ? (
          <>
            {" "}
            as <strong>{user}</strong>
          </>
        ) : (
          ""
        )}
        , so that the key may sign in:
      </p>
      <CopyBox value={authorizeKeyCommand(publicKey)} what="command" />
      <p className={quiet}>
        It adds the public half of the key to ~/.ssh/authorized_keys. That half
        is no secret.
      </p>
    </div>
  )
}

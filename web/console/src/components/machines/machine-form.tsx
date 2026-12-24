/** Adds a machine in one of three ways, and edits one. A new machine stays on
 * this screen until it reports in. */

import { useState, type FormEvent } from "react"
import { useQueryClient } from "@tanstack/react-query"
import { Link, useNavigate } from "@tanstack/react-router"
import { KeyRoundIcon } from "lucide-react"

import { AuthorizeKey } from "@/components/machines/machine-connect"
import { MachineState } from "@/components/machines/machine-state"
import { FormField, MoreOptions, RowChoices } from "@/components/machines/parts"
import { PropertyChoice } from "@/components/record/property-choice"
import { SecretDialog } from "@/components/secrets/secret-dialogs"
import { SecretPicker } from "@/components/secrets/secret-picker"
import { Button, buttonVariants } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { Input } from "@/components/ui/input"
import { Spinner } from "@/components/ui/spinner"
import { useInstallCommand } from "@/hooks/use-install-command"
import { secretProperties, useSavedSecrets } from "@/hooks/use-saved-secrets"
import { useSecretMutation } from "@/hooks/use-secret-mutation"
import { splitKind } from "@/lib/api/http"
import { newMachineToken } from "@/lib/api/machines"
import { refreshMCPServer } from "@/lib/api/mcp"
import { createRecord, patchRecord } from "@/lib/api/records"
import { ApiError, type SubstrateRecord } from "@/lib/api/types"
import { ENVIRONMENT_PROVIDER_KIND, MCP_SERVER_KIND } from "@/lib/core-kinds"
import { createWorkerConnection } from "@/lib/machine-writes"
import {
  CLUSTER_SETTINGS,
  clusterSettings,
  environmentSecrets,
  machineHardware,
  sameSettings,
  secretsWords,
  sshSettings,
  type ClusterSettings,
} from "@/lib/machines"
import {
  catalogLabel,
  catalogText,
  checkoutRuntime,
  environmentsOn,
  type Catalog,
} from "@/lib/sandbox-catalog"
import { NOTHING_TYPED, writes, type SecretChoice } from "@/lib/secret-choice"
import { publicKeyOf, secretRef } from "@/lib/secrets"
import { listWords } from "@/lib/tools"

const quiet = "text-[13px] text-muted-foreground"

/** Stands for a worker that no connection leads to yet. */
const ANOTHER = "@another"

type Way = "agent" | "ssh" | "worker"

const WAYS = [
  {
    value: "agent",
    label: "Run a command on it",
    help: "The machine connects to Substrate by itself, also from behind a home router.",
  },
  {
    value: "ssh",
    label: "SSH",
    help: "Substrate signs in to the machine with a key. It needs an address it can reach.",
  },
  {
    value: "worker",
    label: "A worker that already runs",
    help: "You have set up Substrate’s worker there by hand and have its address and token.",
  },
] as const

/** Where the machine finds Agent Substrate. It looks for each by itself. */
const CLUSTER: Record<
  keyof ClusterSettings,
  { label: string; help: string; placeholder?: string }
> = {
  context: {
    label: "Kubernetes context",
    help: "If empty, the current one of the machine’s user.",
  },
  space: {
    label: "Atespace",
    help: "If empty, the machine uses one of its own. Two machines can’t share one.",
  },
  registry: {
    label: "Image registry",
    help: "If empty, the machine uses the one it finds next to the cluster.",
    placeholder: "registry.example.com/sandboxes",
  },
  workers: {
    label: "Worker pools, by label",
    help: "If empty, any pool with room.",
    placeholder: "workload=sandbox",
  },
}

interface Fields {
  name: string
  way: Way
  host: string
  port: string
  user: string
  key: SecretChoice
  /** A connection that exists, or none for the address below. */
  worker: string
  url: string
  token: SecretChoice
  cluster: ClusterSettings
}

function problemOf(fields: Fields): string {
  if (!fields.name.trim()) return "Give the machine a name."
  if (fields.way === "ssh") {
    if (!fields.host.trim()) return "Enter the machine’s address."
    if (!fields.user.trim()) return "Enter the user to sign in as."
    if (fields.user.trim() === "root")
      return "Choose an ordinary user, not root. Commands of agents have that user’s rights."
    const port = Number(fields.port)
    if (!Number.isInteger(port) || port < 1 || port > 65535)
      return "Enter a port from 1 to 65535."
    if (fields.key.from !== "saved") return "Choose an SSH key or make one."
  }
  if (fields.way === "worker" && !fields.worker) {
    if (!/^https:\/\//i.test(fields.url.trim()))
      return "Enter the worker’s address, which starts with https://."
    if (!writes(fields.token)) return "Enter the worker’s token."
  }
  return ""
}

export function MachineForm({
  row: opened,
  catalog,
}: {
  row?: SubstrateRecord
  catalog: Catalog
}) {
  // What the form opened with. The server notes on the record how the machine
  // stands, which changes nothing that is edited here.
  const [row] = useState(opened)
  const client = useQueryClient()
  const navigate = useNavigate()
  const saved = useSavedSecrets()
  const ssh = sshSettings(row)
  const cluster = clusterSettings(row)
  const [fields, setFields] = useState<Fields>({
    name: catalogText(row, "label"),
    way: row ? (catalogText(row, "connect") as Way) : "agent",
    host: ssh.host,
    port: String(ssh.port),
    user: ssh.user,
    key: ssh.key ? { from: "saved", id: ssh.key } : NOTHING_TYPED,
    worker: "",
    url: "",
    token: NOTHING_TYPED,
    cluster,
  })
  const change = (part: Partial<Fields>) =>
    setFields((held) => ({ ...held, ...part }))
  const [problem, setProblem] = useState("")
  const [made, setMade] = useState<{ id: string; command?: string }>()
  const [makingKey, setMakingKey] = useState(false)
  const atStake = row
    ? environmentsOn(row, catalog.environments).filter(
        (env) => environmentSecrets(env).length
      )
    : []
  // Only what was changed here is written, so that a form left open does not
  // put an old address back.
  const moved =
    fields.host.trim() !== ssh.host ||
    fields.port.trim() !== String(ssh.port) ||
    fields.user.trim() !== ssh.user
  const sshChanged =
    moved || (fields.key.from === "saved" ? fields.key.id : "") !== ssh.key

  const save = useSecretMutation({
    mutationKey: ["machine"],
    mutationFn: async (input: Fields) => {
      const { authority, pkg, name } = splitKind(ENVIRONMENT_PROVIDER_KIND)
      const label = input.name.trim()
      const properties: Record<string, unknown> = { label }
      if (input.way === "ssh" && input.key.from === "saved" && sshChanged)
        properties.ssh = {
          host: input.host.trim(),
          port: Number(input.port),
          user: input.user.trim(),
          key: secretRef(input.key.id),
        }
      const set = CLUSTER_SETTINGS.map((name) => [
        name,
        input.cluster[name].trim(),
      ]).filter(([, value]) => value)
      if (CLUSTER_SETTINGS.some((n) => input.cluster[n].trim() !== cluster[n]))
        properties.agentSubstrate = set.length ? Object.fromEntries(set) : null
      if (row) {
        const now = catalog.providers.find((p) => p.id === row.id) ?? row
        await patchRecord(authority, pkg, name, row.id, {
          properties,
          ifVersion: sameSettings(now, row) ? now.version : row.version,
        })
        return undefined
      }
      let runtime: string = "docker"
      if (input.way === "worker") {
        const worker =
          input.worker ||
          (
            await createWorkerConnection(
              label,
              catalog.workers.map((w) => w.id),
              input.url.trim(),
              secretProperties(
                "authToken",
                await saved.settle(input.token, `${label} token`, (token) =>
                  change({ token })
                )
              )
            )
          ).id
        change({ worker })
        // A first look at its tools. The list shows what is wrong if it
        // fails.
        if (!input.worker) await refreshMCPServer(worker).catch(() => {})
        const known = catalog.workers.find((w) => w.id === worker)
        runtime = (known && checkoutRuntime(known)) ?? "docker"
        properties.connections = [`${MCP_SERVER_KIND}/${worker}`]
      }
      const created = await createRecord(authority, pkg, name, {
        properties: {
          ...properties,
          connect: input.way,
          runtime,
          enabled: true,
        },
      })
      const command =
        input.way === "agent"
          ? await newMachineToken(created.id).then(
              (answer) => answer.command,
              // The next screen offers it again and says what is wrong.
              () => undefined
            )
          : undefined
      return { id: created.id, command }
    },
    onSuccess: async (next) => {
      await client.invalidateQueries({ queryKey: ["records"] })
      if (next && fields.way !== "worker") setMade(next)
      else if (row || next)
        void navigate({
          to: "/sandboxes/machines/$id",
          params: { id: row?.id ?? next!.id },
          replace: true,
        })
    },
  })

  const machine = made && catalog.providers.find((p) => p.id === made.id)
  if (made && machine)
    return <NewMachine machine={machine} command={made.command} />

  const busy = save.isPending || !!made
  const chosen =
    fields.key.from === "saved"
      ? saved.secrets.find(
          (s) => fields.key.from === "saved" && s.id === fields.key.id
        )
      : undefined
  const hasKeys = saved.secrets.some((s) => !!publicKeyOf(s))
  const free = catalog.workers.filter(
    (worker) =>
      !worker.url.startsWith("https://machines.invalid/") &&
      !catalog.providers.some((p) =>
        JSON.stringify(p.properties.connections ?? []).includes(
          `/${worker.id}"`
        )
      )
  )

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy) return
    const wrong = problemOf(fields)
    setProblem(wrong)
    if (!wrong) save.mutate(fields)
  }
  const error =
    problem ||
    (save.error instanceof ApiError && save.error.code === "conflict" && row
      ? "This machine changed meanwhile. Reload the page and try again."
      : save.error?.message)

  return (
    <form
      className="mt-6 max-w-2xl min-w-0"
      autoComplete="off"
      onSubmit={submit}
    >
      <fieldset disabled={busy} className="min-w-0 space-y-6">
        <FormField label="Name" htmlFor="machine-name">
          <Input
            id="machine-name"
            autoFocus={!row}
            maxLength={160}
            placeholder="Home server"
            value={fields.name}
            onChange={(event) => change({ name: event.target.value })}
          />
        </FormField>
        {!row && (
          <RowChoices
            legend="How Substrate reaches it"
            options={WAYS}
            value={fields.way}
            onChange={(way) => {
              setProblem("")
              change({ way })
            }}
          />
        )}
        {fields.way === "ssh" && (
          <>
            <div className="flex flex-wrap gap-4">
              <div className="min-w-0 flex-1 basis-52">
                <FormField label="Address" htmlFor="machine-host">
                  <Input
                    id="machine-host"
                    placeholder="server.example.com"
                    inputMode="url"
                    autoCapitalize="none"
                    autoCorrect="off"
                    spellCheck={false}
                    value={fields.host}
                    onChange={(event) => change({ host: event.target.value })}
                  />
                </FormField>
              </div>
              <div className="w-24">
                <FormField label="Port" htmlFor="machine-port">
                  <Input
                    id="machine-port"
                    inputMode="numeric"
                    value={fields.port}
                    onChange={(event) => change({ port: event.target.value })}
                  />
                </FormField>
              </div>
            </div>
            <FormField
              label="User"
              htmlFor="machine-user"
              help="An ordinary user, not root. Commands of agents have this user’s rights."
            >
              <Input
                id="machine-user"
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
                value={fields.user}
                onChange={(event) => change({ user: event.target.value })}
              />
            </FormField>
            <div className="space-y-3">
              {hasKeys || fields.key.from === "saved" ? (
                <SecretPicker
                  id="machine-key"
                  label="SSH key"
                  saved={saved}
                  choice={fields.key}
                  onChange={(key) => change({ key })}
                  proposed=""
                  accepts="ssh-key"
                />
              ) : (
                <div className="space-y-1.5 text-sm">
                  <p className="font-medium">SSH key</p>
                  <p className={quiet}>
                    You have none in Secrets yet. Substrate can make one for
                    you.
                  </p>
                </div>
              )}
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => setMakingKey(true)}
              >
                <KeyRoundIcon /> Make an SSH key
              </Button>
              {chosen && publicKeyOf(chosen) && (
                <AuthorizeKey
                  publicKey={publicKeyOf(chosen)}
                  user={fields.user.trim()}
                />
              )}
            </div>
          </>
        )}
        {fields.way === "worker" && !row && (
          <>
            {free.length > 0 && (
              <FormField label="Worker" htmlFor="machine-worker">
                <PropertyChoice
                  id="machine-worker"
                  label="Worker"
                  choices={[
                    { value: ANOTHER, label: "Another one" },
                    ...free.map((w) => ({ value: w.id, label: w.label })),
                  ]}
                  showValues={false}
                  value={fields.worker || ANOTHER}
                  onChange={(id) =>
                    change({ worker: id === ANOTHER ? "" : id })
                  }
                />
              </FormField>
            )}
            {!fields.worker && (
              <>
                <FormField label="Address" htmlFor="worker-url">
                  <Input
                    id="worker-url"
                    inputMode="url"
                    placeholder="https://worker.example.com/mcp"
                    autoCapitalize="none"
                    autoCorrect="off"
                    spellCheck={false}
                    value={fields.url}
                    onChange={(event) => change({ url: event.target.value })}
                  />
                </FormField>
                <SecretPicker
                  id="worker-token"
                  label="Token"
                  saved={saved}
                  choice={fields.token}
                  onChange={(token) => change({ token })}
                  proposed={`${fields.name.trim() || "Worker"} token`}
                />
              </>
            )}
          </>
        )}
        {row && fields.way !== "worker" && (
          <MoreOptions open={CLUSTER_SETTINGS.some((name) => cluster[name])}>
            <div>
              <h2 className="text-sm font-medium">Agent Substrate</h2>
              <p className={quiet + " mt-0.5"}>
                Where it is set up, the machine finds all of this by itself.
              </p>
            </div>
            {CLUSTER_SETTINGS.map((name) => (
              <FormField
                key={name}
                label={CLUSTER[name].label}
                htmlFor={`machine-${name}`}
                help={CLUSTER[name].help}
              >
                <Input
                  id={`machine-${name}`}
                  placeholder={CLUSTER[name].placeholder}
                  autoCapitalize="none"
                  autoCorrect="off"
                  spellCheck={false}
                  value={fields.cluster[name]}
                  onChange={(event) =>
                    change({
                      cluster: {
                        ...fields.cluster,
                        [name]: event.target.value,
                      },
                    })
                  }
                />
              </FormField>
            ))}
          </MoreOptions>
        )}
      </fieldset>
      {row && moved && (
        <Callout tone="warn" className="mt-5">
          Chats that work on {catalogLabel(row)} can’t go on after this change,
          and you can’t get to their drafts from a chat any more. The drafts’
          files stay on the machine. Publish first what you want to keep. New
          chats can start.
          {atStake.length > 0 &&
            ` The secrets of ${listWords(atStake.map(catalogLabel))} were saved for the machine as it is now, so you may have to save ${secretsWords(atStake.map(environmentSecrets))} again. The page of this machine says so.`}
        </Callout>
      )}
      {error && (
        <Callout tone="bad" className="mt-5">
          {error}
        </Callout>
      )}
      <div className="mt-6 flex flex-wrap justify-end gap-2 border-t pt-4">
        <Link
          className={buttonVariants({ variant: "outline" })}
          to={row ? "/sandboxes/machines/$id" : "/sandboxes/machines"}
          params={row && { id: row.id }}
          replace
        >
          Cancel
        </Link>
        <Button type="submit" disabled={busy}>
          {busy && <Spinner className="size-3.5" />}
          {row
            ? "Save"
            : fields.way === "agent"
              ? "Show the command"
              : fields.way === "ssh"
                ? "Connect"
                : "Add machine"}
        </Button>
      </div>
      {makingKey && (
        <SecretDialog
          state={{ what: "ssh" }}
          secrets={saved.secrets}
          onClose={() => setMakingKey(false)}
          onMade={(id) => change({ key: { from: "saved", id } })}
        />
      )}
    </form>
  )
}

/** What a machine needs until it answers, and where to go from there. */
function NewMachine({
  machine,
  command,
}: {
  machine: SubstrateRecord
  command?: string
}) {
  const install = useInstallCommand(machine.id, command)
  const name = catalogLabel(machine)
  const connected = machine.properties.status === "connected"
  const hardware = machineHardware(machine)
  return (
    <div className="mt-6 max-w-2xl min-w-0 space-y-6">
      {connected ? (
        <Callout tone="ok" className="space-y-1 p-4 text-sm" role="status">
          <p className="font-semibold">{name} is connected</p>
          {hardware && <p>{hardware}</p>}
        </Callout>
      ) : (
        <MachineState machine={machine} install={install} />
      )}
      <div className="flex flex-wrap items-center justify-end gap-2 border-t pt-4">
        <Link
          className={buttonVariants({ variant: "outline" })}
          to="/sandboxes/machines/$id"
          params={{ id: machine.id }}
          replace
        >
          {connected ? "Open the machine" : "Finish later"}
        </Link>
        {connected && (
          <Link
            className={buttonVariants()}
            to="/sandboxes/environments/new"
            search={{ machine: machine.id }}
          >
            Add an environment
          </Link>
        )}
      </div>
    </div>
  )
}

/** Adds or edits an environment on a machine: a repository, where its
 * commands run, and who may work there. A new one also takes its variables
 * and its token here, so that one save makes it ready to use. */

import { Fragment, useState, type FormEvent } from "react"
import { useQueryClient } from "@tanstack/react-query"
import { Link, useNavigate } from "@tanstack/react-router"

import { VariableList } from "@/components/agent/environment-variables"
import { Interrupts } from "@/components/machines/interrupts"
import { FormField, MoreOptions, RowChoices } from "@/components/machines/parts"
import { RepositoryForm } from "@/components/machines/repository-fields"
import { PropertyChoice } from "@/components/record/property-choice"
import { SecretPicker } from "@/components/secrets/secret-picker"
import { Button, buttonVariants } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { Input } from "@/components/ui/input"
import { Spinner } from "@/components/ui/spinner"
import { useGitHubAccounts } from "@/hooks/use-github-accounts"
import {
  secretProperties,
  settledVariables,
  useSavedSecrets,
} from "@/hooks/use-saved-secrets"
import { useSecretMutation } from "@/hooks/use-secret-mutation"
import { agentName } from "@/lib/agent-chat"
import { splitKind } from "@/lib/api/http"
import { createRecord, patchRecord } from "@/lib/api/records"
import { ApiError, type SubstrateRecord } from "@/lib/api/types"
import {
  ASSISTANT_AGENT,
  CODE_REPOSITORY_KIND,
  ENVIRONMENT_KIND,
  ENVIRONMENT_PROVIDER_KIND,
} from "@/lib/core-kinds"
import { variableProblems, type VariableRow } from "@/lib/environment-variables"
import { createEnvironment, letAgentWork } from "@/lib/machine-writes"
import {
  isMachine,
  machineRuntimes,
  machineStanding,
  RUNTIMES,
  sameSettings,
  type Runtime,
} from "@/lib/machines"
import {
  repositoryFields,
  repositoryProperties,
  type RepositoryFields,
} from "@/lib/repository-form"
import { catalogLabel, catalogText, type Catalog } from "@/lib/sandbox-catalog"
import { NOTHING_TYPED, writes, type SecretChoice } from "@/lib/secret-choice"
import { refId } from "@/lib/tools"

const quiet = "text-[13px] text-muted-foreground"
const link = "font-medium text-primary-text hover:underline"

/** Stands for a repository that this form makes. */
const NEW = "@new"
const NO_ACCOUNT = "@none"

const ABOUT: Record<Runtime, string> = {
  docker:
    "Each command runs in a container of its own, which holds only the code.",
  host: "Nothing contains a command there. It can do whatever the machine’s user can do.",
  agentsubstrate: "Each draft gets a sandbox of its own in your cluster.",
}

interface Fields {
  label: string
  repository: string
  newRepository: RepositoryFields
  machine: string
  runtime: Runtime | ""
  image: string
  packages: string
  network: boolean
  cpus: string
  memory: string
  variables: VariableRow[]
  isPrivate: boolean
  token: SecretChoice
  account: string
  moss: boolean
}

function numberText(value: unknown): string {
  return typeof value === "number" ? String(value) : ""
}

/** "example/shop" is called "shop" unless the owner says otherwise. */
function nameOf(repository: string): string {
  return repository.split("/").at(-1) ?? ""
}

/** The field that each setting comes from. */
const SOURCES = {
  image: "image",
  packages: "packages",
  network: "network",
  cpus: "cpus",
  memoryGiB: "memory",
  githubAccount: "account",
} as const

/** The settings to write. For the record `row`, which the form opened with
 * `before`, these are only the ones that were changed. */
function settingsOf(
  fields: Fields,
  runtime: Runtime,
  before: Fields,
  row?: SubstrateRecord
) {
  const cpus = fields.cpus.trim() ? Number(fields.cpus) : undefined
  const memory = fields.memory.trim() ? Number(fields.memory) : undefined
  if (cpus !== undefined && !(cpus >= 0.5 && cpus <= 256))
    throw new Error("Enter from 0.5 to 256 processors.")
  if (
    memory !== undefined &&
    !(Number.isInteger(memory) && memory >= 1 && memory <= 2048)
  )
    throw new Error("Enter the memory in whole GB, from 1 to 2048.")
  const packages = fields.packages.split(/[\s,]+/).filter(Boolean)
  const settings: Record<keyof typeof SOURCES, unknown> = {
    image: (runtime !== "host" && fields.image.trim()) || undefined,
    packages: packages.length ? packages : undefined,
    network: runtime !== "host" && fields.network ? true : undefined,
    cpus,
    memoryGiB: memory,
    githubAccount: fields.account || undefined,
  }
  const names = Object.keys(settings) as (keyof typeof SOURCES)[]
  return Object.fromEntries(
    names.flatMap((name): [string, unknown][] => {
      const value = settings[name]
      const stored = row?.properties[name]
      const from = SOURCES[name]
      if (row && runtime === before.runtime && fields[from] === before[from])
        return []
      if (JSON.stringify(value) === JSON.stringify(stored)) return []
      return [[name, value ?? null]]
    })
  )
}

export function EnvironmentForm({
  row: opened,
  catalog,
  machine: preferredMachine,
  repository: preferredRepository,
  assistant,
  onWorker,
}: {
  row?: SubstrateRecord
  catalog: Catalog
  /** The machine and repository to begin with. */
  machine?: string
  repository?: string
  /** The assistant is here to be let in. */
  assistant: boolean
  /** They chose a provider that is reached by worker address, whose
   * environments are set up another way. */
  onWorker?: (provider: string) => void
}) {
  const [row] = useState(opened)
  const client = useQueryClient()
  const navigate = useNavigate()
  const saved = useSavedSecrets()
  const github = useGitHubAccounts()
  const machines = catalog.providers.filter(isMachine)
  const isPaused = (p: SubstrateRecord) => p.properties.enabled !== true
  const { repositories } = catalog
  const [fields, setFields] = useState<Fields>(() => {
    const p = row?.properties
    const chosen = (rows: SubstrateRecord[], id?: string) =>
      rows.some((r) => r.id === id) ? id! : rows.length === 1 ? rows[0].id : ""
    const packages = p?.packages
    return {
      label: catalogText(row, "label"),
      repository: row
        ? (refId(p?.codeRepository) ?? "")
        : repositories.length
          ? chosen(repositories, preferredRepository)
          : NEW,
      newRepository: repositoryFields(),
      machine: row
        ? (refId(p?.environmentProvider) ?? "")
        : chosen(
            machines.filter((m) => !isPaused(m)),
            preferredMachine
          ),
      runtime: catalogText(row, "runtime") as Runtime | "",
      image: catalogText(row, "image"),
      packages: Array.isArray(packages) ? packages.join(" ") : "",
      network: p?.network === true,
      cpus: numberText(p?.cpus),
      memory: numberText(p?.memoryGiB),
      variables: [],
      isPrivate: false,
      token: NOTHING_TYPED,
      account: catalogText(row, "githubAccount"),
      moss: assistant,
    }
  })
  const [before] = useState(fields)
  const [problem, setProblem] = useState("")
  const [attempted, setAttempted] = useState(false)
  // With one account there is nothing to choose, unless they chose none.
  const [touchedAccount, setTouchedAccount] = useState(!!row)
  const account =
    touchedAccount || github.accounts.length !== 1
      ? fields.account
      : github.accounts[0].id
  const change = (part: Partial<Fields>) => {
    setProblem("")
    setFields((held) => ({ ...held, ...part }))
  }

  const machine = machines.find((m) => m.id === fields.machine)
  const reported = machineRuntimes(machine)
  const missing = reported.length
    ? RUNTIMES.filter(
        ({ id }) => !reported.some((r) => r.id === id && r.available)
      )
    : []
  const offered = RUNTIMES.filter(
    ({ id }) =>
      reported.some((r) => r.id === id && r.available) ||
      // A machine that has not reported yet will most likely have Docker.
      (!reported.length && id === "docker") ||
      (row && id === fields.runtime)
  )
  const runtime = offered.some((r) => r.id === fields.runtime)
    ? fields.runtime
    : (offered[0]?.id ?? "")
  // A sandbox in a cluster has to fit one of its workers.
  const fits = runtime === "agentsubstrate"
  const repository = repositories.find((r) => r.id === fields.repository)
  const slug =
    fields.repository === NEW
      ? fields.newRepository.address
          .trim()
          .replace(/\/$/, "")
          .replace(/\.git$/, "")
      : catalogText(repository, "repository")
  const label = fields.label.trim() || nameOf(slug)
  const pausedMachines = catalog.providers.filter(isPaused)
  // The server takes no working environment on a paused machine.
  const machinePaused =
    !!machine && isPaused(machine) && row?.properties.enabled !== false
  const moved = !!row && fields.machine !== before.machine
  const interrupts =
    !!row &&
    (moved ||
      fields.repository !== before.repository ||
      runtime !== before.runtime ||
      account !== before.account)

  const save = useSecretMutation({
    mutationKey: ["environment"],
    mutationFn: async (input: Fields & { runtime: Runtime }) => {
      const settings = settingsOf(input, input.runtime, before, row)
      let repo = input.repository
      if (repo === NEW) {
        const { authority, pkg, name } = splitKind(CODE_REPOSITORY_KIND)
        const made = await createRecord(authority, pkg, name, {
          properties: repositoryProperties(input.newRepository),
        })
        repo = made.id
        await client.invalidateQueries({
          queryKey: ["records", [CODE_REPOSITORY_KIND]],
        })
        // Trying again uses it instead of making another.
        change({ repository: repo })
      }
      const properties: Record<string, unknown> = { ...settings }
      if (!row || repo !== before.repository)
        properties.codeRepository = `${CODE_REPOSITORY_KIND}/${repo}`
      if (!row || input.machine !== before.machine)
        properties.environmentProvider = `${ENVIRONMENT_PROVIDER_KIND}/${input.machine}`
      if (!row || input.runtime !== before.runtime)
        properties.runtime = input.runtime
      if (row) {
        if (input.label !== before.label) properties.label = input.label
        if (!Object.keys(properties).length) return row.id
        const now = catalog.environments.find((e) => e.id === row.id) ?? row
        const { authority, pkg, name } = splitKind(ENVIRONMENT_KIND)
        await patchRecord(authority, pkg, name, row.id, {
          properties,
          ifVersion: sameSettings(now, row) ? now.version : row.version,
        })
        return row.id
      }
      const variables = await settledVariables(
        input.variables,
        saved,
        (key, secret) =>
          setFields((held) => ({
            ...held,
            variables: held.variables.map((v) =>
              v.key === key ? { ...v, secret } : v
            ),
          }))
      )
      if (variables.length) properties.variables = variables
      if (input.isPrivate)
        Object.assign(
          properties,
          secretProperties(
            "checkoutToken",
            await saved.settle(
              input.token,
              `${input.label} repository token`,
              (token) => change({ token })
            )
          )
        )
      const made = await createEnvironment(
        input.label,
        [...catalog.environments, ...catalog.workers].map((r) => r.id),
        { ...properties, lifecycle: "ondemand", enabled: true }
      )
      // The environment's page says who may use it, and offers this again.
      if (input.moss)
        await letAgentWork(ASSISTANT_AGENT, made.id).catch(() => {})
      return made.id
    },
    onSuccess: async (id) => {
      await client.invalidateQueries({ queryKey: ["records"] })
      void navigate({
        to: "/sandboxes/environments/$id",
        params: { id },
        replace: true,
      })
    },
  })

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (save.isPending) return
    setAttempted(true)
    let wrong = ""
    if (!fields.repository) wrong = "Choose a repository."
    else if (!machine) wrong = "Choose a machine."
    else if (machinePaused)
      wrong = `${catalogLabel(machine)} is paused. Resume it first.`
    else if (!runtime)
      wrong = `Nothing can run on ${catalogLabel(machine)} yet.`
    else if (variableProblems(fields.variables).size)
      wrong = "Look at the variables again."
    else if (fields.isPrivate && !writes(fields.token))
      wrong = "Choose a token for the private repository."
    else if (
      fields.isPrivate &&
      fields.token.from === "typed" &&
      !/^[A-Za-z0-9._-]{16,4096}$/.test(fields.token.value.trim())
    )
      wrong = "Enter a valid GitHub token without spaces."
    else
      try {
        if (fields.repository === NEW)
          repositoryProperties(fields.newRepository)
        if (!label) wrong = "Give the environment a name."
      } catch (error) {
        wrong = error instanceof Error ? error.message : String(error)
      }
    setProblem(wrong)
    if (!wrong && runtime) save.mutate({ ...fields, label, account, runtime })
  }

  const problems = attempted
    ? variableProblems(fields.variables)
    : new Map<number | "", string>()
  const error =
    problem ||
    (save.error instanceof ApiError && save.error.code === "conflict" && row
      ? "This environment changed meanwhile. Reload the page and try again."
      : save.error?.message)

  return (
    <form
      className="mt-6 max-w-2xl min-w-0"
      autoComplete="off"
      onSubmit={submit}
    >
      <fieldset disabled={save.isPending} className="min-w-0 space-y-6">
        <div className="space-y-4">
          {repositories.length > 0 && (
            <FormField
              label="Repository"
              htmlFor="environment-repository"
              help={
                repository &&
                [
                  `Branch ${catalogText(repository, "base")}`,
                  catalogText(repository, "directory") !== "." &&
                    `folder ${catalogText(repository, "directory")}`,
                ]
                  .filter(Boolean)
                  .join(", ")
              }
            >
              <PropertyChoice
                id="environment-repository"
                label="Repository"
                showValues={false}
                placeholder="Choose a repository"
                choices={[
                  ...repositories.map((r) => ({
                    value: r.id,
                    label: catalogLabel(r),
                  })),
                  ...(row ? [] : [{ value: NEW, label: "Another one…" }]),
                ]}
                value={fields.repository}
                onChange={(id) => change({ repository: id })}
              />
            </FormField>
          )}
          {fields.repository === NEW && (
            <div
              className={
                repositories.length
                  ? "rounded-surface border bg-background p-4"
                  : undefined
              }
            >
              <RepositoryForm
                id="new-repository"
                fields={fields.newRepository}
                onChange={(part) =>
                  change({
                    newRepository: { ...fields.newRepository, ...part },
                  })
                }
              />
            </div>
          )}
        </div>
        <FormField
          label="Machine"
          htmlFor="environment-machine"
          help={
            pausedMachines.length > 0 && (
              <>
                Paused, so not offered here:{" "}
                {pausedMachines.map((p, i) => (
                  <Fragment key={p.id}>
                    {i > 0 && ", "}
                    <Link
                      className={link}
                      to="/sandboxes/machines/$id"
                      params={{ id: p.id }}
                    >
                      {catalogLabel(p)}
                    </Link>
                  </Fragment>
                ))}
                .
              </>
            )
          }
        >
          <PropertyChoice
            id="environment-machine"
            label="Machine"
            showValues={false}
            placeholder="Choose a machine"
            choices={catalog.providers
              .filter(
                (p) =>
                  (isMachine(p) || onWorker) &&
                  (!isPaused(p) || p.id === fields.machine)
              )
              .map((p) => {
                const { word } = machineStanding(p)
                return {
                  value: p.id,
                  label: catalogLabel(p),
                  hint: isMachine(p)
                    ? word === "Connected"
                      ? undefined
                      : word
                    : "Set up by hand",
                }
              })}
            value={fields.machine}
            onChange={(id) =>
              machines.some((m) => m.id === id)
                ? change({ machine: id })
                : onWorker?.(id)
            }
          />
        </FormField>
        {machinePaused && (
          <Callout tone="warn">
            {catalogLabel(machine)} is paused. Resume it first, then save this.
          </Callout>
        )}
        {machine &&
          !isPaused(machine) &&
          machine.properties.status !== "connected" && (
            <Callout tone="warn">
              {catalogLabel(machine)} is not connected. You can add the
              environment now. It gets ready once the machine connects.
            </Callout>
          )}
        {machine &&
          (offered.length ? (
            <RowChoices
              legend="Where commands run"
              options={offered.map(({ id, label }) => ({
                value: id,
                label,
                help: ABOUT[id],
              }))}
              value={runtime}
              onChange={(next) => change({ runtime: next })}
            />
          ) : (
            <Callout tone="warn">
              Nothing can run on {catalogLabel(machine)} yet.
            </Callout>
          ))}
        {machine && missing.length > 0 && (
          <ul className={quiet + " -mt-3 space-y-1 [overflow-wrap:anywhere]"}>
            {missing.map(({ id, label, needs }) => (
              <li key={id}>
                <span className="font-medium">{label}</span> doesn’t work on{" "}
                {catalogLabel(machine)} yet.{" "}
                {reported.find((r) => r.id === id)?.detail || needs}
              </li>
            ))}
          </ul>
        )}
        <FormField label="Name" htmlFor="environment-label">
          <Input
            id="environment-label"
            maxLength={160}
            placeholder={nameOf(slug) || "shop"}
            value={fields.label}
            onChange={(event) => change({ label: event.target.value })}
          />
        </FormField>
        <MoreOptions>
          {runtime !== "host" && (
            <FormField
              label="Image"
              htmlFor="environment-image"
              help="The container image to start from. Substrate’s own has the common tools."
            >
              <Input
                id="environment-image"
                placeholder="Substrate’s own"
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
                value={fields.image}
                onChange={(event) => change({ image: event.target.value })}
              />
            </FormField>
          )}
          {runtime && (
            <FormField
              label="System packages"
              htmlFor="environment-packages"
              help={`Installed ${runtime === "host" ? "on the machine itself" : "in the image"}, with spaces between them.`}
            >
              <Input
                id="environment-packages"
                placeholder="postgresql ffmpeg"
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
                value={fields.packages}
                onChange={(event) => change({ packages: event.target.value })}
              />
            </FormField>
          )}
          {runtime !== "host" && (
            <CheckRow
              checked={fields.network}
              onChange={(network) => change({ network })}
              label="Commands can reach the internet"
              help={`${runtime === "agentsubstrate" ? "Public sites over HTTP and HTTPS. " : ""}Setting up always can. Turn this on if tests need it.`}
            />
          )}
          <div className="flex flex-wrap gap-4">
            <div className="w-36">
              <FormField label="Processors" htmlFor="environment-cpus">
                <Input
                  id="environment-cpus"
                  inputMode="decimal"
                  placeholder={fits ? "What fits" : "Half of them"}
                  value={fields.cpus}
                  onChange={(event) => change({ cpus: event.target.value })}
                />
              </FormField>
            </div>
            <div className="w-36">
              <FormField label="Memory in GB" htmlFor="environment-memory">
                <Input
                  id="environment-memory"
                  inputMode="numeric"
                  placeholder={fits ? "What fits" : "Half of it"}
                  value={fields.memory}
                  onChange={(event) => change({ memory: event.target.value })}
                />
              </FormField>
            </div>
          </div>
          <p className={quiet + " -mt-2"}>The most that one command gets.</p>
        </MoreOptions>
        {!row && saved.supported && (
          <div className="border-t pt-5">
            <h2 className="text-sm font-medium">Variables (optional)</h2>
            <p className={quiet + " mt-0.5 mb-3"}>
              Commands here get these as environment variables, so the agent can
              read them.
            </p>
            <VariableList
              rows={fields.variables}
              saved={saved}
              problem={(variable) => problems.get(variable.key)}
              onChange={(update) => {
                setProblem("")
                setFields((held) => ({
                  ...held,
                  variables: update(held.variables),
                }))
              }}
            />
            {problems.get("") && (
              <p role="alert" className="mt-2 text-[13px] text-destructive">
                {problems.get("")}
              </p>
            )}
          </div>
        )}
        <div className="space-y-5 border-t pt-5">
          {!row && (
            <div className="space-y-3">
              <CheckRow
                checked={fields.isPrivate}
                onChange={(isPrivate) => change({ isPrivate })}
                label="The repository is private"
                help="Then the machine needs a GitHub token that can read it."
              />
              {fields.isPrivate && (
                <div className="pl-7">
                  <SecretPicker
                    id="environment-token"
                    label="Read-only GitHub token"
                    help="Only Substrate’s program on the machine gets it, to fetch the code. Commands and agents don’t."
                    saved={saved}
                    choice={fields.token}
                    onChange={(token) => change({ token })}
                    proposed={`${label || "Shop"} repository token`}
                  />
                </div>
              )}
            </div>
          )}
          <FormField
            label="GitHub account for pull requests"
            htmlFor="environment-account"
            help={
              github.failed ? (
                <>
                  Couldn’t load the accounts.{" "}
                  <button
                    type="button"
                    className={link + " cursor-pointer"}
                    onClick={github.refetch}
                  >
                    Try again
                  </button>
                </>
              ) : !github.pending && !github.accounts.length ? (
                <>
                  None is connected.{" "}
                  <Link className={link} to="/providers">
                    Connect GitHub
                  </Link>{" "}
                  to let agents open pull requests that you approve.
                </>
              ) : (
                "Opens the pull requests that you approve."
              )
            }
          >
            <PropertyChoice
              id="environment-account"
              label="GitHub account"
              showValues={false}
              disabled={!github.accounts.length && !account}
              choices={[
                { value: NO_ACCOUNT, label: "No pull requests" },
                ...github.accounts.map((a) => ({
                  value: a.id,
                  label: a.label,
                })),
                ...(account && !github.accounts.some((a) => a.id === account)
                  ? [{ value: account, label: "The saved account" }]
                  : []),
              ]}
              value={account || NO_ACCOUNT}
              onChange={(id) => {
                setTouchedAccount(true)
                change({ account: id === NO_ACCOUNT ? "" : id })
              }}
            />
          </FormField>
        </div>
        {!row && assistant && (
          <div className="border-t pt-5">
            <CheckRow
              checked={fields.moss}
              onChange={(moss) => change({ moss })}
              label={`${agentName(ASSISTANT_AGENT)} may use it`}
              help={`${agentName(ASSISTANT_AGENT)} works in drafts and runs commands here. It asks you before it opens a pull request.`}
            />
          </div>
        )}
      </fieldset>
      {interrupts && (
        <Interrupts
          className="mt-5"
          machine={
            moved
              ? catalogLabel(
                  machines.find((m) => m.id === before.machine) ?? row
                )
              : undefined
          }
        />
      )}
      {error && (
        <Callout tone="bad" className="mt-5">
          {error}
        </Callout>
      )}
      <div className="mt-6 flex flex-wrap justify-end gap-2 border-t pt-4">
        <Link
          className={buttonVariants({ variant: "outline" })}
          to={row ? "/sandboxes/environments/$id" : "/sandboxes/environments"}
          params={row && { id: row.id }}
          replace
        >
          Cancel
        </Link>
        <Button type="submit" disabled={save.isPending}>
          {save.isPending && <Spinner className="size-3.5" />}
          {row ? "Save" : "Add environment"}
        </Button>
      </div>
    </form>
  )
}

function CheckRow({
  checked,
  onChange,
  label,
  help,
}: {
  checked: boolean
  onChange: (checked: boolean) => void
  label: string
  help: string
}) {
  return (
    <label className="flex cursor-pointer items-start gap-3 text-sm">
      <input
        type="checkbox"
        className="mt-0.5 size-4 shrink-0"
        checked={checked}
        onChange={(event) => onChange(event.target.checked)}
      />
      <span className="min-w-0">
        <span className="font-medium">{label}</span>
        <span className="mt-0.5 block text-[13px] text-muted-foreground">
          {help}
        </span>
      </span>
    </label>
  )
}

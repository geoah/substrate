/** One environment's own page: what it is, its variables, the key or token
 * that reads its private repository and the GitHub account that publishes. */

import { useState, type FormEvent, type ReactNode } from "react"
import { useQueryClient } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"

import { EnvironmentVariables } from "@/components/agent/environment-variables"
import { RepositorySummary } from "@/components/agent/repository-summary"
import { Facts } from "@/components/identity/facts"
import { SectionHead } from "@/components/identity/section-head"
import { Interrupts } from "@/components/machines/interrupts"
import {
  DeployKey,
  RepositoryCredential,
} from "@/components/machines/repository-key"
import { Button } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { ConfirmDialog } from "@/components/ui/confirm-dialog"
import { Spinner } from "@/components/ui/spinner"
import { useRepositoryKeys } from "@/hooks/use-repository-keys"
import { secretProperties, useSavedSecrets } from "@/hooks/use-saved-secrets"
import { useSecretMutation } from "@/hooks/use-secret-mutation"
import { splitKind } from "@/lib/api/http"
import { patchRecord } from "@/lib/api/records"
import { ApiError, type SubstrateRecord } from "@/lib/api/types"
import { ENVIRONMENT_KIND } from "@/lib/core-kinds"
import { environmentNeeds } from "@/lib/machines"
import { chosenKey, tokenProblem } from "@/lib/repository-key"
import {
  catalogLabel,
  catalogText,
  checkoutTarget,
  githubCloneUrl,
  machineOf,
  runtimeName,
  type Catalog,
} from "@/lib/sandbox-catalog"
import {
  NOTHING_TYPED,
  storedChoice,
  writes,
  type SecretChoice,
} from "@/lib/secret-choice"
import { heldValue, SecretNameError } from "@/lib/secrets"
import { refId } from "@/lib/tools"

const quiet = "text-[13px] text-muted-foreground"
const link = "font-medium text-primary-text hover:underline"

export function EnvironmentDetails({
  env,
  catalog,
}: {
  env: SubstrateRecord
  catalog: Catalog
}) {
  const [tokenOpen, setTokenOpen] = useState(false)
  const worker = catalog.workers.find((w) => w.id === env.id)
  const provider = catalog.providers.find(
    (p) => p.id === refId(env.properties.environmentProvider)
  )
  const facts: Array<[string, ReactNode]> = [
    [
      "Runs on",
      provider ? (
        <>
          {catalogLabel(provider)}, {runtimeName(provider)}
        </>
      ) : (
        runtimeName(env)
      ),
    ],
    [
      "Connection",
      worker ? (
        <Link
          className={link}
          to="/providers/mcp/$id"
          params={{ id: worker.id }}
          hash="authentication"
        >
          {worker.label}
        </Link>
      ) : (
        "Missing"
      ),
    ],
    ["Repository", <RepositorySummary key="repository" row={env} />],
  ]
  return (
    <>
      <div className="mt-6">
        <Facts rows={facts} />
      </div>
      <EnvironmentVariables
        env={env}
        worker={worker}
        needed={environmentNeeds(env).includes("variables")}
      />
      {!!(
        env.properties.codeRepository ||
        env.properties.repository ||
        env.properties.checkoutBinding
      ) && (
        <>
          <RepositoryAccess
            env={env}
            catalog={catalog}
            open={tokenOpen}
            onOpenChange={setTokenOpen}
          />
          <PullRequests env={env} />
        </>
      )}
    </>
  )
}

export function PullRequests({ env }: { env: SubstrateRecord }) {
  const linked = !!env.properties.githubAccount
  return (
    <section aria-labelledby="environment-pulls">
      <SectionHead
        id="environment-pulls"
        title="Pull requests"
        actions={
          <Link
            className={"text-[13px] " + link}
            to="/sandboxes/environments/$id/edit"
            params={{ id: env.id }}
            hash="environment-account"
          >
            {linked ? "Change account" : "Choose account"}
          </Link>
        }
      />
      <p className={quiet}>
        {linked
          ? "A GitHub account is linked. Substrate uses it for the pull requests you approve and to follow their checks."
          : "No GitHub account yet, so agents can’t open a pull request from here. Choose one."}
      </p>
    </section>
  )
}

/** What a new key or token depends on. Anything else about an environment can change
 * under an open form. */
function tokenBasis(env: SubstrateRecord): string {
  const { checkoutBinding, checkoutToken, checkoutTokenFrom } = env.properties
  return JSON.stringify([
    catalogText(env, "repository"),
    checkoutBinding ?? null,
    !!checkoutToken,
    refId(checkoutTokenFrom) ?? null,
    environmentNeeds(env).includes("token"),
  ])
}

/** The key or token that fetches a private repository. Saving it is the owner's
 * word that the worker shown may have it, so the binding they saw goes with
 * the write. */
export function RepositoryAccess({
  env,
  catalog,
  open,
  onOpenChange: setOpen,
}: {
  env: SubstrateRecord
  catalog: Catalog
  /** The form for another one is open. */
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const client = useQueryClient()
  const saved = useSavedSecrets()
  const serverKeys = useRepositoryKeys()
  const current = checkoutTarget(env, catalog)
  // What the page said when it opened. A worker that changes under an open
  // form must be read again before it gets a key or token.
  const [target, setTarget] = useState(current)
  const [seen, setSeen] = useState(env)
  const binding = catalogText(env, "checkoutBinding")
  // The server itself keeps the credential with an environment on a machine.
  const onMachine = !!machineOf(env, catalog)
  const reader = onMachine ? "Substrate’s program on the machine" : "the worker"
  const set = onMachine
    ? !!(env.properties.checkoutToken || env.properties.checkoutTokenFrom)
    : !!binding
  const stale = onMachine
    ? set && environmentNeeds(env).includes("token")
    : !!binding &&
      binding !== catalog.workers.find((w) => w.id === env.id)?.grantBinding
  const workerChanged =
    typeof target !== "string" &&
    (typeof current === "string" ||
      current.binding !== target.binding ||
      current.origin !== target.origin ||
      current.worker !== target.worker)
  const proposed = `${catalogLabel(env)} repository token`
  const [removing, setRemoving] = useState(false)
  // The server takes a new worker only together with a credential, and it can't
  // give back the one stored here, so that one can't be chosen again.
  const opening = (): SecretChoice => {
    const stored = storedChoice(env, "checkoutToken")
    return stale && stored.from === "kept" ? NOTHING_TYPED : stored
  }
  const [choice, setChoice] = useState(opening)
  const stored = storedChoice(env, "checkoutToken")
  // The server ties a chat to the credential it began with.
  const interrupts =
    choice.from === "saved"
      ? stored.from !== "saved" || stored.id !== choice.id
      : writes(choice)
  const [error, setError] = useState("")
  const keys = serverKeys && typeof target !== "string" && target.keys
  const either = keys ? "key or token" : "token"
  // Of a key that the server made, its public half is known. A value that was
  // pasted can be either.
  const publicKey = chosenKey(stored, saved.secrets)
  const setNoun = publicKey ? "SSH key" : either

  const write = useSecretMutation({
    mutationKey: ["checkout-token", env.id],
    mutationFn: async (next: SecretChoice | null) => {
      const { authority, pkg, name } = splitKind(ENVIRONMENT_KIND)
      const properties =
        next && typeof target !== "string"
          ? {
              ...(onMachine ? {} : { checkoutBinding: target.binding }),
              ...secretProperties(
                "checkoutToken",
                await saved.settle(next, proposed, setChoice)
              ),
            }
          : {
              checkoutBinding: null,
              checkoutToken: null,
              ...(saved.supported ? { checkoutTokenFrom: null } : {}),
            }
      return patchRecord(authority, pkg, name, env.id, {
        ifVersion: env.version,
        properties,
      })
    },
    onSuccess: async () => {
      setOpen(false)
      setRemoving(false)
      setChoice(opening())
      await client.invalidateQueries({ queryKey: ["records"] })
    },
    onError: (cause) => {
      if (cause instanceof SecretNameError) {
        setError(cause.message)
        return
      }
      if (cause instanceof ApiError && cause.code === "conflict") {
        // The next try is made against what the environment is by then.
        void client.invalidateQueries({ queryKey: ["records"] })
        setError(
          "This environment changed meanwhile. Look at it again, then try once more."
        )
        return
      }
      setChoice((held) =>
        held.from === "typed" ? { ...held, value: "" } : held
      )
      // The server's own words could repeat a value, so they are shown where
      // only a reference was sent.
      setError(
        choice.from === "saved" && cause instanceof ApiError
          ? `Couldn’t save it: ${cause.message}`
          : "Couldn’t save the token. Check the worker and try again."
      )
    },
  })

  const tokenChanged = !write.isPending && tokenBasis(env) !== tokenBasis(seen)
  const changed = workerChanged || tokenChanged
  if (!open && !removing && env.version !== seen.version) {
    setSeen(env)
    setTarget(current)
    setChoice(opening())
    setError("")
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (write.isPending || changed || typeof target === "string") return
    setError("")
    if (choice.from === "kept") {
      setOpen(false)
      return
    }
    if (!writes(choice)) {
      setError(keys ? "Choose an SSH key or enter a token." : "Enter a token.")
      return
    }
    const problem = tokenProblem(choice, keys)
    if (problem) {
      setError(problem)
      return
    }
    write.mutate(choice)
  }

  return (
    <section aria-labelledby="repository-access">
      <SectionHead
        id="repository-access"
        title="Private repository access"
        actions={
          !open && (
            <>
              {set && (
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => setRemoving(true)}
                >
                  Remove {setNoun}
                </Button>
              )}
              {typeof target !== "string" && (
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => setOpen(true)}
                >
                  {set ? `Change ${either}` : `Choose ${either}`}
                </Button>
              )}
            </>
          )
        }
      />
      <p className={quiet}>
        {set
          ? stale
            ? onMachine
              ? `The ${setNoun} set here isn’t sent until you save it again.`
              : `The worker changed since you chose the ${setNoun}, so it doesn’t get it. Choose it again or remove it.`
            : `${setNoun === "SSH key" ? "An" : "A"} ${setNoun} is set. Only ` +
              reader +
              " gets it, to fetch the code. Commands and agents don’t."
          : `A private repository needs ${keys ? "an SSH key or a GitHub token" : "a GitHub token"} that can read it. Only ` +
            reader +
            " gets it, to fetch the code. Commands and agents don’t."}
      </p>
      {typeof target === "string" && (
        <p className={quiet + " mt-1"}>{target}</p>
      )}
      {!open &&
        publicKey &&
        onMachine &&
        catalogText(env, "status") !== "ready" && (
          <div className="mt-3">
            <DeployKey
              publicKey={publicKey}
              repository={catalogText(env, "repository")}
            />
          </div>
        )}
      {open && typeof target !== "string" && (
        <form
          autoComplete="off"
          onSubmit={submit}
          className="mt-3 space-y-4 rounded-surface border bg-background p-4 [overflow-wrap:anywhere]"
        >
          <RepositoryCredential
            id="checkout-token"
            keys={keys}
            repository={catalogText(env, "repository")}
            help={
              keys
                ? undefined
                : `Let the token only read ${githubCloneUrl(catalogText(env, "repository"))}.`
            }
            saved={saved}
            choice={choice}
            onChange={setChoice}
            proposed={proposed}
            kept={
              env.properties.checkoutToken && !stale
                ? `The ${either} saved here`
                : undefined
            }
            held={stale ? undefined : heldValue(env, "checkoutToken")}
            disabled={write.isPending || changed}
          />
          <p className={quiet}>
            Substrate sends it to <strong>{target.worker}</strong>
            {target.origin && (
              <>
                {" "}
                at <strong>{target.origin}</strong>
              </>
            )}
            . Go on only if you trust that {onMachine ? "machine" : "worker"}.
          </p>
          {interrupts && !changed && <Interrupts />}
          {changed ? (
            <Callout tone="warn">
              {workerChanged
                ? "The worker changed. Reload this page to look at it again."
                : `The ${either} or the repository changed meanwhile. Reload this page to look at it again.`}
            </Callout>
          ) : (
            error && <Callout tone="bad">{error}</Callout>
          )}
          <div className="flex justify-end gap-2">
            <Button
              type="button"
              variant="outline"
              disabled={write.isPending}
              onClick={() => {
                setOpen(false)
                setError("")
                setChoice(opening())
              }}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={write.isPending || changed}>
              {write.isPending && <Spinner className="size-3.5" />}
              {keys ? "Save" : "Save token"}
            </Button>
          </div>
        </form>
      )}
      <ConfirmDialog
        open={removing}
        title={`Remove the ${setNoun}?`}
        consequence={`Substrate stops using it to fetch this repository, so a private one can’t be fetched any more. The ${setNoun} itself stays valid until you delete it in GitHub.`}
        confirm={`Remove ${setNoun}`}
        destructive
        pending={write.isPending}
        error={error}
        onConfirm={() => write.mutate(null)}
        onClose={() => {
          setRemoving(false)
          setError("")
        }}
      >
        <Interrupts act="remove it" />
      </ConfirmDialog>
    </section>
  )
}

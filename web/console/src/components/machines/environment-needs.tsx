/** What an owner has to save again before commands run in an environment,
 * with the button that does it. The server names it in the environment's
 * `needs`. */

import { useQueryClient } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"

import { Button, buttonVariants } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { Spinner } from "@/components/ui/spinner"
import { useRepositoryKeys } from "@/hooks/use-repository-keys"
import { settledVariables, useSavedSecrets } from "@/hooks/use-saved-secrets"
import { useSecretMutation } from "@/hooks/use-secret-mutation"
import { splitKind } from "@/lib/api/http"
import { patchRecord } from "@/lib/api/records"
import { ApiError, type SubstrateRecord } from "@/lib/api/types"
import { ENVIRONMENT_KIND } from "@/lib/core-kinds"
import { variableRows } from "@/lib/environment-variables"
import {
  environmentNeeds,
  secretsWords,
  type EnvironmentSecret,
} from "@/lib/machines"
import { chosenKey } from "@/lib/repository-key"
import { catalogLabel } from "@/lib/sandbox-catalog"
import { storedChoice } from "@/lib/secret-choice"
import { secretRef } from "@/lib/secrets"

const link = "font-medium text-primary-text hover:underline"

/** The environments of a machine that need their owner, each with a link to
 * the page that settles it. */
export function NeedsList({
  environments,
}: {
  environments: readonly SubstrateRecord[]
}) {
  const waiting = environments.filter((env) => environmentNeeds(env).length)
  if (!waiting.length) return null
  return (
    <Callout tone="warn" className="space-y-2 p-4 text-sm">
      <p className="font-semibold">
        {waiting.length === 1
          ? "An environment needs you"
          : `${waiting.length} environments need you`}
      </p>
      <p>Save this again before commands can run there:</p>
      <ul className="space-y-1">
        {waiting.map((env) => (
          <li key={env.id}>
            <Link
              className={link}
              to="/sandboxes/environments/$id"
              params={{ id: env.id }}
            >
              {catalogLabel(env)}
            </Link>
            : {secretsWords([environmentNeeds(env)])}
          </li>
        ))}
      </ul>
    </Callout>
  )
}

export function EnvironmentNeeds({
  env,
  machine,
  said,
  onEnterToken,
}: {
  env: SubstrateRecord
  machine: SubstrateRecord
  /** The text above says already what is needed. */
  said: boolean
  /** Opens the form for the key or token on this page. */
  onEnterToken: () => void
}) {
  const client = useQueryClient()
  const saved = useSavedSecrets()
  const needs = environmentNeeds(env)
  const token = storedChoice(env, "checkoutToken")
  const keys = useRepositoryKeys()
  const noun = chosenKey(token, saved.secrets)
    ? "SSH key"
    : keys
      ? "key or token"
      : "token"
  const again = useSecretMutation({
    mutationKey: ["save-again", env.id],
    mutationFn: async (what: EnvironmentSecret) => {
      const { authority, pkg, name } = splitKind(ENVIRONMENT_KIND)
      return patchRecord(authority, pkg, name, env.id, {
        ifVersion: env.version,
        properties:
          what === "variables"
            ? {
                variables: await settledVariables(
                  variableRows(env),
                  saved,
                  () => {}
                ),
              }
            : {
                checkoutTokenFrom:
                  token.from === "saved" ? secretRef(token.id) : null,
              },
      })
    },
    onSuccess: () => client.invalidateQueries({ queryKey: ["records"] }),
    onError: () => void client.invalidateQueries({ queryKey: ["records"] }),
  })
  if (!needs.length) return null
  // What is saved now would count for the machine as it was before.
  if (machine.properties.status === "confirm")
    return (
      <p>
        Confirm the key of{" "}
        <Link
          className={link}
          to="/sandboxes/machines/$id"
          params={{ id: machine.id }}
        >
          {catalogLabel(machine)}
        </Link>{" "}
        first. Then save {secretsWords([needs])} again.
      </p>
    )
  return (
    <div className="space-y-3">
      {!said && (
        <p>Save {secretsWords([needs])} again before commands can run here.</p>
      )}
      <div className="flex flex-wrap gap-2">
        {needs.includes("variables") && (
          <Button
            size="sm"
            disabled={again.isPending}
            onClick={() => again.mutate("variables")}
          >
            {again.isPending && <Spinner className="size-3.5" />}
            Save variables again
          </Button>
        )}
        {needs.includes("token") &&
          (token.from === "saved" ? (
            <Button
              size="sm"
              disabled={again.isPending}
              onClick={() => again.mutate("token")}
            >
              {again.isPending && <Spinner className="size-3.5" />}
              Save {noun} again
            </Button>
          ) : (
            <Link
              className={buttonVariants({ size: "sm" })}
              to="/sandboxes/environments/$id"
              params={{ id: env.id }}
              hash="repository-access"
              replace
              onClick={onEnterToken}
            >
              Enter token again
            </Link>
          ))}
      </div>
      {again.error && (
        <Callout tone="bad">
          {again.error instanceof ApiError && again.error.code === "conflict"
            ? "This environment changed meanwhile. Try again."
            : `Couldn’t save it: ${again.error.message}`}
        </Callout>
      )}
    </div>
  )
}

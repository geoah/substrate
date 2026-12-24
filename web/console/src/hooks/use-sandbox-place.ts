/** Where a sandbox runs its commands, for the chat's cards and its line. */

import { useQuery } from "@tanstack/react-query"

import { environmentsQueryOptions } from "@/lib/api/agents"
import { sandboxPlace, type SandboxPlace } from "@/lib/sandbox-catalog"

/** Undefined until the environment is read, and where it is gone. */
export function useSandboxPlace(
  environmentId: string | undefined
): SandboxPlace | undefined {
  const environments = useQuery(
    environmentsQueryOptions(Boolean(environmentId), true)
  )
  const environment = environments.data?.records.find(
    (r) => r.id === environmentId
  )
  return environment && sandboxPlace(environment, environments.data?.included)
}

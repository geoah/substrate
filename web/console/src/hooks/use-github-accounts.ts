/** The GitHub accounts connected here, which can open the pull requests of
 * an environment. */

import { useQuery } from "@tanstack/react-query"

import { providerOfKind } from "@/lib/actor-identity"
import {
  ACCOUNT_CONFIG_TRAIT,
  traitRecordsQueryOptions,
} from "@/lib/api/bundles"
import { accountViewsOf } from "@/lib/sync"

export function useGitHubAccounts() {
  const query = useQuery(traitRecordsQueryOptions(ACCOUNT_CONFIG_TRAIT))
  return {
    pending: query.isPending,
    failed: query.isError,
    refetch: () => void query.refetch(),
    accounts: accountViewsOf(query.data?.records ?? [], [])
      .filter((a) => providerOfKind(a.record.kind)?.name === "GitHub")
      .map((a) => ({ id: a.record.id, label: a.label })),
  }
}

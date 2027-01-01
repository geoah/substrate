import { useQuery } from "@tanstack/react-query"

import { LOCAL_AUTHORITY } from "@/lib/api/http"
import { kindsQueryOptions } from "@/lib/api/kinds"
import { recordsQueryOptions } from "@/lib/api/records"
import { kindPurpose } from "@/lib/definition"

import { useAssistantStatus } from "./use-assistant-status"

/** Progress is a property of this repository, including work done elsewhere.
 * One cross-kind read replaces one count request per collection. */
export function useProgress() {
  const status = useAssistantStatus()
  const registry = useQuery(kindsQueryOptions)
  const kinds = registry.data ?? []
  const local = kinds.filter(
    (k) => k.authority === LOCAL_AUTHORITY && kindPurpose(k) === "primary"
  )
  const first = useQuery({
    ...recordsQueryOptions({ kinds: local.map((k) => k.identity), first: 1 }),
    enabled: local.length > 0,
    placeholderData: undefined,
  })
  const done = {
    assistant: status.ready,
    collection: local.length > 0,
    record: local.length > 0 && !!first.data?.records.length,
  }
  // An empty repository never runs the record query. A failed background
  // refresh still leaves a usable answer in the cache for this query key.
  const pending =
    status.pending || registry.isPending || (done.collection && first.isPending)
  const error =
    status.error ??
    (registry.isLoadingError ? registry.error.message : null) ??
    (done.collection && first.isLoadingError ? first.error.message : null)
  const refreshError =
    status.refreshError ??
    (registry.isRefetchError ? registry.error.message : null) ??
    (done.collection && first.isRefetchError ? first.error.message : null)
  function retry() {
    return Promise.all([
      status.error || status.refreshError ? status.retry() : undefined,
      registry.isError ? registry.refetch() : undefined,
      done.collection && first.isError ? first.refetch() : undefined,
    ])
  }
  return {
    pending,
    error,
    refreshError,
    retry,
    registry,
    kinds,
    local,
    status,
    done,
    count: Object.values(done).filter(Boolean).length,
  }
}

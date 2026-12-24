import { useQuery } from "@tanstack/react-query"

import { discoveryQueryOptions, hasFeature } from "@/lib/api/discovery"
import { MACHINES_FEATURE, REPOSITORY_KEYS_REVISION } from "@/lib/api/machines"

/** Whether the server sends an SSH key where it sends a token. */
export function useRepositoryKeys(): boolean {
  const discovery = useQuery(discoveryQueryOptions)
  return hasFeature(discovery.data, MACHINES_FEATURE, REPOSITORY_KEYS_REVISION)
}

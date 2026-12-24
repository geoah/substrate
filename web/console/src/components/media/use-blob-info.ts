/** A stored file's name, size and type from its digest alone: what a form
 * holds before the write, and what a picture in text names. */

import { useQuery } from "@tanstack/react-query"

import { heldBlobInfo, readBlobInfo } from "@/lib/api/blobs"
import { recordQueryOptions } from "@/lib/api/records"
import type { BlobInfo } from "@/lib/api/types"
import { CORE_AUTHORITY, CORE_PACKAGE_NAME } from "@/lib/core-kinds"

export function useBlobInfo(digest: string): {
  info?: BlobInfo
  /** Asked, and nothing is stored under this digest. */
  missing: boolean
} {
  const held = heldBlobInfo(digest)
  const manifest = useQuery({
    ...recordQueryOptions(CORE_AUTHORITY, CORE_PACKAGE_NAME, "blob", digest),
    staleTime: Infinity,
    enabled: !held,
  })
  if (held) return { info: held, missing: false }
  const record = manifest.data
  return {
    info:
      record && !record.deletedAt
        ? readBlobInfo({ ...record.properties, digest })
        : undefined,
    missing: manifest.isError || Boolean(record?.deletedAt),
  }
}

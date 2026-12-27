/** The blob store: `PUT /api/v1/blobs` stores bytes under their SHA-256 and
 * answers the manifest, `GET /api/v1/blobs/{digest}` reads them back. A record
 * names a blob through a `blobref` property, which stores the digest and reads
 * back as the manifest. Bytes are not JSON, so these two calls go around the
 * `request` envelope and carry its two headers themselves.
 *
 * A digest names one sequence of bytes forever, so a read never goes stale
 * and its query is cached for the session. */

import { queryOptions } from "@tanstack/react-query"

import { BLOB_KIND } from "@/lib/core-kinds"
import { envelopeError, rootPath } from "./http"
import { sessionRequest, sessionExpired } from "./session"
import { ApiError, type BlobInfo } from "./types"

/** The server's own cap on one blob (`maxBlobBody` in internal/api). */
export const MAX_BLOB_BYTES = 64 << 20

const BLOB_DIGEST = /^blob-sha256-[0-9a-f]{64}$/

/** Text names a stored file by its record's address (decision record 0369):
 * `![alt](<address>)` is a picture, `[name](<address>)` a file. */
export const BLOB_ADDRESS = `substrate://${BLOB_KIND}/`

/** The digests of the stored files text names. */
function blobsInText(text: string): string[] {
  const after = text.split(BLOB_ADDRESS).slice(1)
  return after
    .map((rest) => rest.slice(0, "blob-sha256-".length + 64))
    .filter(isBlobDigest)
}

export function isBlobDigest(value: unknown): value is string {
  return typeof value === "string" && BLOB_DIGEST.test(value)
}

/** The manifest a blobref property reads back as, or undefined for anything
 * else (a bare digest an editor holds, an absent value). */
export function readBlobInfo(value: unknown): BlobInfo | undefined {
  if (typeof value !== "object" || value === null || Array.isArray(value))
    return undefined
  const v = value as Record<string, unknown>
  if (!isBlobDigest(v.digest)) return undefined
  return {
    digest: v.digest,
    size: typeof v.size === "number" ? v.size : 0,
    name: typeof v.name === "string" ? v.name : undefined,
    mediaType: typeof v.mediaType === "string" ? v.mediaType : undefined,
    status:
      v.status === "pending" || v.status === "failed" ? v.status : "stored",
  }
}

function headers(token: string | null): Record<string, string> {
  const out: Record<string, string> = {}
  if (token) out.Authorization = `Bearer ${token}`
  return out
}

async function refusal(
  res: Response,
  session: ReturnType<typeof sessionRequest>
): Promise<ApiError> {
  let body: unknown
  try {
    body = await res.json()
  } catch {
    body = undefined
  }
  session.check()
  if (res.status === 401 && session.token) sessionExpired()
  return envelopeError(res.status, body)
}

function tooLarge(size: number): ApiError {
  return new ApiError(
    "bad_request",
    `The file is ${Math.ceil(size / (1 << 20))} MiB, and a substrate stores files up to 64 MiB.`,
    413
  )
}

/** Store `bytes` and answer the manifest. The same bytes always land on the
 * same digest, and a second upload keeps the name and media type the first
 * one gave. A record must name the blob within the server's upload grace (a
 * minute) or the sweep collects it, so call this right before the write that
 * references it, or hold the bytes (holdBlob) where a form uploads early. */
export async function putBlob(
  bytes: Blob | ArrayBuffer | Uint8Array | string,
  meta: { name?: string; mediaType?: string } = {}
): Promise<BlobInfo> {
  const session = sessionRequest()
  const size = bytes instanceof Blob ? bytes.size : undefined
  if (size !== undefined && size > MAX_BLOB_BYTES) throw tooLarge(size)
  // The bytes go as a buffer, never as a Blob: the Apple shell forwards the
  // console's requests through a WKURLSchemeHandler, which received a Blob
  // body empty, and a note drawn on an iPad was stored as 0 bytes.
  const data =
    bytes instanceof Blob
      ? new Uint8Array(await bytes.arrayBuffer())
      : typeof bytes === "string"
        ? new TextEncoder().encode(bytes)
        : bytes instanceof Uint8Array
          ? bytes
          : new Uint8Array(bytes)
  if (data.byteLength > MAX_BLOB_BYTES) {
    throw tooLarge(data.byteLength)
  }
  const type =
    meta.mediaType ??
    ((bytes instanceof Blob && bytes.type) || "application/octet-stream")
  const path = meta.name
    ? `${rootPath("blobs")}?name=${encodeURIComponent(meta.name)}`
    : rootPath("blobs")
  let res: Response
  try {
    session.check()
    res = await fetch(path, {
      signal: session.signal,
      method: "PUT",
      headers: {
        ...headers(session.token),
        Accept: "application/json",
        "Content-Type": type,
      },
      body: data as Uint8Array<ArrayBuffer>,
    })
  } catch (cause) {
    session.check()
    throw new ApiError(
      "network",
      (cause as Error).message || "network error",
      0
    )
  }
  session.check()
  if (!res.ok) throw await refusal(res, session)
  const info = (await res.json()) as BlobInfo
  session.check()
  // What was stored is what was sent, or the write that would name it never
  // happens: a transport that loses the body otherwise yields a valid record
  // pointing at an empty or cut-off file.
  if (info.size !== data.byteLength) {
    throw new ApiError(
      "network",
      `The upload arrived with ${info.size} of its ${data.byteLength} bytes, so nothing was saved. Try again.`,
      0
    )
  }
  return info
}

/** The bytes of blobs a form uploaded before its record was written, by
 * digest. The server collects a blob no record names once it is a minute old
 * (`BlobUploadGrace`, at a sweep every five minutes), so a form left open
 * longer would name a blob that is gone; the record write stores these again
 * first (restoreHeldBlobs). A File is a handle on the user's disk, so holding
 * one costs no memory. */
const held = new Map<
  string,
  {
    bytes: Blob | string
    meta: { name?: string; mediaType?: string }
    /** When it was last stored, by the browser's clock. */
    at: number
  }
>()

/** Unsubmitted form data belongs to the sign-in that uploaded it. */
export function forgetHeldBlobs() {
  held.clear()
}

/** How long a held blob is trusted to still stand without storing it again:
 * well inside the server's one-minute grace, so a write a few seconds after
 * the upload does not send the bytes twice. */
const HELD_FRESH_MS = 45_000

/** Keep the bytes behind `digest` until a record write names it. */
export function holdBlob(
  digest: string,
  bytes: Blob | string,
  meta: { name?: string; mediaType?: string },
  now = Date.now()
) {
  held.set(digest, { bytes, meta, at: now })
}

/** The manifest of a blob a form uploaded and holds, or undefined for any
 * other value. Before its record is written a blobref is a bare digest, and
 * this is where its name and size are known. */
export function heldBlobInfo(value: unknown): BlobInfo | undefined {
  if (!isBlobDigest(value)) return undefined
  const blob = held.get(value)
  if (!blob) return undefined
  return {
    digest: value,
    size:
      blob.bytes instanceof Blob
        ? blob.bytes.size
        : new TextEncoder().encode(blob.bytes).length,
    name: blob.meta.name,
    mediaType: blob.meta.mediaType,
    status: "stored",
  }
}

/** The held bytes behind a digest, for a page that shows them before any
 * record names them. */
export function heldBlobBytes(digest: string): Blob | undefined {
  const bytes = held.get(digest)?.bytes
  return typeof bytes === "string" ? new Blob([bytes]) : bytes
}

/** The held digests a write's properties name, at any depth: a `blobref`'s
 * own, and those a text's pictures and files name. */
function heldIn(properties: Record<string, unknown> | undefined): string[] {
  if (!properties || held.size === 0) return []
  const out = new Set<string>()
  const visit = (value: unknown) => {
    if (typeof value === "string") {
      if (held.has(value)) out.add(value)
      for (const digest of blobsInText(value))
        if (held.has(digest)) out.add(digest)
    } else if (value && typeof value === "object")
      Object.values(value).forEach(visit)
  }
  visit(properties)
  return [...out]
}

/** Store again every held blob `properties` names that is old enough for the
 * sweep to have collected it, right before the write that names it. A failed
 * upload is left to the write, which succeeds where the blob still stands and
 * names the missing blob where it does not. */
export async function restoreHeldBlobs(
  properties: Record<string, unknown> | undefined,
  now = Date.now()
): Promise<void> {
  const session = sessionRequest()
  for (const digest of heldIn(properties)) {
    const blob = held.get(digest)
    if (!blob || now - blob.at < HELD_FRESH_MS) continue
    try {
      await putBlob(blob.bytes, blob.meta)
      blob.at = now
    } catch {
      // The write decides, as above.
    }
    session.check()
  }
}

/** Forget the held bytes a written record now names: the record keeps
 * them. */
export function releaseHeldBlobs(
  properties: Record<string, unknown> | undefined
) {
  for (const digest of heldIn(properties)) held.delete(digest)
}

/** The bytes a digest names. */
export async function fetchBlob(
  digest: string,
  signal?: AbortSignal
): Promise<ArrayBuffer> {
  return fetchBytes(rootPath("blobs", digest), signal)
}

// External images always go through the server's confined HTTPS proxy.
export function fetchWebPicture(url: string, signal: AbortSignal) {
  return fetchBytes(
    rootPath("images") + "?" + new URLSearchParams({ url }).toString(),
    signal
  )
}

async function fetchBytes(path: string, signal?: AbortSignal) {
  const session = sessionRequest(signal)
  session.check()
  let res: Response
  try {
    res = await fetch(path, {
      headers: headers(session.token),
      signal: session.signal,
    })
  } catch (cause) {
    session.check()
    throw new ApiError(
      "network",
      (cause as Error).message || "network error",
      0
    )
  }
  session.check()
  if (!res.ok) throw await refusal(res, session)
  const bytes = await res.arrayBuffer()
  session.check()
  return bytes
}

export function blobQueryOptions(digest: string | undefined) {
  return queryOptions({
    queryKey: ["blob", digest],
    queryFn: ({ signal }) => fetchBlob(digest as string, signal),
    enabled: Boolean(digest),
    staleTime: Infinity,
    gcTime: 10 * 60_000,
  })
}

/** Hand bytes to the browser as a download named `name`. */
export function saveBytes(
  bytes: ArrayBuffer | Uint8Array | string,
  name: string,
  mediaType = "application/octet-stream"
) {
  const url = URL.createObjectURL(
    new Blob([bytes as BlobPart], { type: mediaType })
  )
  try {
    const link = document.createElement("a")
    link.href = url
    link.download = name
    document.body.appendChild(link)
    link.click()
    link.remove()
  } finally {
    setTimeout(() => URL.revokeObjectURL(url), 60_000)
  }
}

/** A copy of localStorage alone must not be a bearer credential. A script
 * running on this origin can still use the key, just as it can make
 * requests while signed in. */
import type { ShellSession } from "@/lib/shell"

const VERSION = "v1."
const IV_BYTES = 12

function openDatabase(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const request = indexedDB.open("substrate.console", 1)
    // A stalled connection must not leave the sign-in page blank.
    let expired = false
    const timer = setTimeout(() => {
      expired = true
      reject(new Error("Session storage did not open."))
    }, 5000)
    request.onupgradeneeded = () => request.result.createObjectStore("keys")
    request.onsuccess = () => {
      clearTimeout(timer)
      if (expired) request.result.close()
      else resolve(request.result)
    }
    request.onerror = () => {
      clearTimeout(timer)
      reject(
        new Error("Could not open session storage.", { cause: request.error })
      )
    }
  })
}

// The first two tabs may start together. Choose the key in one read-write
// transaction, after generating a candidate so the transaction stays live.
async function browserKey(): Promise<CryptoKey> {
  const candidate = await crypto.subtle.generateKey(
    { name: "AES-GCM", length: 256 },
    false,
    ["encrypt", "decrypt"]
  )
  const db = await openDatabase()
  try {
    return await new Promise<CryptoKey>((resolve, reject) => {
      const tx = db.transaction("keys", "readwrite")
      const store = tx.objectStore("keys")
      const request = store.get("session") as IDBRequest<CryptoKey | undefined>
      request.onsuccess = () => {
        if (request.result) return
        try {
          store.add(candidate, "session")
        } catch {
          // Some older webviews cannot clone a non-exportable key.
          tx.abort()
        }
      }
      tx.oncomplete = () => resolve(request.result ?? candidate)
      tx.onabort = () =>
        reject(new Error("Session key unavailable.", { cause: tx.error }))
    })
  } finally {
    db.close()
  }
}

async function seal(session: ShellSession): Promise<string> {
  const key = await browserKey()
  const iv = crypto.getRandomValues(new Uint8Array(IV_BYTES))
  const plain = new TextEncoder().encode(JSON.stringify(session))
  const encrypted = await crypto.subtle.encrypt(
    { name: "AES-GCM", iv },
    key,
    plain
  )
  return (
    VERSION + btoa(String.fromCharCode(...iv, ...new Uint8Array(encrypted)))
  )
}

export function sealSession(
  session: ShellSession
): Promise<string | null> | null {
  try {
    if (globalThis.indexedDB && globalThis.crypto?.subtle)
      return seal(session).catch(() => null)
  } catch {
    // Access to IndexedDB itself may be denied.
  }
  return null
}

export async function openSession(slot: string): Promise<ShellSession | null> {
  if (!slot.startsWith(VERSION)) return null
  try {
    const bytes = Uint8Array.from(atob(slot.slice(VERSION.length)), (c) =>
      c.charCodeAt(0)
    )
    const plain = await crypto.subtle.decrypt(
      { name: "AES-GCM", iv: bytes.subarray(0, IV_BYTES) },
      await browserKey(),
      bytes.subarray(IV_BYTES)
    )
    return JSON.parse(new TextDecoder().decode(plain)) as ShellSession
  } catch {
    // The browser may have evicted the key or refused storage.
    return null
  }
}

import { defineKind, refProp, stringProp } from "@substrate/react"
import type { RecordReference } from "@substrate/client"
import { APP_KIND } from "./documents"

/** One app as the screens read it. */
export interface App {
  id: string
  /** The version the owner sees: what an edit holds to. */
  version: number
  name: string
  description: string
  icon: string
  program: string
  library: string
  libraryVersion: string
  /** The `llm/thread` that built it. */
  thread?: RecordReference
}

/** What a write of an app names: a create the required fields and any
 * other, a change the fields it sets. */
export interface AppDraft {
  name: string
  description?: string
  icon?: string
  program: string
  library: string
  libraryVersion: string
  /** A reference path, `substrate.reamde.dev/llm/thread/<id>`; null
   * clears it. */
  thread?: string | null
}

export const AppKind = defineKind(APP_KIND, {
  read: (r): App => ({
    id: r.id,
    version: r.version,
    name: stringProp(r, "name") ?? "",
    description: stringProp(r, "description") ?? "",
    icon: stringProp(r, "icon") ?? "",
    program: stringProp(r, "program") ?? "",
    library: stringProp(r, "library") ?? "",
    libraryVersion: stringProp(r, "libraryVersion") ?? "",
    thread: refProp(r, "thread"),
  }),
  write: (draft: Partial<AppDraft>) => {
    const out: Record<string, unknown> = {}
    for (const [key, value] of Object.entries(draft))
      if (value !== undefined) out[key] = value
    if (typeof draft.name === "string") out.name = draft.name.trim()
    return out
  },
})

/** An app's name as a screen shows it. */
export function appTitle(app: Pick<App, "name">): string {
  return app.name || "Untitled app"
}

/** Whether an app holds a program to draw: one with a `root` statement.
 * A new app is saved with its header comments alone until a build writes
 * the rest. */
export function hasProgram(program: string): boolean {
  return /^\s*root\s*=/m.test(program)
}

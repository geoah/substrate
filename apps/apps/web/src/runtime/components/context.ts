import type { SubstrateClient } from "@substrate/client"
import { createContext, useContext } from "react"

/** What a program's components may reach beyond the program itself. */
export interface AppRuntime {
  /** The owner's substrate. Absent in the gallery, which has none. */
  client?: SubstrateClient
  /** The layer at the bottom of the renderer that stays in the window as
   * the program scrolls: a phone's bar of screens and every floating
   * Island are drawn into it, so the two share one line and never cover
   * each other. Absent inside a Dialog, which is drawn over that layer. */
  dock?: HTMLElement | null
  /** Whether the program is drawn as wide as a desk and not a phone. The
   * renderer measures itself, since a program may be drawn narrow in a
   * wide window (the build screen's preview). */
  wide?: boolean
  /** Set inside a bar of screens: a second bar written in one of them is
   * drawn where it is written, and the dock holds one. */
  barred?: boolean
  /** Writes the server refused and nobody has dismissed. The renderer
   * says them in its dock; a Dialog says them again in its sheet, which
   * is drawn over the dock. A program writes no notice of its own for
   * one. */
  refusals?: Refusals
  /** Whether remote `https://` image loading is permitted in this render. */
  allowRemoteImages?: boolean
  /** Verifies a remote `https://` image URL originated verbatim in record data. */
  isRecordImageUrl?: (url: string) => boolean
}

export interface Refusals {
  /** Each refused write, as the renderer says it: the statement that
   * wrote, then the server's words. */
  readonly words: readonly string[]
  /** The server's words alone, which is what a program that draws a
   * notice of its own for a refusal draws. */
  readonly reasons: readonly string[]
  readonly dismiss: () => void
}

export const AppRuntimeContext = createContext<AppRuntime>({})
export const useAppRuntime = (): AppRuntime => useContext(AppRuntimeContext)

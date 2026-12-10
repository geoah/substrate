import type { Library, PromptOptions } from "@openuidev/react-lang"
import {
  createContext,
  useCallback,
  useEffect,
  useState,
  type ComponentType,
  type ReactNode,
} from "react"
import {
  DEFAULT_LIBRARY,
  isLibraryId,
  type LibraryId,
  type LibraryMeta,
} from "./libraryMeta"

export {
  DEFAULT_LIBRARY,
  LIBRARY_IDS,
  LIBRARY_META,
  isLibraryId,
  libraryMetaOf,
  type LibraryId,
  type LibraryMeta,
} from "./libraryMeta"

/** One component library as the app uses it, loaded on demand. */
export interface AppLibrary extends LibraryMeta {
  /** What the renderer draws with. */
  readonly library: Library
  /** OpenUI's own system prompt for it, with the library's own prompt
   * options and whatever the caller adds (the tools, a preamble, more
   * rules and examples). `additionalRules` and `examples` are appended to
   * the library's own; every other key replaces. */
  prompt(extra?: PromptOptions): string
  /** The provider its components read their colours and type from. */
  readonly Theme: ComponentType<{ mode: "light" | "dark"; children: ReactNode }>
}

const loaded = new Map<LibraryId, AppLibrary>()
const inflight = new Map<LibraryId, Promise<AppLibrary>>()

/** The already-loaded library for `id` (or the default library), if cached. */
export function peekLibrary(
  id: string | null | undefined
): AppLibrary | undefined {
  return loaded.get(isLibraryId(id) ? id : DEFAULT_LIBRARY)
}

/** Loads the OpenUI component library for `id` on demand and caches it. */
export function loadLibrary(
  id: string | null | undefined
): Promise<AppLibrary> {
  const target: LibraryId = isLibraryId(id) ? id : DEFAULT_LIBRARY
  const hit = loaded.get(target)
  if (hit) return Promise.resolve(hit)
  let pending = inflight.get(target)
  if (!pending) {
    pending = (
      target === "openui-dashboard"
        ? import("./loadDashboard").then((m) => m.createDashboardLibrary())
        : import("./loadIntelligent").then((m) => m.createIntelligentLibrary())
    ).then(
      (lib) => {
        loaded.set(target, lib)
        inflight.delete(target)
        return lib
      },
      (err: unknown) => {
        inflight.delete(target)
        throw err
      }
    )
    inflight.set(target, pending)
  }
  return pending
}

/** Library id whose `<Theme>` already wraps the subtree (from `<AppFrame>`),
 * so `<AppRenderer>` does not mount a duplicate theme provider. */
export const ThemeScopeContext = createContext<LibraryId | null>(null)

export interface LibraryState {
  library?: AppLibrary
  error?: Error
  retry: () => void
}

/** Subscribes to the dynamically loaded OpenUI library for `id`, returning
 * synchronously when it is already cached and exposing any load error. */
export function useLibraryState(id: string | null | undefined): LibraryState {
  const target: LibraryId = isLibraryId(id) ? id : DEFAULT_LIBRARY
  const cached = peekLibrary(target)
  const [attempt, setAttempt] = useState(0)
  const [state, setState] = useState<
    | { id: LibraryId; attempt: number; lib: AppLibrary; error?: undefined }
    | { id: LibraryId; attempt: number; lib?: undefined; error: Error }
    | null
  >(() => (cached ? { id: target, attempt: 0, lib: cached } : null))

  useEffect(() => {
    let live = true
    void loadLibrary(target).then(
      (lib) => {
        if (live) setState({ id: target, attempt, lib })
      },
      (err: unknown) => {
        if (!live) return
        const error =
          err instanceof Error
            ? err
            : new Error(
                typeof err === "string" && err
                  ? err
                  : "Could not load component library"
              )
        setState({ id: target, attempt, error })
      }
    )
    return () => {
      live = false
    }
  }, [target, attempt])

  const retry = useCallback(() => {
    setState(null)
    setAttempt((n) => n + 1)
  }, [])

  if (cached) return { library: cached, retry }
  if (state?.id === target && state.attempt === attempt)
    return { library: state.lib, error: state.error, retry }
  return { retry }
}

/** Subscribes to the dynamically loaded OpenUI library for `id`, returning
 * synchronously when it is already cached. */
export function useLibrary(
  id: string | null | undefined
): AppLibrary | undefined {
  return useLibraryState(id).library
}

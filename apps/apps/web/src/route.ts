import { useSyncExternalStore } from "react"

/** Where the owner is, in the address bar's hash, so a link to an app opens
 * it and Back goes back. A build may carry the prompt that starts it, and
 * the library the owner picked for it. */
export type Route =
  | { screen: "apps" }
  | { screen: "build"; id: string; prompt?: string; library?: string }
  | { screen: "app"; id: string }
  | { screen: "settings" }

export function parseRoute(hash: string): Route {
  const [path, search = ""] = hash.replace(/^#\/?/, "").split("?", 2)
  const [first, second] = path
    .split("/")
    .filter(Boolean)
    .map(decodeURIComponent)
  if (first === "build" && second) {
    const params = new URLSearchParams(search)
    const prompt = params.get("prompt")
    const library = params.get("library")
    return {
      screen: "build",
      id: second,
      ...(prompt ? { prompt } : {}),
      ...(library ? { library } : {}),
    }
  }
  if (first === "app" && second) return { screen: "app", id: second }
  if (first === "settings") return { screen: "settings" }
  return { screen: "apps" }
}

export function routeHash(route: Route): string {
  switch (route.screen) {
    case "build": {
      const at = `#/build/${encodeURIComponent(route.id)}`
      const params = new URLSearchParams()
      if (route.prompt) params.set("prompt", route.prompt)
      if (route.library) params.set("library", route.library)
      const search = params.toString()
      return search ? `${at}?${search}` : at
    }
    case "app":
      return `#/app/${encodeURIComponent(route.id)}`
    case "settings":
      return "#/settings"
    case "apps":
      return "#/"
  }
}

function subscribe(fn: () => void): () => void {
  window.addEventListener("hashchange", fn)
  return () => window.removeEventListener("hashchange", fn)
}

/** The route, and a move to another. `replace` changes the address without
 * a new history entry: a build that has sent its prompt drops it from the
 * hash this way, so a reload does not send it again. */
export function useRoute(): [
  Route,
  (route: Route, opts?: { replace?: boolean }) => void,
] {
  const hash = useSyncExternalStore(subscribe, () => window.location.hash)
  return [
    parseRoute(hash),
    (route, opts) => {
      const next = routeHash(route)
      if (opts?.replace) {
        history.replaceState(history.state, "", next)
        window.dispatchEvent(new HashChangeEvent("hashchange"))
      } else window.location.hash = next
    },
  ]
}

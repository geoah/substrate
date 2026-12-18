import { useSyncExternalStore } from "react"

/** Where the owner is, in the address bar's hash, so a link to an app opens
 * it and Back goes back. */
export type Route =
  | { screen: "apps" }
  | { screen: "build"; id: string }
  | { screen: "app"; id: string }
  | { screen: "settings" }

export function parseRoute(hash: string): Route {
  const [path] = hash.replace(/^#\/?/, "").split("?", 2)
  const [first, second] = path
    .split("/")
    .filter(Boolean)
    .map(decodeURIComponent)
  if (first === "build" && second) {
    return { screen: "build", id: second }
  }
  if (first === "app" && second) return { screen: "app", id: second }
  if (first === "settings") return { screen: "settings" }
  return { screen: "apps" }
}

export function routeHash(route: Route): string {
  switch (route.screen) {
    case "build":
      return `#/build/${encodeURIComponent(route.id)}`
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
 * a new history entry. */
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

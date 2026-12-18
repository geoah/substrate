type State = Record<string, unknown>

// Only named view controls survive navigation. Never serialize the entire
// renderer snapshot, which also holds form drafts and mutation arguments.
const preference = /^\$(search|sort|layout|range|status|filter[A-Z]\w*)$/
export function viewState(state: unknown): State {
  if (!state || typeof state !== "object") return {}
  return Object.fromEntries(
    Object.entries(state).filter(
      ([key, value]) =>
        preference.test(key) &&
        (typeof value === "string" ||
          typeof value === "boolean" ||
          typeof value === "number" ||
          (Array.isArray(value) && value.every((v) => typeof v === "string")))
    )
  )
}

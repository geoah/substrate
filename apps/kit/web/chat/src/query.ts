function object(value: unknown): Record<string, unknown> {
  return value && typeof value === "object" && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {}
}

function noun(kind: unknown) {
  const name = typeof kind === "string" ? kind.split("/").at(-1) : undefined
  return name && /^[a-z][a-z0-9]{0,30}$/.test(name) ? name : "record"
}

function plural(word: string) {
  if (/[^aeiou]y$/.test(word)) return word.slice(0, -1) + "ies"
  return word + (/(s|x|ch|sh)$/.test(word) ? "es" : "s")
}

/** A short label safe to put on a live activity stream. It never repeats the
 * search phrase, record ids, arbitrary property values or result contents.
 *
 * @deprecated Use `toolLine`: the server says how every call reads. */
export function describeQuery(input: unknown): string {
  if (typeof input === "string") {
    try {
      input = JSON.parse(input)
    } catch {
      return "Look up records"
    }
  }
  const args = object(input)
  if (typeof args.kind === "string" && typeof args.id === "string") {
    const what = noun(args.kind)
    return "Read " + (/^[aeiou]/.test(what) ? "an " : "a ") + what
  }
  const filter = object(args.filter)
  const kinds = Array.isArray(filter.kinds) ? filter.kinds : [args.kind]
  const names = Array.from(
    new Set(kinds.slice(0, 3).map((k) => plural(noun(k))))
  )
  const scope =
    kinds.length > 3 ? "multiple collections" : names.join(" and ") || "records"
  const status = object(filter.properties).status
  const value = typeof status === "string" ? status : object(status).eq
  const qualifier =
    typeof value === "string" &&
    /^(open|closed|pending|active|completed|done|proposed|in_progress)$/.test(
      value
    )
      ? value.replace("_", " ") + " "
      : ""
  const verb =
    args.count === true
      ? "Count "
      : args.aggregate
        ? "Summarize "
        : args.q || filter.search
          ? "Search "
          : "Find "
  return verb + qualifier + scope
}

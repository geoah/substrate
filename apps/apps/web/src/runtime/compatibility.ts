import { createParser } from "@openuidev/lang-core"
import type { AppLibrary } from "./libraries"

// compatibility.test.ts checks the ordered argument schemas for these pairs.
// Table.search kept its string schema but 1.2 only reads a bound variable.
function usesOldSearch(node: unknown): boolean {
  if (!node || typeof node !== "object") return false
  if ("typeName" in node && node.typeName === "Table" && "props" in node) {
    const { search } = node.props as { search?: unknown }
    if (
      search != null &&
      search !== "" &&
      !(typeof search === "object" && "k" in search && search.k === "StateRef")
    )
      return true
  }
  return Object.values(node).some(usesOldSearch)
}

export function compatible(
  library: AppLibrary,
  saved: string,
  program: string
): boolean {
  if (saved === library.version) return true
  if (library.id === "openui-intelligent")
    return saved === "0.0.2+apps.1" && library.version === "0.0.6+apps.1"
  if (
    saved !== "1.1.1+functions.0.0.6+apps.1" ||
    library.version !== "1.2.0+functions.0.0.6+apps.1"
  )
    return false
  const parsed = createParser(
    library.library.toJSONSchema(),
    library.root
  ).parse(program)
  return (
    !!parsed.root && !parsed.meta.errors.length && !usesOldSearch(parsed.root)
  )
}

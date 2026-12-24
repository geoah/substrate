/** The id of a record the console names after what its owner calls it: one
 * lowercase word chain, which none of `taken` has. */
export function idFromName(
  name: string,
  taken: Iterable<string>,
  fallback: string
): string {
  const used = new Set(taken)
  const base =
    name
      .normalize("NFKD")
      .replace(/\p{M}+/gu, "")
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .slice(0, 56)
      .replace(/^-+|-+$/g, "") || fallback
  let id = base
  for (let n = 2; used.has(id); n++) id = `${base}-${n}`
  return id
}

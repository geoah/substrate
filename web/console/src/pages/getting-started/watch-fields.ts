import type { KindInfo } from "@/lib/api/types"
import { declaredProperties } from "@/lib/definition"
import { displayPlural } from "@/lib/kind-names"

/** The generated function handles a single text value. Never offer a list,
 * map or credential as its input. */
export function watchFields(local: KindInfo[]) {
  return local.flatMap((k) =>
    declaredProperties(k)
      .filter(
        (p) => ["string", "text"].includes(p.kind) && !p.keyed && !p.repeated
      )
      .map((p) => ({
        value: k.identity + "#" + p.name,
        label: displayPlural(k) + " · " + p.name,
        hint: k.identity,
      }))
  )
}

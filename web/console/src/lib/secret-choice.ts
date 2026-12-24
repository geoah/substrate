/** What a form holds for one value that may come from a saved secret. */

import type { SubstrateRecord } from "@/lib/api/types"
import { refId } from "@/lib/tools"

export type SecretChoice =
  /** What the record has stays as it is. */
  | { from: "kept" }
  /** One of the owner's secrets, by id. */
  | { from: "saved"; id: string }
  /** A value typed here, to be saved as a secret or kept in the record
   * alone. `name` is absent until they change the name the form proposes. */
  | { from: "typed"; value: string; save: boolean; name?: string }

export const NOTHING_TYPED: Extract<SecretChoice, { from: "typed" }> = {
  from: "typed",
  value: "",
  save: true,
}

/** What a form opens with for the secret property `property`, whose saved
 * secret stands in `<property>From`. */
export function storedChoice(
  record: SubstrateRecord,
  property: string
): SecretChoice {
  const id = refId(record.properties[`${property}From`])
  if (id) return { from: "saved", id }
  return record.properties[property] ? { from: "kept" } : NOTHING_TYPED
}

/** Whether saving would write anything. */
export function writes(choice: SecretChoice): boolean {
  return (
    choice.from === "saved" ||
    (choice.from === "typed" && choice.value.trim() !== "")
  )
}

import { useQuery } from "@tanstack/react-query"

import { recordsQueryOptions } from "@/lib/api/records"
import type { KindInfo, SubstrateRecord } from "@/lib/api/types"
import { AGENT_KIND, FUNCTION_KIND, TRIGGER_KIND } from "@/lib/core-kinds"

import { recipes, type Recipe } from "./recipes"

export function watchResult(recipe: Extract<Recipe, { action: "watch" }>) {
  return recipe.history
    ? "snapshot"
    : recipe.extractLinks
      ? "shortlistentry"
      : "followup"
}

function resource(r: Recipe) {
  if (r.action === "agent" || r.action === "function")
    return {
      kind: r.action === "agent" ? AGENT_KIND : FUNCTION_KIND,
      id: `~/${r.package}/${r.name}`,
    }
  if (r.action === "watch")
    return { kind: TRIGGER_KIND, id: `${r.package}-${watchResult(r)}` }
  return undefined
}

// Read just the default lesson outputs together. A custom package or a
// view can have any name, so don't guess which lesson created it.
const ids = recipes.flatMap((r) => resource(r)?.id ?? [])
export function useLessonResults(enabled: boolean) {
  const query = useQuery({
    ...recordsQueryOptions({
      kinds: [AGENT_KIND, FUNCTION_KIND, TRIGGER_KIND],
      filter: { ids },
      first: ids.length * 3,
    }),
    enabled,
    retry: false,
    placeholderData: undefined,
  })
  return query.data?.records ?? []
}

export function lessonResource(r: Recipe, rows: SubstrateRecord[]) {
  const key = resource(r)
  return (
    key &&
    rows.find(
      (row) => row.id === key.id && row.kind === key.kind && !row.deletedAt
    )
  )
}

export function lessonProgress(
  r: Recipe,
  kinds: KindInfo[],
  rows: SubstrateRecord[]
) {
  if (r.action === "provider" && kinds.some((k) => k.identity === r.source))
    return "Provider added · Check account setup"
  const existing = lessonResource(r, rows)
  if (existing) {
    if (r.action === "agent") return "Agent ready · Start a chat"
    if (r.action === "function") return "Function ready · Open the tool"
    return existing.properties.enabled ? "Trigger enabled" : "Trigger paused"
  }
  return r.description
}

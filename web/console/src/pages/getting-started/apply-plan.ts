import { hashKey } from "@tanstack/react-query"

import { splitKind } from "@/lib/api/http"
import { applyVocabulary, planVocabulary } from "@/lib/api/kinds"
import { fetchRecord, putRecord } from "@/lib/api/records"
import { sessionRequest } from "@/lib/api/session"
import { ApiError, readReference } from "@/lib/api/types"

import type { Document, Plan } from "./recipes"

// Vocabulary apply merges. A starter recipe is only for a *new* package.
// Check against the server, including packages with no kinds of their own.
async function requireUnused(doc: Document) {
  const { authority, pkg, name } = splitKind(doc.kind)
  try {
    await fetchRecord(authority, pkg, name, doc.metadata.id)
  } catch (error) {
    if (error instanceof ApiError && error.code === "not_found") return
    throw error
  }
  throw new Error(
    `${doc.metadata.id} already exists. Choose another name to keep your current setup.`
  )
}

export async function checkPlan({ declarations, trigger }: Plan) {
  const session = sessionRequest()
  await Promise.all([
    requireUnused(declarations[0]),
    ...(trigger ? [requireUnused(trigger)] : []),
  ])
  session.check()
  const plan = await planVocabulary(declarations)
  if (plan.blockers?.length) throw new Error(plan.blockers.join(" "))
  if (plan.lossy || plan.discardsEdits || plan.work) {
    throw new Error(
      "This would change existing data. Choose a new package name."
    )
  }
}

/** Report the commit boundary before attempting the separate, create-only
 * trigger write. A retry must never re-apply the declarations. */
export async function applyPlan(
  plan: Plan,
  installed: boolean,
  onInstalled: () => void
) {
  const session = sessionRequest()
  if (!installed) {
    await checkPlan(plan)
    session.check()
    await applyVocabulary(plan.declarations)
    session.check()
    onInstalled()
  }
  if (plan.trigger) {
    const { kind, metadata, data } = plan.trigger
    const { authority, pkg, name } = splitKind(kind)
    const properties = data.properties as Record<string, unknown>
    try {
      await putRecord(authority, pkg, name, metadata.id, {
        properties,
        ifVersion: 0,
      })
    } catch (error) {
      // We may have lost the response after the server enabled the trigger.
      // Never replace a different trigger, even during a retry.
      session.check()
      const saved = await fetchRecord(authority, pkg, name, metadata.id).catch(
        () => undefined
      )
      session.check()
      const actual = saved?.properties
      if (
        saved?.deletedAt ||
        !actual ||
        actual.enabled !== properties.enabled ||
        actual.label !== properties.label ||
        readReference(actual.callable)?.path !== properties.callable ||
        hashKey([actual.source]) !== hashKey([properties.source])
      )
        throw error
    }
  }
}

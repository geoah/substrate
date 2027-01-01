import { hashKey } from "@tanstack/react-query"

import { splitKind } from "@/lib/api/http"
import { applyVocabulary, planVocabulary } from "@/lib/api/kinds"
import { fetchRecord, putRecord } from "@/lib/api/records"
import { sessionRequest } from "@/lib/api/session"
import { ApiError, readReference } from "@/lib/api/types"
import { FUNCTION_KIND, KIND_KIND, PACKAGE_KIND } from "@/lib/core-kinds"

import type { Document, Plan } from "./recipes"

// A committed batch can lose its reply. Only accept the original version
// of every document, including the function body and all of its grants.
// Declaration records project a few extra fields and expand write grants.
async function matchesDeclaration(doc: Document) {
  const { authority, pkg, name } = splitKind(doc.kind)
  const row = await fetchRecord(authority, pkg, name, doc.metadata.id)
  if (
    row.deletedAt ||
    row.version !== 1 ||
    row.id !== doc.metadata.id ||
    row.kind !== doc.kind
  )
    return false
  const saved = { ...row.properties }
  delete saved.title
  delete saved.version
  if (doc.kind === PACKAGE_KIND) delete saved.declaredBy
  if (
    (doc.kind === PACKAGE_KIND || doc.kind === KIND_KIND) &&
    saved.source === "installed"
  )
    delete saved.source
  const wanted = { ...doc.data }
  if (doc.kind === FUNCTION_KIND && wanted.permissions) {
    const grants = wanted.permissions as { writes: string[] }
    wanted.permissions = {
      ...grants,
      writes: grants.writes.map((id) => ({ ref: `${KIND_KIND}/${id}` })),
    }
  }
  return hashKey([saved]) === hashKey([wanted])
}

async function installedPlan(plan: Plan) {
  const checks = await Promise.all(plan.declarations.map(matchesDeclaration))
  return checks.length > 0 && checks.every(Boolean)
}

// Vocabulary apply merges. A starter recipe is only for a *new* package.
// Check against the server, including packages with no kinds of their own.
async function requireUnused(doc: Document) {
  const { authority, pkg, name } = splitKind(doc.kind)
  try {
    const saved = await fetchRecord(authority, pkg, name, doc.metadata.id)
    if (saved.deletedAt)
      throw new Error(
        `${doc.metadata.id} was deleted. Choose a new package name to start again.`
      )
  } catch (error) {
    if (error instanceof ApiError && error.code === "not_found") return
    throw error
  }
  throw new Error(
    `${doc.metadata.id} already exists. Choose another name to keep your current setup.`
  )
}

export async function checkPlan(draft: Plan, resume = false) {
  const { declarations, trigger } = draft
  const session = sessionRequest()
  if (resume && trigger) {
    await requireUnused(trigger)
    session.check()
    if (!(await installedPlan(draft)))
      throw new Error(
        "The saved collection or function differs from this plan. Check the original source field and package."
      )
    return
  }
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
  onInstalled: () => void,
  resume = false
) {
  const session = sessionRequest()
  if (resume) {
    await checkPlan(plan, true)
    session.check()
    onInstalled()
  } else if (!installed) {
    await checkPlan(plan)
    session.check()
    try {
      await applyVocabulary(plan.declarations)
    } catch (error) {
      session.check()
      if (
        error instanceof ApiError &&
        error.status >= 400 &&
        error.status < 500
      )
        throw error
      if (!(await installedPlan(plan).catch(() => false))) throw error
    }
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
      session.check()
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

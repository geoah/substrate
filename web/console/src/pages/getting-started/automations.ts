import {
  FUNCTION_KIND,
  KIND_KIND,
  PACKAGE_KIND,
  TRIGGER_KIND,
} from "@/lib/core-kinds"

type Watch = {
  sourceKind: string
  property: string
  packageName: string
}

type Automation = {
  kind: string
  definition: Record<string, unknown>
  callable: string
  description: string
  label: string
  alsoWatch?: string
  source: (resultKind: string) => string
}

/** A record trigger is data. Apply it only after the vocabulary batch that
 * declares its callable has succeeded. The recipe supplies code and grants,
 * never the keyword or the message. */
export function recordAutomation(
  {
    sourceKind,
    property,
    keyword,
    packageName,
  }: Watch & { keyword: string | null },
  recipe: Automation
) {
  if (!/^[a-z][a-z0-9]*$/.test(packageName))
    throw new Error("Choose a package name in lowercase letters and digits.")
  const pkg = { authority: "~", package: packageName }
  const packageId = `~/${packageName}`
  const resultKind = `${packageId}/${recipe.kind}`
  const callable = `${packageId}/${recipe.callable}`

  if (
    !/^(?:~|[a-z0-9.-]+)\/[a-z][a-z0-9]*\/[a-z][a-z0-9]*$/.test(sourceKind) ||
    sourceKind === resultKind ||
    !/^[a-z][a-zA-Z0-9]*$/.test(property)
  )
    throw new Error("Choose one collection and a text field to watch.")
  // Only an explicit null watches all text. An empty search is a mistake.
  const term = keyword === null ? null : keyword.trim()
  if (term !== null && (!term || /[\p{Cc}\p{Bidi_Control}]/u.test(term)))
    throw new Error("Enter a line of text to look for.")

  const field = `record.properties["${property}"]`
  const changed = recipe.alsoWatch
    ? `("${property}" in change.changed || "${recipe.alsoWatch}" in change.changed)`
    : `"${property}" in change.changed`
  const conditions = [
    "record != null",
    // Coalescing happens before the guard. A later label change would
    // otherwise hide a subject arriving in the same sync batch.
    `(change.op == "create" || ("changed" in change && ${changed}))`,
    `"${property}" in record.properties`,
    `type(${field}) == string`,
  ]
  if (term !== null) {
    // Quote the literal for RE2, then the whole pattern for the CEL string.
    const pattern = "(?i)" + term.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")
    conditions.push(`${field}.matches(${JSON.stringify(pattern)})`)
  }

  const declarations = [
    { kind: PACKAGE_KIND, metadata: { id: packageId }, data: pkg },
    {
      kind: KIND_KIND,
      metadata: { id: resultKind },
      data: {
        ...pkg,
        names: { singular: recipe.kind },
        ...recipe.definition,
      },
    },
    {
      kind: FUNCTION_KIND,
      metadata: { id: callable },
      data: {
        ...pkg,
        description: recipe.description,
        runtime: "python",
        permissions: { writes: [resultKind] },
        source: recipe.source(resultKind),
      },
    },
  ]
  const trigger = {
    kind: TRIGGER_KIND,
    metadata: { id: `${packageName}-${recipe.kind}`, ifVersion: 0 },
    data: {
      properties: {
        label: term === null ? recipe.label : `${recipe.label} “${term}”`,
        enabled: true,
        source: {
          record: {
            kinds: [sourceKind],
            ops: ["create", "update"],
            when: conditions.join(" && "),
          },
        },
        callable: `${FUNCTION_KIND}/${callable}`,
      },
    },
  }
  return { declarations, trigger, resultKind }
}

export function automationPlan(watch: Watch & { keyword: string }) {
  return recordAutomation(watch, {
    kind: "followup",
    definition: {
      label: { singular: "Follow-up", plural: "Follow-ups" },
      description: `Text matched in ${watch.sourceKind} and a link to the original record.`,
      displayTemplate: "{text}",
      properties: {
        text: { type: "string" },
        source: { type: "reference" },
        done: { type: "bool" },
      },
    },
    callable: "flag",
    description: "Create one follow-up per match and keep any edits you make.",
    label: "Follow up on",
    // A deleted row retains a version. if_absent would restore it.
    source: (resultKind) => `def main(input, host):
    record = (input.get("envelope") or {}).get("record")
    if not record:
        return {}
    source = record["kind"] + "/" + record["id"]
    host.effects.put(
        "${resultKind}", host.ids.minted(source),
        properties={"text": record["properties"]["${watch.property}"],
                    "source": source, "done": False},
        if_version=0, on_conflict="yield")
    return {}
`,
  })
}

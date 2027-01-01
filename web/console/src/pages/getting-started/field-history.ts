import { recordAutomation } from "./automations"

export function fieldHistoryPlan(input: {
  sourceKind: string
  property: string
  packageName: string
}) {
  const { sourceKind, property } = input
  if (!sourceKind.startsWith("~/"))
    throw new Error("Choose a text field in one of your local collections.")

  return recordAutomation(
    { ...input, keyword: null },
    {
      kind: "snapshot",
      definition: {
        label: { singular: "Snapshot", plural: "Snapshots" },
        description: `The value of ${property} on ${sourceKind} when the trigger ran.`,
        displayTemplate: "{text}",
        properties: {
          text: { type: "text" },
          sourceVersion: { type: "int" },
          source: {
            type: "reference",
            kind: sourceKind,
            mustExist: true,
            onDelete: "cascade",
          },
        },
      },
      callable: "capture",
      description:
        "Save one snapshot per version of the record observed by the trigger.",
      label: `Save snapshots of ${sourceKind} · ${property}`,
      // A delivery sees the current record. Several pending changes can
      // therefore observe the same version, even without coalescing.
      source: (resultKind) => `def main(input, host):
    record = (input.get("envelope") or {}).get("record")
    if not record:
        return {}
    source = record["kind"] + "/" + record["id"]
    version = host.version(record)
    host.effects.put(
        "${resultKind}", host.ids.minted(source, str(version)),
        properties={"source": source, "sourceVersion": version,
                    "text": record["properties"]["${property}"]},
        if_version=0, on_conflict="yield")
    return {}
`,
    }
  )
}

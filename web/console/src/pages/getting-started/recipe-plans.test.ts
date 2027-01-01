import { expect, it } from "vitest"

import { automationPlan } from "./automations"
import { fieldHistoryPlan } from "./field-history"
import { mailLinksPlan } from "./mail-links"
import {
  coachPlan,
  collectionPlan,
  planYaml,
  recipes,
  type Plan,
} from "./recipes"
import { textFunctionPlan } from "./text-function"

// TestGettingStartedPlans applies this very stream and runs its triggers.
// Refresh from web/console with pnpm exec vitest run recipe-plans.test.ts -u.
it("keeps the engine fixture in sync with the reviewed recipe YAML", async () => {
  const places = recipes.find((r) => r.id === "places")
  const coach = recipes.find((r) => r.id === "coach")
  const tidy = recipes.find((r) => r.id === "cleanlist")
  if (
    places?.action !== "collection" ||
    coach?.action !== "agent" ||
    tidy?.action !== "function"
  )
    throw new Error("Missing starter lessons")

  const plans: Plan[] = [
    collectionPlan(places),
    coachPlan(coach, "openai:gpt-6.2-sol", coach.prompt, 50),
    textFunctionPlan({
      package: tidy.package,
      name: tidy.name,
      contains: "a.",
      unique: true,
      sort: true,
    }),
  ]
  for (const recipe of recipes) {
    if (recipe.action !== "watch") continue
    const input = {
      packageName: recipe.package,
      mail: !!recipe.source,
      sourceKind: recipe.source ?? "~/trips/place",
      property: recipe.property ?? (recipe.history ? "reason" : "name"),
      keyword: recipe.keyword ?? "",
    }
    if (recipe.history) plans.push(fieldHistoryPlan(input))
    else if (recipe.extractLinks) plans.push(mailLinksPlan(input))
    else plans.push(automationPlan(input))
  }

  await expect(plans.map(planYaml).join("---\n")).toMatchFileSnapshot(
    "../../../../../internal/engine/testdata/getting_started.yaml.golden"
  )
})

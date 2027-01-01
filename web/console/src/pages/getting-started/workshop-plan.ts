import { z } from "zod"

import type { KindInfo } from "@/lib/api/types"

import { automationPlan } from "./automations"
import { draftLine, kindDraftSchema } from "./draft-kind"
import { planTurn } from "./planning-chat"
import { collectionPlan, type Plan } from "./recipes"
import { textFunctionDraft, textFunctionPlan } from "./text-function"
import { viewFields, viewFilters, viewProperties } from "./view-fields"

export type Project =
  | { action: "collection" | "function" }
  | { action: "watch"; sourceKind: string; property: string }
  | { action: "view"; kind: KindInfo }

const questions = z.strictObject({
  summary: draftLine,
  questions: z
    .tuple([draftLine, draftLine])
    .refine(([a, b]) => a.trim() !== b.trim()),
})
const match = z.strictObject({
  package: kindDraftSchema.shape.package,
  keyword: draftLine.max(100).trim(),
})
const view = z.strictObject({
  name: draftLine.max(80).trim(),
  columns: z.array(z.string()).min(1),
  sort: z.string().optional(),
  filter: z.string().optional(),
})

export type Step = { thread: string } & (
  { round: 1 | 2; ask: z.infer<typeof questions> } | { plan: Plan }
)

function instructions(project: Project) {
  switch (project.action) {
    case "collection":
      return `Design one new kind of record. Identify what one record means and the most useful details to keep. Choose a new package and a singular kind name, each one lowercase word. Give up to eight unique camelCase fields, starting with name (string). Avoid title, at, endsAt and dueAt. Types are string, int, float, bool and date (YYYY-MM-DD). Use matching JSON values from one fictional example record.
Proposal format: {"package":"garden","name":"plant","description":"One plant and its watering needs.","fields":[{"name":"name","type":"string","example":"Basil"},{"name":"waterEveryDays","type":"int","example":3}]}`
    case "function":
      return `Design a tool that cleans pasted lists. It always trims whitespace and removes empty lines. Optionally keep only lines containing a literal phrase (case-insensitive), drop exact duplicates, or sort alphabetically ignoring case. Ask about the desired output, never ask for real list contents. Choose a new package and descriptive tool name, each one lowercase word (up to 30 letters). Omit contains for all lines. Never provide code.
Proposal format: {"package":"tidy","name":"cleanlist","unique":true,"sort":false}`
    case "watch":
      return `Plan a follow-up automation for ${project.sourceKind}, field ${project.property}. It saves a follow-up with a link whenever the field is created or changed and contains one literal phrase, ignoring case. Find a phrase that distinguishes wanted matches from false positives. No regex, other actions, external messages or backfill. Choose an unused package name in lowercase letters.
Proposal format: {"package":"renewals","keyword":"renewal due"}`
    case "view": {
      const { columns, sorts } = viewFields(project.kind)
      const filters = viewFilters(project.kind)
      const choices = Object.fromEntries(
        filters.map(({ value, label }) => [value, label])
      )
      return `Design a saved table view of ${project.kind.identity}. Find which records to show, columns and sort order. Allowed columns (first always included): ${JSON.stringify(columns)}. Allowed sort choices: ${JSON.stringify(sorts)}. Choose at most one filter key from ${JSON.stringify(choices)}. Omit filter for all records. No changes to records.
Proposal format: ${JSON.stringify({ name: "Recently updated", columns: columns.slice(0, 3), sort: "updatedAt:desc", filter: filters[0]?.value })}`
    }
  }
}

// Only the owner's selection can bind a collection or field. A reply never
// gets to choose a write, supply a trigger expression or emit a function.
function proposal(project: Project, reply: unknown): Plan {
  switch (project.action) {
    case "collection":
      return collectionPlan(kindDraftSchema.parse(reply))
    case "function": {
      const config = textFunctionDraft.parse(reply)
      return { ...textFunctionPlan(config), cleanup: config }
    }
    case "watch": {
      const { package: packageName, keyword } = match.parse(reply)
      const watch = {
        sourceKind: project.sourceKind,
        property: project.property,
        keyword,
      }
      return { ...automationPlan({ ...watch, packageName }), watch }
    }
    case "view": {
      const draft = { ...view.parse(reply), collection: project.kind.identity }
      viewProperties(project.kind, draft)
      return { declarations: [], view: draft }
    }
  }
}

export async function consult({
  project,
  goal,
  model,
  previous,
  answers,
  revision,
  signal,
}: {
  project: Project
  goal: string
  model: string
  previous?: Step
  answers: string[]
  revision: string
  signal: AbortSignal
}): Promise<Step> {
  const start = !previous
  const clarify =
    previous &&
    "ask" in previous &&
    previous.round === 1 &&
    answers.some((a) => a?.trim())
  const details =
    previous && "ask" in previous
      ? previous.ask.questions.map((question, i) => ({
          question,
          answer: answers[i]?.trim() || "Use your judgment.",
        }))
      : revision.trim()
  const message = [
    `Goal: ${JSON.stringify(goal.trim())}`,
    instructions(project),
    "This is a design exercise in a guided form. Do not install anything, call a helper or use the ask tool. Review the available kinds for overlap and use relevant read-only lookups if needed. Keep private values out of the reply. Do not request passwords or keys. Reply only with JSON.",
    !start && `Owner's input: ${JSON.stringify(details)}`,
    start
      ? "First, give one useful observation and ask exactly two different short questions specific to this goal. Include practical choices. No proposal yet."
      : clarify
        ? "Propose now unless a material choice is still unclear. Only then ask one last pair of different questions."
        : "Return only the complete proposal now, incorporating the owner's input. No more questions.",
    (start || clarify) &&
      'Question format: {"summary":"One helpful sentence.","questions":["First question?","Second question?"]}',
    "Keep each text value to one line of 200 characters or fewer. Names of packages, kinds and fields have at most 40 characters.",
  ]
    .filter(Boolean)
    .join("\n")
  const { thread, reply } = await planTurn({
    message,
    model,
    thread: previous?.thread,
    signal,
  })
  const ask = questions.safeParse(reply)
  if (ask.success && (start || clarify))
    return { thread, round: start ? 1 : 2, ask: ask.data }
  if (start)
    throw new Error(
      "Moss didn’t return two questions. Try again or add a little more detail."
    )
  try {
    return { thread, plan: proposal(project, reply) }
  } catch {
    throw new Error(
      "Moss couldn’t turn that into a valid proposal. Adjust your input and try again."
    )
  }
}

import { z } from "zod"

import type { KindInfo } from "@/lib/api/types"

import { automationPlan } from "./automations"
import { draftLine, kindDraftSchema } from "./draft-kind"
import { InvalidPlanReply, planTurn } from "./planning-chat"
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
const unsupported = z.strictObject({ unsupported: draftLine })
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
  | { round: 1; ask: z.infer<typeof questions> }
  | {
      round: 2
      ask: z.infer<typeof questions>
      answered: { question: string; answer: string }[]
    }
  | { plan: Plan }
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

// A validator error can quote an arbitrary key or value. Translate its
// location into one of the builder's rules before displaying or sending it.
function correctionFor(project: Project, error: unknown) {
  const issue = error instanceof z.ZodError ? error.issues[0] : undefined
  if (issue?.code === "unrecognized_keys")
    return "Include only the fields shown in the proposal format."
  switch (issue?.path[0]) {
    case "package":
    case "name":
      return project.action === "view"
        ? "Use a view name of up to 80 characters on one line."
        : "Start package and item names with a lowercase letter and use only lowercase letters and digits, up to 40 characters."
    case "description":
      return "Describe the kind on one line of up to 200 characters."
    case "fields":
      if (issue.path[2] === "name")
        return "Use short camelCase field names. Avoid title, at, endsAt, dueAt, constructor and prototype."
      if (typeof issue.path[1] === "number")
        return `Field ${issue.path[1] + 1} needs a string, int, float, date or bool with a matching example. Use YYYY-MM-DD for dates.`
      return "Use one to eight distinct fields, starting with name as a string."
    case "keyword":
      return "Match one nonempty phrase of up to 100 characters."
    case "contains":
      return "Use one phrase of up to 200 characters, or omit it to keep all lines."
    case "unique":
    case "sort":
      if (project.action === "function")
        return "Set unique and sort to true or false."
  }
  if (project.action === "view")
    return "Choose available columns, a listed sort order and at most one listed filter."
  if (project.action === "function")
    return "Include package, name, unique and sort. Keep the two names under 64 characters combined."
  return "Return a single complete proposal in the requested format."
}

export async function consult({
  project,
  goal,
  model,
  previous,
  answers,
  revision,
  correction,
  signal,
}: {
  project: Project
  goal: string
  model: string
  previous?: Step
  answers: string[]
  revision: string
  correction?: InvalidPlanReply
  signal: AbortSignal
}): Promise<Step> {
  const start = !previous
  const clarify =
    previous &&
    "ask" in previous &&
    previous.round === 1 &&
    answers.some((a) => a?.trim())
  const answered =
    previous && "ask" in previous
      ? previous.ask.questions.map((question, i) => ({
          question,
          answer: answers[i]?.trim() || "Use your judgment.",
        }))
      : undefined
  const message = [
    `Goal: ${JSON.stringify(goal.trim())}`,
    instructions(project),
    "This is a design exercise in a guided form. Do not install anything, call a helper or use the ask tool. Review the available kinds for overlap and use relevant read-only lookups if needed. Keep private values out of the reply. Do not request passwords or keys. Reply only with JSON.",
    !start && `Owner's input: ${JSON.stringify(answered ?? revision.trim())}`,
    start
      ? "First, give one useful observation and ask exactly two different short questions specific to this goal. Include practical choices. No proposal yet."
      : clarify
        ? "Propose now unless a material choice is still unclear. Only then ask one last pair of different questions."
        : "Return only the complete proposal now, incorporating the owner's input. No more questions.",
    (start || clarify) &&
      'Question format: {"summary":"One helpful sentence.","questions":["First question?","Second question?"]}',
    correction && `Correct the previous reply. ${correction.message}`,
    'At any stage, if this builder cannot meet the goal or requested change, reply instead with {"unsupported":"Briefly explain the limit and suggest a change within this builder."} Do not substitute a different project or silently drop a requirement.',
    "Keep each text value to one line of 200 characters or fewer. Names of packages, kinds and fields have at most 40 characters.",
  ]
    .filter(Boolean)
    .join("\n")
  const { thread, reply } = await planTurn({
    message,
    model,
    thread: previous?.thread ?? correction?.thread,
    signal,
  })
  const limit = unsupported.safeParse(reply)
  if (limit.success)
    throw new Error(`Moss can’t build that here. ${limit.data.unsupported}`)
  const ask = questions.safeParse(reply)
  if (ask.success && start) return { thread, round: 1, ask: ask.data }
  if (ask.success && clarify && answered)
    return { thread, round: 2, ask: ask.data, answered }
  if (start)
    throw new InvalidPlanReply(
      "Moss needs to give a short summary and ask exactly two different questions.",
      thread
    )
  try {
    return { thread, plan: proposal(project, reply) }
  } catch (error) {
    throw new InvalidPlanReply(
      `Moss’s proposal needs a correction. ${correctionFor(project, error)}`,
      thread
    )
  }
}

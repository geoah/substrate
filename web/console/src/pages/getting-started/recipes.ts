import { parse, stringify } from "yaml"
import { z } from "zod"

import { AGENT_KIND, KIND_KIND, PACKAGE_KIND } from "@/lib/core-kinds"
import { runsOnValue } from "@/lib/llm-models"

import { kindDraftSchema, type KindDraft } from "./draft-kind"
import { marks, type Primitive } from "./primitives"
import type { ViewDraft } from "./view-fields"
import source from "./recipes.yaml?raw"

const level = z.enum(["Beginner", "Intermediate", "Advanced"])
const topic = z.enum(Object.keys(marks) as Primitive[])
const words = z.object({
  id: z.string().min(1),
  level,
  title: z.string().min(1),
  shortTitle: z.string().min(1).optional(),
  topics: z
    .array(topic)
    .min(1)
    .refine((items) => new Set(items).size === items.length, "Duplicate topic.")
    .optional(),
  lesson: z.string().optional(),
  practice: z.string().optional(),
  description: z.string().min(1),
})
const reference = z.object({
  property: z.string(),
  target: z.string(),
  example: z.string(),
})
const recipe = z.discriminatedUnion("action", [
  words.extend({ action: z.literal("collection"), ...kindDraftSchema.shape }),
  words.extend({
    action: z.literal("link"),
    ...kindDraftSchema.shape,
    reference,
  }),
  words.extend({
    action: z.literal("agent"),
    agentLabel: z.string().min(1),
    package: z.string(),
    name: z.string(),
    prompt: z.string(),
  }),
  words.extend({
    action: z.literal("function"),
    package: kindDraftSchema.shape.package,
    name: kindDraftSchema.shape.name,
  }),
  words.extend({ action: z.literal("view") }),
  words.extend({
    action: z.literal("watch"),
    extractLinks: z.boolean().optional(),
    package: z.string(),
    keyword: z.string().optional(),
    history: z.boolean().optional(),
    source: z.string().optional(),
    property: z.string().optional(),
  }),
  words.extend({
    action: z.literal("provider"),
    provider: z.string(),
    chat: z.boolean().optional(),
    steps: z.array(z.string()),
    source: z.string(),
  }),
])

export const recipes = z
  .array(recipe)
  .refine(
    (entries) => new Set(entries.map((r) => r.id)).size === entries.length,
    "Each recipe needs a unique id."
  )
  .refine(
    (entries) =>
      entries.every(
        (r) => !!r.lesson === !!r.practice && !!r.lesson === !!r.topics
      ),
    "A lesson needs topics and a practice exercise."
  )
  .refine(
    (entries) =>
      entries.every(
        (r) =>
          r.action !== "link" ||
          entries.some(
            (c) =>
              c.action === "collection" &&
              `~/${c.package}/${c.name}` === r.reference.target
          )
      ),
    "A reference needs a matching starter collection."
  )
  .parse(parse(source))
export type Recipe = z.infer<typeof recipe>

// The same ordered sections feed the quick links on Home and the full guide.
export const courseSections = level.options.map((title) => ({
  title,
  step: title.toLowerCase(),
  lessons: recipes.filter((r) => r.level === title && r.lesson),
}))

export type Document = {
  kind: string
  metadata: { id: string }
  data: Record<string, unknown>
}

export type Plan = {
  declarations: Document[]
  resume?: boolean
  watch?: { sourceKind: string; property: string; keyword: string }
  view?: ViewDraft
  trigger?: Document
  resultKind?: string
  agent?: {
    id: string
    label: string
    model: string
    prompt: string
    cents: number
  }
  tool?: string
  cleanup?: { contains?: string; unique: boolean; sort: boolean }
  example?: KindDraft
  reference?: z.infer<typeof reference>
}

function header(pkg: string) {
  return {
    kind: PACKAGE_KIND,
    metadata: { id: `~/${pkg}` },
    data: { authority: "~", package: pkg },
  }
}

/** A draft can supply labels and scalar fields, never arbitrary declarations.
 * Examples stay outside the batch so a new collection starts empty. */
export function collectionPlan(
  draft: KindDraft,
  link?: Plan["reference"]
): Plan {
  const pkg = header(draft.package)
  const resultKind = `${pkg.metadata.id}/${draft.name}`
  const properties = Object.fromEntries(
    draft.fields.map((field) => [
      field.name,
      { type: field.type, ...(field.type === "bool" && { default: false }) },
    ])
  )
  return {
    resultKind,
    example: draft,
    reference: link,
    declarations: [
      pkg,
      {
        kind: KIND_KIND,
        metadata: { id: resultKind },
        data: {
          ...pkg.data,
          names: { singular: draft.name },
          description: draft.description,
          displayTemplate: "{name}",
          properties: {
            ...properties,
            ...(link && {
              [link.property]: {
                type: "reference",
                kind: link.target,
                mustExist: true,
              },
            }),
          },
        },
      },
    ],
  }
}

export function coachPlan(
  coach: Extract<Recipe, { action: "agent" }>,
  model: string,
  prompt: string,
  cents: number
): Plan {
  const pkg = header(coach.package)
  const agent = `${pkg.metadata.id}/${coach.name}`
  return {
    agent: { id: agent, label: coach.agentLabel, model, prompt, cents },
    declarations: [
      pkg,
      {
        kind: AGENT_KIND,
        metadata: { id: agent },
        data: {
          ...pkg.data,
          description: coach.description,
          prompt,
          purpose: "primary",
          runsOn: runsOnValue([model]),
          budgets: { spendCentsPerDay: cents },
        },
      },
    ],
  }
}

export function planYaml(plan: Plan) {
  return [...plan.declarations, ...(plan.trigger ? [plan.trigger] : [])]
    .map((doc) => stringify(doc, { lineWidth: 0 }))
    .join("---\n")
}

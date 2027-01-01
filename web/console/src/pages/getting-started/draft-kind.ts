import { z } from "zod"

// Moss supplies only names and example data. The console owns the authority,
// declaration documents and write operations, even for a valid response.
const word = z.string().regex(/^[a-z][a-z0-9]{0,39}$/)
export const draftLine = z
  .string()
  .max(200)
  .regex(/\S/)
  .regex(/^[^\p{Cc}\p{Bidi_Control}\p{Zl}\p{Zp}]+$/u)
const examples = {
  string: draftLine,
  int: z.int(),
  float: z.number(),
  bool: z.boolean(),
  date: z.iso.date(),
}
const reserved = new Set([
  "title",
  "at",
  "endsAt",
  "dueAt",
  "constructor",
  "prototype",
])
const field = z
  .strictObject({
    name: z
      .string()
      .regex(/^[a-z][a-zA-Z0-9]{0,39}$/)
      .refine((name) => !reserved.has(name)),
    type: z.enum(["string", "int", "float", "bool", "date"]),
    example: z.union([z.string(), z.number(), z.boolean()]),
  })
  .refine(({ type, example }) => examples[type].safeParse(example).success)

export const kindDraftSchema = z.strictObject({
  package: word,
  name: word,
  description: draftLine,
  fields: z
    .array(field)
    .min(1)
    .max(8)
    .refine(
      (fields) =>
        fields[0]?.name === "name" &&
        fields[0].type === "string" &&
        new Set(fields.map((f) => f.name)).size === fields.length
    ),
})

export type KindDraft = z.infer<typeof kindDraftSchema>

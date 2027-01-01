import { z } from "zod"

import { FUNCTION_KIND, PACKAGE_KIND } from "@/lib/core-kinds"

import { draftLine, kindDraftSchema } from "./draft-kind"

export const textFunctionDraft = z
  .strictObject({
    package: kindDraftSchema.shape.package,
    name: kindDraftSchema.shape.name,
    contains: draftLine.regex(/^[^\p{Cs}]+$/u).optional(),
    unique: z.boolean(),
    sort: z.boolean(),
  })
  // The engine offers the tool to Moss as <package>_<name>.
  .refine((draft) => draft.package.length + 1 + draft.name.length <= 64)

export function textFunctionPlan(input: z.infer<typeof textFunctionDraft>) {
  const draft = textFunctionDraft.parse(input)
  const pkg = { authority: "~", package: draft.package }
  const id = `~/${draft.package}`
  const tool = `${id}/${draft.name}`
  const description = ["Trim each line of a pasted list and drop empty lines."]
  const body = [
    'lines = [line.strip() for line in input["args"]["text"].splitlines()]',
    "lines = [line for line in lines if line]",
  ]
  if (draft.contains !== undefined) {
    // A JSON-quoted, single-line string is also a Python string literal.
    // Keep the phrase out of the model-facing tool description.
    body.push(
      `phrase = ${JSON.stringify(draft.contains)}.casefold()`,
      "lines = [line for line in lines if phrase in line.casefold()]"
    )
    description.push(
      "Keep only lines containing the saved phrase, ignoring case."
    )
  }
  if (draft.unique) {
    body.push("lines = list(dict.fromkeys(lines))")
    description.push("Keep the first occurrence of each exact line.")
  }
  if (draft.sort) {
    body.push("lines.sort(key=str.casefold)")
    description.push("Sort A to Z, ignoring case.")
  }
  body.push('return {"output": {"text": "\\n".join(lines)}}')
  const declarations = [
    { kind: PACKAGE_KIND, metadata: { id }, data: pkg },
    {
      kind: FUNCTION_KIND,
      metadata: { id: tool },
      data: {
        ...pkg,
        description: description.join(" "),
        runtime: "python",
        effect: "read",
        offer: { agents: true },
        arguments: [
          {
            name: "text",
            type: "string",
            required: true,
            description: "The list, one item per line.",
          },
        ],
        returns: [
          { name: "text", type: "string", description: "The cleaned list." },
        ],
        line: {
          icon: "tool",
          action: "Clean a list",
          doing: "Cleaning a list",
          done: "Cleaned a list",
        },
        source: `def main(input, host):\n    ${body.join("\n    ")}\n`,
      },
    },
  ]
  return { declarations, tool }
}

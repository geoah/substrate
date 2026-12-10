/** A builder's reply split into what the chat shows and what the preview
 * draws: the prose around one fenced `openui-lang` block, and the block. */
export interface ReplyParts {
  /** The words before the block, or the whole reply when there is none. */
  before: string
  /** The words after the block's closing fence. */
  after: string
  /** The program as far as it has arrived, or null with no block. */
  program: string | null
  /** The block's closing fence has not arrived yet. */
  open: boolean
  /** How many lines the program holds, blank ones aside. */
  lines: number
}

const OPENING = /^[ \t]*(`{3,}|~{3,})[ \t]*(openui-lang|openui)\b[^\n]*$/gm

/** Takes the program out of a reply, while it streams or once it is whole.
 * The last `openui-lang` block wins: the builder writes one, and a reply
 * that quotes an earlier one before its own means the later. An open
 * block (its fence not closed yet) is the program as far as it goes, a
 * half-written closing fence aside. */
export function extractProgram(reply: string): ReplyParts {
  let start = -1
  let fence = ""
  let bodyAt = 0
  for (const m of reply.matchAll(OPENING)) {
    start = m.index
    fence = m[1]
    bodyAt = m.index + m[0].length + 1
  }
  if (start < 0)
    return {
      before: reply.trim(),
      after: "",
      program: null,
      open: false,
      lines: 0,
    }

  const before = reply.slice(0, start).trim()
  const body = bodyAt <= reply.length ? reply.slice(bodyAt) : ""
  const closing = new RegExp(
    `^[ \\t]*\\${fence[0]}{${fence.length},}[ \\t]*$`,
    "m"
  )
  const close = closing.exec(body)
  if (close) {
    const program = body.slice(0, close.index).replace(/\n$/, "")
    const after = body.slice(close.index + close[0].length).trim()
    return { before, after, program, open: false, lines: countLines(program) }
  }
  // A closing fence half arrived is not the program's.
  const lastNl = body.lastIndexOf("\n")
  const partial = new RegExp(`^[ \\t]*\\${fence[0]}{1,${fence.length - 1}}$`)
  const program = partial.test(body.slice(lastNl + 1))
    ? body.slice(0, Math.max(lastNl, 0))
    : body
  return { before, after: "", program, open: true, lines: countLines(program) }
}

function countLines(program: string): number {
  return program.split("\n").filter((l) => l.trim() !== "").length
}

/** What the program says of itself in its three header comments. */
export interface ProgramHeader {
  name: string
  icon: string
  description: string
}

const HEADER =
  /^[ \t]*(?:#|\/\/)[ \t]*(name|icon|description)[ \t]*:[ \t]*(.*?)[ \t]*$/gim

/** Reads `# name:`, `# icon:` and `# description:`, each the first one
 * found; a missing one is `""`. */
export function readHeader(program: string): ProgramHeader {
  const out: ProgramHeader = { name: "", icon: "", description: "" }
  const seen = new Set<string>()
  for (const m of program.matchAll(HEADER)) {
    const key = m[1].toLowerCase() as keyof ProgramHeader
    if (seen.has(key)) continue
    seen.add(key)
    out[key] = m[2]
  }
  return out
}

/** Two programs the same but for whitespace at their ends and line ends. */
export function sameProgram(a: string, b: string): boolean {
  const norm = (s: string) =>
    s
      .replace(/\r\n/g, "\n")
      .split("\n")
      .map((l) => l.trimEnd())
      .join("\n")
      .trim()
  return norm(a) === norm(b)
}

/** Chat Markdown and record references. Model-authored HTML stays text. */

const BLOB_KIND = "substrate.reamde.dev/core/blob"

function splitRecordPath(path: string) {
  const authorityEnd = path.indexOf("/")
  if (authorityEnd <= 0) return undefined
  const authority = path.slice(0, authorityEnd)
  if (authority !== "~" && !authority.includes(".")) return undefined
  const packageEnd = path.indexOf("/", authorityEnd + 1)
  if (packageEnd <= authorityEnd + 1) return undefined
  const nameEnd = path.indexOf("/", packageEnd + 1)
  if (nameEnd <= packageEnd + 1) return undefined
  const id = path.slice(nameEnd + 1)
  if (!id) return undefined
  return { kind: path.slice(0, nameEnd), id }
}

export type Inline =
  | { type: "text"; text: string }
  | { type: "strong" | "emphasis" | "strike"; runs: Inline[] }
  | { type: "code"; text: string }
  | { type: "record"; kind: string; id: string; text: string }
  /** A stored picture, named by its record's address (decision record 0369). */
  | { type: "picture"; digest: string; alt: string }
  | { type: "webPicture"; href: string; alt: string }
  /** A web page: `href` is always an `http:` or `https:` URL. */
  | { type: "link"; href: string; text: string }

export type Block =
  | { type: "paragraph"; lines: Inline[][] }
  | { type: "heading"; level: number; runs: Inline[] }
  | { type: "list"; ordered: boolean; start: number; items: ListItem[] }
  | { type: "code"; text: string; language?: string }
  | { type: "quote"; blocks: Block[] }
  | { type: "thematicBreak" }
  | {
      type: "table"
      header: Inline[][]
      rows: Inline[][][]
      align: ("start" | "center" | "end")[]
    }

type ListItem = { checked?: boolean; blocks: Block[] }

/** A record path in prose: a dotted authority or `~`, the repository's own
 * (decision record 0259), a package, a kind name and an id. The lookbehind
 * keeps a URL's path from reading as one. */
const RECORD_PATH =
  /(?<![\w/.:@-])(~|[a-z0-9-]+(?:\.[a-z0-9-]+)+)\/([a-z][a-z0-9]*)\/([a-z][a-z0-9]*)\/([A-Za-z0-9][A-Za-z0-9_~.-]*)/g

/** The same grammar, anchored: a whole string that is one record path. */
const ONE_PATH =
  /^(~|[a-z0-9-]+(?:\.[a-z0-9-]+)+)\/([a-z][a-z0-9]*)\/([a-z][a-z0-9]*)\/([A-Za-z0-9][A-Za-z0-9_~.-]*)$/

/** An id as a sentence wrote it, without the full stops after it. */
function withoutStops(id: string): string {
  let end = id.length
  while (id[end - 1] === ".") end--
  return id.slice(0, end)
}

/** The whole string as one record path, or undefined. */
export function recordPathOf(
  text: string
): { kind: string; id: string } | undefined {
  const match = ONE_PATH.exec(text.trim())
  if (!match) return undefined
  const id = withoutStops(match[4])
  return { kind: `${match[1]}/${match[2]}/${match[3]}`, id }
}

/** Plain text with its record paths lifted out. */
function withRecords(text: string): Inline[] {
  const out: Inline[] = []
  let at = 0
  RECORD_PATH.lastIndex = 0
  for (let m = RECORD_PATH.exec(text); m; m = RECORD_PATH.exec(text)) {
    // A sentence's full stop is not part of the id.
    const id = withoutStops(m[4])
    const kind = `${m[1]}/${m[2]}/${m[3]}`
    const path = `${kind}/${id}`
    if (m.index > at) out.push({ type: "text", text: text.slice(at, m.index) })
    out.push({ type: "record", kind, id, text: path })
    at = m.index + path.length
    RECORD_PATH.lastIndex = at
  }
  if (at < text.length) out.push({ type: "text", text: text.slice(at) })
  return out
}

/** The record-link schemes: `substrate://`, the form the console's own
 * editor writes (decision record 0137), and `ref:`, which agents write too. */
const RECORD_SCHEMES = ["substrate://", "ref:"]

/** What markdown reads literally inside a link: a backslash escape before
 * ASCII punctuation, and a character reference (`&amp;`, `&#38;`, `&#x26;`).
 * One pass, so `\&amp;` stays the text `&amp;`. */
const UNESCAPE =
  /\\([!-/:-@[-`{-~])|&(?:#([0-9]{1,7})|#[xX]([0-9a-fA-F]{1,6})|([A-Za-z][A-Za-z0-9]{1,31}));/g

/** The named references models write; any other name stays as written. */
const NAMED = new Map([
  ["amp", "&"],
  ["lt", "<"],
  ["gt", ">"],
  ["quot", '"'],
  ["apos", "'"],
  ["nbsp", "\u00a0"],
])

function unescape(source: string): string {
  return source.replace(
    UNESCAPE,
    (whole, escaped?: string, dec?: string, hex?: string, name?: string) => {
      if (escaped !== undefined) return escaped
      if (name !== undefined) return NAMED.get(name) ?? whole
      const point = dec !== undefined ? Number(dec) : parseInt(hex ?? "", 16)
      const valid =
        point > 0 && point <= 0x10ffff && !(point >= 0xd800 && point <= 0xdfff)
      return valid ? String.fromCodePoint(point) : "\ufffd"
    }
  )
}

/** One link's run: a record, a web page, or, for any other target, the link
 * text with the target beside it, as text. The target is decoded first and
 * the scheme checked after, so a target is never an `href` unless it is
 * `http:` or `https:`, and `javascript:` in any spelling stays inert. */
function linkRun(label: string, written: string): Inline {
  const text = unescape(label)
  const target = unescape(written)
  const lower = target.toLowerCase()
  for (const scheme of RECORD_SCHEMES) {
    if (!lower.startsWith(scheme)) continue
    const hit = splitRecordPath(target.slice(scheme.length))
    if (hit) return { type: "record", ...hit, text: text || hit.id }
  }
  if (/^https?:\/\//.test(lower)) {
    try {
      const url = new URL(target)
      if (url.protocol === "http:" || url.protocol === "https:") {
        return { type: "link", href: url.href, text: text || target }
      }
    } catch {
      // Not a URL after all: shown as text below.
    }
  }
  return {
    type: "text",
    text: !text || text === target ? target : `${text} (${target})`,
  }
}

/** Markdown's whitespace inside a link: a space or a tab. */
function isSpace(c: string | undefined): boolean {
  return c === " " || c === "\t"
}

/** For each `[` of a line, the `]` that closes it: brackets balanced,
 * backslash escapes skipped. One pass over the line, so a reply full of
 * unmatched brackets costs what one without them does. */
function bracketPairs(line: string): Map<number, number> {
  const pairs = new Map<number, number>()
  const open: number[] = []
  for (let i = 0; i < line.length; i++) {
    const c = line[i]
    if (c === "\\") {
      i++
    } else if (c === "[") {
      open.push(i)
    } else if (c === "]") {
      const at = open.pop()
      if (at !== undefined) pairs.set(at, i)
    }
  }
  return pairs
}

/** How many characters one line's link targets may scan in total, past the
 * line itself. A target scan that fails can cover the rest of the line, and
 * a line of failed `](` openings would otherwise scan it once each: past
 * this, the rest of the line is read without links. */
function scanBudget(line: string): { left: number } {
  return { left: 4 * line.length + 4096 }
}

/** The link whose `[` is at `start` and whose `]` is at `close`:
 * `[text](target)` with an optional `"title"`, parentheses in the target
 * balanced. Undefined when the source there is not one. Every character the
 * target scan reads is charged to `work`. */
function linkAt(
  line: string,
  start: number,
  close: number,
  work: { left: number }
): { run: Inline; end: number } | undefined {
  if (line[close + 1] !== "(" || work.left <= 0) return undefined
  let i = close + 2
  const from = i
  const done = (to: number) => {
    work.left -= to - from
    return work.left > 0
  }
  while (isSpace(line[i])) i++
  let target: string
  if (line[i] === "<") {
    const end = line.indexOf(">", i + 1)
    if (!done(end < 0 ? line.length : end) || end < 0) return undefined
    target = line.slice(i + 1, end)
    i = end + 1
  } else {
    let parens = 0
    const begin = i
    for (; i < line.length; i++) {
      const c = line[i]
      if (c === "\\") i++
      else if (isSpace(c)) break
      else if (c === "(") parens++
      else if (c === ")" && parens-- === 0) break
    }
    if (!done(i)) return undefined
    target = line.slice(begin, Math.min(i, line.length))
  }
  while (isSpace(line[i])) i++
  const quote = line[i]
  if (quote === '"' || quote === "'") {
    // The closing quote is the first one no backslash escapes.
    let end = i + 1
    while (end < line.length && line[end] !== quote) {
      end += line[end] === "\\" ? 2 : 1
    }
    if (!done(end) || end >= line.length) return undefined
    i = end + 1
    while (isSpace(line[i])) i++
  }
  if (line[i] !== ")" || !target) return undefined
  return { run: linkRun(line.slice(start + 1, close), target), end: i + 1 }
}

/** One line's inline runs. */
export function inlineRuns(line: string): Inline[] {
  const out: Inline[] = []
  const open: { mark: string; runs: Inline[] }[] = []
  const pairs = bracketPairs(line)
  const work = scanBudget(line)
  const autolink = /<(https?:\/\/[^<>\s]+)>/iy
  const codeEnds = new Map<number, number>()
  const previousCode = new Map<number, number>()
  for (const { index, 0: mark } of line.matchAll(/`+/g)) {
    const previous = previousCode.get(mark.length)
    if (previous !== undefined) codeEnds.set(previous, index)
    previousCode.set(mark.length, index)
  }

  let plain = 0
  const current = () => open.at(-1)?.runs ?? out
  const flush = (end: number) => {
    if (plain >= end) return
    const text = line.slice(plain, end).replace(/\\([*_~`|\\<[])/g, "$1")
    current().push(...withRecords(text))
  }
  const unwind = () => {
    const frame = open.pop()!
    current().push({ type: "text", text: frame.mark }, ...frame.runs)
  }
  let i = 0
  while (i < line.length) {
    const c = line[i]
    if (c === "\\" && line[i + 1] && "*_~`|\\<[".includes(line[i + 1])) {
      i += 2
      continue
    }
    if (c === "`") {
      const width = line.slice(i).match(/^`+/)![0].length
      const end = codeEnds.get(i)
      if (end !== undefined) {
        flush(i)
        const raw = line.slice(i + width, end)
        const text =
          raw.startsWith(" ") && raw.endsWith(" ") && raw.trim()
            ? raw.slice(1, -1)
            : raw
        const path = recordPathOf(text)
        current().push(
          path ? { type: "record", ...path, text } : { type: "code", text }
        )
        i = plain = end + width
        continue
      }
      i += width
      continue
    }
    if (c === "<") {
      autolink.lastIndex = i
      const match = autolink.exec(line)
      if (match) {
        flush(i)
        current().push(linkRun(match[1], match[1]))
        i = plain = autolink.lastIndex
        continue
      }
    } else if (c === "!" && line[i + 1] === "[") {
      const close = pairs.get(i + 1)
      const link =
        close === undefined ? undefined : linkAt(line, i + 1, close, work)
      if (link?.run.type === "link" && link.run.href.startsWith("https://")) {
        const url = new URL(link.run.href)
        if (!url.username && !url.password) {
          flush(i)
          current().push({
            type: "webPicture",
            href: link.run.href,
            alt: unescape(line.slice(i + 2, close)),
          })
          i = plain = link.end
          continue
        }
      }
      if (link?.run.type === "record" && link.run.kind === BLOB_KIND) {
        flush(i)
        const alt = unescape(line.slice(i + 2, close))
        current().push({ type: "picture", digest: link.run.id, alt })
        i = plain = link.end
        continue
      }
    } else if (c === "[") {
      const close = pairs.get(i)
      const link =
        close === undefined ? undefined : linkAt(line, i, close, work)
      if (link) {
        flush(i)
        current().push(link.run)
        i = plain = link.end
        continue
      }
    }
    if (c === "*" || c === "_" || c === "~") {
      let end = i + 1
      while (line[end] === c) end++
      const width = end - i
      const before = line[i - 1] ?? " "
      const after = line[end] ?? " "
      const inWord =
        c === "_" && /[\p{L}\p{N}]/u.test(before) && /[\p{L}\p{N}]/u.test(after)
      if (!inWord && (c === "~" ? width === 2 : width <= 3)) {
        let left = width
        if (!/\s/.test(before)) {
          while (left > 0) {
            const match = open.findLastIndex(
              ({ mark }) => mark[0] === c && mark.length <= left
            )
            if (match === -1) break
            flush(i)
            while (open.length > match + 1) unwind()
            const { mark, runs } = open.pop()!
            current().push({
              type:
                c === "~"
                  ? "strike"
                  : mark.length === 2
                    ? "strong"
                    : "emphasis",
              runs,
            })
            left -= mark.length
            plain = i += mark.length
          }
        }
        if (left > 0 && !/\s/.test(after) && open.length < 24) {
          flush(i)
          if (left === 3) open.push({ mark: c.repeat(2), runs: [] })
          open.push({ mark: c.repeat(left === 3 ? 1 : left), runs: [] })
          plain = end
        }
      }
      i = end
      continue
    }
    i++
  }
  flush(line.length)
  while (open.length > 0) unwind()
  return out
}

const HEADING = /^ {0,3}(#{1,6})(?:[ \t]+|$)(.*)$/
const FENCE = /^( {0,3})(`{3,}|~{3,})(.*)$/
const FENCE_END = /^ {0,3}(`{3,}|~{3,})[ \t]*$/
const CODE_INDENT = /^(?: {4}|\t)/
const RULE = /^ {0,3}(?:(?:-[ \t]*){3,}|(?:\*[ \t]*){3,}|(?:_[ \t]*){3,})$/
const QUOTE = /^ {0,3}> ?/
const LIST = /^( {0,3})([-*+•]|\d{1,9}[.)])(?:\t| {1,4}(?! )| (?= {4})|$)/
const TASK = /^\[([ xX])\](?:[ \t]+|$)/

function listMarker(line: string) {
  const match = LIST.exec(line)
  if (!match || RULE.test(line)) return undefined
  const number = parseInt(match[2], 10)
  return {
    indent: match[1].length,
    mark: match[2].at(-1),
    content: Math.max(match[0].length, match[1].length + match[2].length + 1),
    ordered: !Number.isNaN(number),
    number,
  }
}

function readList(
  lines: string[],
  at: number,
  first: NonNullable<ReturnType<typeof listMarker>>,
  depth: number
) {
  const items: ListItem[] = []
  let i = at
  const sameList = (marker: ReturnType<typeof listMarker>) =>
    marker !== undefined &&
    marker.mark === first.mark &&
    marker.indent < first.content

  while (i < lines.length) {
    const marker = listMarker(lines[i])
    if (!marker || !sameList(marker)) break
    const content = lines[i++].slice(marker.content)
    const task = TASK.exec(content)
    const item = [task ? content.slice(task[0].length) : content]
    // An empty item still has an indentation column after its marker.
    const padding = " ".repeat(marker.content)
    while (i < lines.length) {
      if (!lines[i].trim()) {
        let next = i + 1
        while (next < lines.length && !lines[next].trim()) next++
        if (lines[next]?.startsWith(padding)) {
          item.push("")
          i = next
          continue
        }
        if (lines[next] && sameList(listMarker(lines[next]))) i = next
        break
      }
      if (!lines[i].startsWith(padding)) break
      item.push(lines[i++].slice(marker.content))
    }
    items.push({
      checked: task ? task[1] !== " " : undefined,
      blocks: parseBlocks(item, depth + 1),
    })
  }
  return {
    block: {
      type: "list",
      ordered: first.ordered,
      start: first.number,
      items,
    } satisfies Block,
    end: i,
  }
}

/** Split on pipes outside code spans, including pipes escaped in prose or code. */
function tableCells(line: string): string[] {
  const cells: string[] = []
  const row = line.trim().replace(/^\|/, "")
  let start = 0
  let cell = ""
  let code = 0
  for (const { index, 0: token } of row.matchAll(/\\[^\n]|`+|\|/g)) {
    cell += row.slice(start, index)
    start = index + token.length
    if (token === "|" && code === 0) {
      cells.push(cell.trim())
      cell = ""
    } else {
      if (token[0] === "`") {
        if (code === 0) code = token.length
        else if (code === token.length) code = 0
      }
      cell += token === "\\|" ? "|" : token
    }
  }
  if (start < row.length || cell || cells.length === 0) {
    cells.push((cell + row.slice(start)).trim())
  }
  return cells
}

function readTable(lines: string[], at: number, streaming: boolean) {
  const delimiter = lines[at + 1]?.trim()
  if (
    !lines[at].includes("|") ||
    (delimiter && !/^[|:\- \t]+$/.test(delimiter))
  )
    return
  const rules = delimiter ? tableCells(delimiter) : []
  const header = tableCells(lines[at])
  const complete =
    header.length === rules.length &&
    rules.every((rule) => /^:?-+:?$/.test(rule))
  // A pipe-led header can be drawn while its alignment row arrives.
  const provisional =
    streaming &&
    at >= lines.length - 2 &&
    lines[at].trimStart().startsWith("|") &&
    header.some(Boolean)
  if (!complete && !provisional) return
  const align = header.map((_, column) => {
    const rule = complete ? rules[column] : ""
    return rule.endsWith(":")
      ? rule.startsWith(":")
        ? "center"
        : "end"
      : "start"
  })
  const rows: Inline[][][] = []
  let i = at + 2
  // Short rows can expand into many empty cells. Bound the rendered grid.
  while (
    lines[i]?.includes("|") &&
    !QUOTE.test(lines[i]) &&
    !HEADING.test(lines[i]) &&
    !FENCE.test(lines[i]) &&
    !listMarker(lines[i]) &&
    (rows.length + 1) * header.length <= 20_000
  ) {
    const cells = tableCells(lines[i++])
    rows.push(header.map((_, column) => inlineRuns(cells[column] ?? "")))
  }
  return {
    block: {
      type: "table",
      header: header.map(inlineRuns),
      align,
      rows,
    } satisfies Block,
    end: i,
  }
}

function parseBlocks(
  lines: string[],
  depth: number,
  streaming = false
): Block[] {
  if (depth >= 24) {
    return [
      {
        type: "paragraph",
        lines: lines.map((text) => [{ type: "text", text }]),
      },
    ]
  }
  const blocks: Block[] = []
  let paragraph: string[] = []
  const flush = () => {
    if (paragraph.length) {
      blocks.push({ type: "paragraph", lines: paragraph.map(inlineRuns) })
      paragraph = []
    }
  }

  let i = 0
  while (i < lines.length) {
    const line = lines[i]
    const fence = FENCE.exec(line)
    const heading = HEADING.exec(line)
    const quote = QUOTE.exec(line)
    const marker = listMarker(line)
    const setext = paragraph.length && /^ {0,3}(=+|-+)[ \t]*$/.exec(line)
    if (!line.trim()) {
      flush()
      i++
    } else if (paragraph.length === 0 && CODE_INDENT.test(line)) {
      const body: string[] = []
      while (
        i < lines.length &&
        (CODE_INDENT.test(lines[i]) || !lines[i].trim())
      ) {
        const codeLine = lines[i++]
        body.push(codeLine.trim() ? codeLine.replace(CODE_INDENT, "") : "")
      }
      while (body.at(-1) === "") body.pop()
      blocks.push({ type: "code", text: body.join("\n") })
    } else if (fence && (fence[2][0] === "~" || !fence[3].includes("`"))) {
      flush()
      const body: string[] = []
      for (i++; i < lines.length; i++) {
        const close = FENCE_END.exec(lines[i])?.[1]
        if (
          close &&
          close[0] === fence[2][0] &&
          close.length >= fence[2].length
        )
          break
        body.push(
          lines[i].replace(/^ {1,3}/, (spaces) => spaces.slice(fence[1].length))
        )
      }
      blocks.push({
        type: "code",
        language: fence[3].trim().split(/\s+/, 1)[0] || undefined,
        text: body.join("\n"),
      })
      i++
    } else if (heading) {
      flush()
      blocks.push({
        type: "heading",
        level: heading[1].length,
        runs: inlineRuns(heading[2].replace(/(?:^|[ \t]+)#+[ \t]*$/, "")),
      })
      i++
    } else if (setext) {
      blocks.push({
        type: "heading",
        level: setext[1][0] === "=" ? 1 : 2,
        runs: inlineRuns(paragraph.join(" ")),
      })
      paragraph = []
      i++
    } else if (RULE.test(line)) {
      flush()
      blocks.push({ type: "thematicBreak" })
      i++
    } else if (quote) {
      flush()
      const quoted: string[] = []
      while (i < lines.length && QUOTE.test(lines[i]))
        quoted.push(lines[i++].replace(QUOTE, ""))
      blocks.push({ type: "quote", blocks: parseBlocks(quoted, depth + 1) })
    } else if (
      marker &&
      (!paragraph.length || !marker.ordered || marker.number === 1)
    ) {
      flush()
      const { block, end } = readList(lines, i, marker, depth)
      blocks.push(block)
      i = end
    } else {
      const table =
        !paragraph.length || line.trimStart().startsWith("|")
          ? readTable(lines, i, streaming)
          : undefined
      if (table) {
        flush()
        blocks.push(table.block)
        i = table.end
      } else {
        paragraph.push(line)
        i++
      }
    }
  }
  flush()
  return blocks
}

/** Parse the reply, including the unfinished blocks of a streaming reply. */
export function chatBlocks(text: string, streaming = false): Block[] {
  const limit = 200_000
  const lines = text.slice(0, limit).replace(/\r\n?/g, "\n").split("\n")
  const blocks = parseBlocks(lines, 0, streaming && text.length <= limit)
  if (text.length > limit) {
    blocks.push({
      type: "paragraph",
      lines: [[{ type: "text", text: text.slice(limit) }]],
    })
  }
  return blocks
}

/** The web pages a reply links, in the order it first links each. */
export function replyLinks(text: string): { href: string; text: string }[] {
  const seen = new Map<string, string>()
  const walk = (runs: Inline[]) => {
    for (const run of runs) {
      if (run.type === "link" && !seen.has(run.href)) {
        seen.set(run.href, run.text)
      } else if ("runs" in run) {
        walk(run.runs)
      }
    }
  }
  const visit = (block: Block) => {
    switch (block.type) {
      case "paragraph":
        block.lines.forEach(walk)
        break
      case "heading":
        walk(block.runs)
        break
      case "list":
        block.items.forEach((item) => item.blocks.forEach(visit))
        break
      case "quote":
        block.blocks.forEach(visit)
        break
      case "table":
        block.header.forEach(walk)
        block.rows.forEach((row) => row.forEach(walk))
        break
    }
  }
  chatBlocks(text).forEach(visit)
  return [...seen].map(([href, text]) => ({ href, text }))
}

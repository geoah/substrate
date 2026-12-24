/** Pure parser for Substrate's deterministic workspace review format and
 * published pull request receipts. Returns plain strings only — never HTML. */

export type DiffLineKind = "context" | "add" | "del"

export interface DiffLine {
  kind: DiffLineKind
  text: string
  oldLine: number | null
  newLine: number | null
}

export interface DiffHunk {
  header: string
  oldStart: number
  oldCount: number
  newStart: number
  newCount: number
  lines: DiffLine[]
}

export type DiffFileStatus = "added" | "deleted" | "modified"

export interface DiffFile {
  path: string
  oldMode: string
  newMode: string
  status: DiffFileStatus
  additions: number
  deletions: number
  hunks: DiffHunk[]
}

export interface ParsedWorkspaceReview {
  repository: string
  base: string
  baseSha: string
  baseUpdate?: { number: number; head: string; previousBase: string }
  branch: string
  revision: number | null
  verified: boolean | null
  outputDigest: string
  files: DiffFile[]
  totalAdditions: number
  totalDeletions: number
}

/** What a `workspace_publish` call proposes: the review of its draft and the
 * words of the pull request. */
export interface ProposedChange {
  review: ParsedWorkspaceReview
  rawReview: string
  title?: string
  body?: string
  /** The GitHub account that opens it, without the digest that pins it. */
  account?: string
  /** The open pull request that it goes to. Null opens a new one, undefined
   * where that is not known. */
  updates?: number | null
  /** That pull request has this revision of the draft already. */
  published?: boolean
  /** That pull request gets this title and description for its own. */
  rewords?: boolean
}

export interface PublishedPullRequest {
  number: number
  url: string
  branch?: string
}

/** Decode a Go double-quoted `%q` string literal into plain Unicode text.
 * Returns null if the literal is malformed or not double-quoted. */
export function unquoteGoString(raw: string): string | null {
  const s = raw.endsWith("\r") ? raw.slice(0, -1) : raw
  if (s.length < 2 || !s.startsWith('"') || !s.endsWith('"')) return null
  let out = ""
  for (let i = 1; i < s.length - 1; i++) {
    const ch = s[i]
    if (ch === '"') return null
    if (ch !== "\\") {
      out += ch
      continue
    }
    i++
    if (i >= s.length - 1) return null
    const esc = s[i]
    switch (esc) {
      case "a":
        out += "\x07"
        break
      case "b":
        out += "\b"
        break
      case "f":
        out += "\f"
        break
      case "n":
        out += "\n"
        break
      case "r":
        out += "\r"
        break
      case "t":
        out += "\t"
        break
      case "v":
        out += "\v"
        break
      case "\\":
        out += "\\"
        break
      case '"':
        out += '"'
        break
      case "'":
        out += "'"
        break
      case "x": {
        const hex = s.slice(i + 1, i + 3)
        if (!/^[0-9a-fA-F]{2}$/.test(hex)) return null
        out += String.fromCharCode(Number.parseInt(hex, 16))
        i += 2
        break
      }
      case "u": {
        const hex = s.slice(i + 1, i + 5)
        if (!/^[0-9a-fA-F]{4}$/.test(hex)) return null
        const cp = Number.parseInt(hex, 16)
        out += String.fromCodePoint(cp)
        i += 4
        break
      }
      case "U": {
        const hex = s.slice(i + 1, i + 9)
        if (!/^[0-9a-fA-F]{8}$/.test(hex)) return null
        const cp = Number.parseInt(hex, 16)
        if (cp > 0x10ffff) return null
        out += String.fromCodePoint(cp)
        i += 8
        break
      }
      default: {
        const oct = s.slice(i, i + 3)
        if (!/^[0-7]{3}$/.test(oct)) return null
        out += String.fromCharCode(Number.parseInt(oct, 8))
        i += 2
        break
      }
    }
  }
  return out
}

const FILE_HEADER_RE =
  /^File (".*") \((absent|100644|100755) to (absent|100644|100755)\)$/
const HUNK_HEADER_RE = /^@@ -(\d+),(\d+) \+(\d+),(\d+) @@$/
const BASE_AT_RE = /^Base (.+) at ([0-9a-fA-F]+)$/

function fileStatus(oldMode: string, newMode: string): DiffFileStatus {
  if (oldMode === "absent") return "added"
  if (newMode === "absent") return "deleted"
  return "modified"
}

/** Parse the deterministic diff produced by `internal/agentgithub/review.go`.
 * Returns null when the text does not look like a workspace review. */
export function parseWorkspaceReview(
  raw: string
): ParsedWorkspaceReview | null {
  if (!raw.trim()) return null
  const lines = raw.replace(/\r\n/g, "\n").split("\n")

  let repository = ""
  let base = ""
  let baseSha = ""
  let baseUpdate: ParsedWorkspaceReview["baseUpdate"]
  let branch = ""
  let revision: number | null = null
  let verified: boolean | null = null
  let outputDigest = ""
  const files: DiffFile[] = []

  let currentFile: DiffFile | null = null
  let currentHunk: DiffHunk | null = null
  let oldCursor = 0
  let newCursor = 0

  for (const line of lines) {
    if (!currentFile && line.startsWith("Repository ")) {
      repository = line.slice("Repository ".length).trim()
      continue
    }
    if (!currentFile && line.startsWith("Base ")) {
      const m = BASE_AT_RE.exec(line)
      if (m) {
        base = m[1].trim()
        baseSha = m[2].trim()
      }
      continue
    }
    if (!currentFile && line.startsWith("Branch ")) {
      branch = line.slice("Branch ".length).trim()
      continue
    }
    if (!currentFile && line.startsWith("Revision ")) {
      const n = Number.parseInt(line.slice("Revision ".length).trim(), 10)
      if (Number.isFinite(n)) revision = n
      continue
    }
    if (!currentFile && line.startsWith("Verified ")) {
      const val = line.slice("Verified ".length).trim()
      if (val === "true") verified = true
      else if (val === "false") verified = false
      continue
    }
    if (!currentFile && line.startsWith("Check output SHA-256 ")) {
      outputDigest = line.slice("Check output SHA-256 ".length).trim()
      continue
    }

    if (!currentFile && line.startsWith("Update PR ")) {
      const match =
        /^Update PR #([1-9][0-9]*) at ([0-9a-f]{40}), merging base ([0-9a-f]{40}) \(previous base ([0-9a-f]{40})\)$/.exec(
          line
        )
      if (
        !match ||
        baseUpdate ||
        !Number.isSafeInteger(Number(match[1])) ||
        match[3] !== baseSha
      )
        return null
      baseUpdate = {
        number: Number(match[1]),
        head: match[2],
        previousBase: match[4],
      }
      continue
    }

    const fm = FILE_HEADER_RE.exec(line)
    if (fm) {
      const path = unquoteGoString(fm[1])
      if (path === null) return null
      const [, , oldMode, newMode] = fm
      currentFile = {
        path,
        oldMode,
        newMode,
        status: fileStatus(oldMode, newMode),
        additions: 0,
        deletions: 0,
        hunks: [],
      }
      files.push(currentFile)
      currentHunk = null
      continue
    }

    if (!currentFile) {
      if (line.trim() === "") continue
      return null
    }

    const hm = HUNK_HEADER_RE.exec(line)
    if (hm) {
      const oldStart = Number.parseInt(hm[1], 10)
      const oldCount = Number.parseInt(hm[2], 10)
      const newStart = Number.parseInt(hm[3], 10)
      const newCount = Number.parseInt(hm[4], 10)
      currentHunk = {
        header: line,
        oldStart,
        oldCount,
        newStart,
        newCount,
        lines: [],
      }
      currentFile.hunks.push(currentHunk)
      oldCursor = oldCount > 0 ? oldStart : 0
      newCursor = newCount > 0 ? newStart : 0
      continue
    }

    if (line === "") continue

    if (!currentHunk) return null

    const prefix = line.slice(0, 2)
    if (prefix !== "  " && prefix !== "+ " && prefix !== "- ") {
      return null
    }
    const text = unquoteGoString(line.slice(2))
    if (text === null) return null

    if (prefix === "  ") {
      currentHunk.lines.push({
        kind: "context",
        text,
        oldLine: oldCursor,
        newLine: newCursor,
      })
      oldCursor++
      newCursor++
    } else if (prefix === "+ ") {
      currentHunk.lines.push({
        kind: "add",
        text,
        oldLine: null,
        newLine: newCursor,
      })
      newCursor++
      currentFile.additions++
    } else {
      currentHunk.lines.push({
        kind: "del",
        text,
        oldLine: oldCursor,
        newLine: null,
      })
      oldCursor++
      currentFile.deletions++
    }
  }

  if (!repository || !base || !branch || files.length === 0) return null

  // The text is split at its line ends, so what follows the last one of a new
  // or deleted file is an empty line that the file does not have.
  for (const file of files) {
    const last = file.hunks.at(-1)?.lines.at(-1)
    if (last?.text !== "") continue
    if (file.status === "added" && last.kind === "add") file.additions--
    if (file.status === "deleted" && last.kind === "del") file.deletions--
  }

  const totalAdditions = files.reduce((sum, f) => sum + f.additions, 0)
  const totalDeletions = files.reduce((sum, f) => sum + f.deletions, 0)

  return {
    repository,
    base,
    baseSha,
    baseUpdate,
    branch,
    revision,
    verified,
    outputDigest,
    files,
    totalAdditions,
    totalDeletions,
  }
}

export function safeHttpsUrl(value: unknown): string | null {
  if (typeof value !== "string" || !value.trim()) return null
  try {
    const u = new URL(value.trim())
    if (u.protocol !== "https:") return null
    return u.toString()
  } catch {
    return null
  }
}

function readPRFromObject(
  obj: unknown,
  depth = 0
): PublishedPullRequest | null {
  if (depth > 5 || obj === null || obj === undefined) return null
  if (typeof obj === "string") {
    try {
      return readPRFromObject(JSON.parse(obj), depth + 1)
    } catch {
      return null
    }
  }
  if (typeof obj !== "object") return null
  const rec = obj as Record<string, unknown>
  const url = safeHttpsUrl(rec.url ?? rec.prUrl)
  const num = rec.number ?? rec.prNumber
  if (url && typeof num === "number" && Number.isInteger(num) && num > 0) {
    return {
      number: num,
      url,
      ...(typeof rec.branch === "string" && rec.branch
        ? { branch: rec.branch }
        : {}),
    }
  }
  for (const key of ["answer", "output", "pullRequest"] as const) {
    if (rec[key] !== undefined) {
      const nested = readPRFromObject(rec[key], depth + 1)
      if (nested) return nested
    }
  }
  return null
}

/** What a publication does, in the words of the card that asks for it and of
 * the button that approves it. */
export function publishWords(updates: ProposedChange["updates"]): {
  action: string
  button: string
} {
  if (updates)
    return { action: "Update a pull request", button: "Update pull request" }
  if (updates === null)
    return { action: "Open a pull request", button: "Open pull request" }
  return { action: "Publish a change", button: "Publish the change" }
}

/** What it does to the pull request that the draft has, on its card and on its
 * page. A commit alone leaves the words of the pull request as they are. One
 * that rewords it says so even where the pull request is not known. */
export function updateWords({
  updates,
  published,
  rewords,
}: ProposedChange): { card: string; page: string } | null {
  if (!updates) {
    if (!rewords) return null
    const card = "Gives the pull request this title and description"
    return { card, page: `${card}.` }
  }
  const pull = `PR #${updates}`
  if (published && rewords) {
    const card = `Changes the title and description of ${pull}`
    return { card, page: `${card}, which has these files already.` }
  }
  if (published)
    return {
      card: `${pull} has this change already`,
      page: `${pull} has these files already and keeps its title and description, so nothing changes.`,
    }
  const card = `Adds a commit to ${pull}`
  if (rewords) {
    const both = `${card} and changes its title and description`
    return { card: both, page: `${both}.` }
  }
  return { card, page: `${card}, which keeps its title and description.` }
}

/** What the repository's own check says of the revision that would go out, and
 * null where the review does not say. A failed check left an output, and one
 * that nobody ran to its end left none. */
export function checkWords({
  verified,
  outputDigest,
}: ParsedWorkspaceReview): string | null {
  if (verified === null) return null
  if (verified) return "Checks verified"
  return outputDigest ? "Check failed" : "Not checked"
}

/** Null where the arguments hold no review, or one this parser cannot read:
 * the caller then shows them as they are. */
export function proposedChange(
  args: Record<string, unknown>
): ProposedChange | null {
  const word = (value: unknown) =>
    typeof value === "string" && value ? value : undefined
  const rawReview = word(args.review)
  const review = rawReview && parseWorkspaceReview(rawReview)
  if (!rawReview || !review) return null
  return {
    review,
    rawReview,
    title: word(args.title),
    body: word(args.body),
    account: word(args.githubAccount)?.replace(/ \([0-9a-f]{64}\)$/, ""),
    // The review names the pull request only where the base branch moved.
    updates: review.baseUpdate?.number,
    rewords: args.retitle === true,
  }
}

/** Extract a safe `https://` pull request link from workspace_publish output
 * or tool receipt JSON. Returns null when missing or unsafe. */
export function parsePublishedPullRequest(
  output: string | undefined
): PublishedPullRequest | null {
  if (!output) return null
  return readPRFromObject(output, 0)
}

const PR_URL_IN_TEXT_RE = /https:\/\/[^\s<>()"]+\/pull\/(\d+)/

/** Extract a safe `https://` pull request link from structured JSON or free-form
 * task completion/evidence text. */
export function extractPullRequestLink(
  value: unknown
): PublishedPullRequest | null {
  if (typeof value !== "string" || !value.trim()) return null
  const jsonPR = parsePublishedPullRequest(value)
  if (jsonPR) return jsonPR
  const m = PR_URL_IN_TEXT_RE.exec(value)
  if (!m) return null
  const url = safeHttpsUrl(m[0])
  const number = Number.parseInt(m[1], 10)
  if (!url || !Number.isInteger(number) || number <= 0) return null
  return { number, url }
}

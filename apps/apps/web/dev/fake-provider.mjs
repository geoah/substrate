#!/usr/bin/env node
// A scripted stand-in for the builder's model: the OpenAI chat-completions
// wire, streaming, on 127.0.0.1, with nothing beyond Node. It plays one
// build of a books app the way the builder's prompt asks a model to:
//
//   1. a `query` call reading ~/library/book's declaration;
//   2. when that answers no such kind, a `vocabulary` call with plan true,
//      then the same documents applied, so the server truly declares it;
//   3. a `query` call reading the declaration back;
//   4. the reply: two lines of prose and the fenced program, streamed in
//      small pieces with short pauses so a preview can be watched filling.
//
// A later message is about a program that exists, and its turn context
// names the program's draft (~/apps/draft/<id>). One asking for a rating
// filter is played as the prompt asks: an `edit` view of the draft, then
// one `edit` replace carrying the few exact replacements that add the
// filter, then a sentence on what changed and no program. Any other change
// answers that nothing changed. A message with no draft in its context
// (a repository from before drafts) is answered with the whole program,
// as is one carrying the renderer's problems. A request with no tools is
// the chooser's (one word: app or dashboard, from what the owner
// asked) or the server's thread title call.
//
// It plays the dashboard builder too, which reads the book kind and
// answers with a reading dashboard, or with words alone when there are no
// books to show. And the app builder asked for flashcards declares
// ~/language/word and answers with a page of them: an app that is not
// about books.
//
// It tells the builders and the chooser apart by the first sentence of
// the system prompt, and decides everything else from the conversation's
// messages alone: the prompt names most of the words it would match on.
//
//   node dev/fake-provider.mjs            # :8132, or FAKE_PROVIDER_PORT
//   node dev/point-provider.mjs fake      # this repository's anthropic row
//
// FAKE_PROVIDER_PAUSE_MS sets the pause between streamed pieces (25).

import { readFileSync } from "node:fs"
import { createServer } from "node:http"
import { BOOKS_PROGRAM } from "../src/package/examples/books.ts"
import { READING_DASHBOARD } from "../src/package/examples/reading.ts"
import { WORD_CARDS } from "../src/package/examples/words.ts"

const PORT = Number(process.env.FAKE_PROVIDER_PORT || 8132)
const PAUSE_MS = Number(process.env.FAKE_PROVIDER_PAUSE_MS ?? 25)
const HERE = new URL(".", import.meta.url)

const BOOK_KIND = "~/library/book"
const KIND_KIND = "substrate.reamde.dev/core/kind"
const PACKAGE_KIND = "substrate.reamde.dev/core/package"

/** The books app, and its change with a rating filter. The first is the
 * builder prompt's worked example, so the two never drift apart. */
const PROGRAMS = {
  books: BOOKS_PROGRAM,
  rating: readFileSync(new URL("fixtures/books-rating.openui", HERE), "utf8"),
  reading: READING_DASHBOARD,
  words: WORD_CARDS,
}

const WORD_KIND = "~/language/word"

/** What the app builder declares for "flashcards for the words I am
 * learning". */
export const WORD_DOCUMENTS = [
  {
    kind: PACKAGE_KIND,
    metadata: { id: "~/language" },
    data: {
      authority: "~",
      package: "language",
      description: "The words and phrases you are learning.",
    },
  },
  {
    kind: KIND_KIND,
    metadata: { id: WORD_KIND },
    data: {
      authority: "~",
      package: "language",
      description: "A word you are learning, with what it means.",
      names: { singular: "word" },
      displayTemplate: "{name}",
      properties: {
        name: { type: "string", description: "the word" },
        meaning: { type: "text", description: "what it means" },
        known: {
          type: "bool",
          description: "whether you know it by now",
        },
      },
    },
  },
]

/** What the builder declares for "an app for the books I read". */
export const BOOK_DOCUMENTS = [
  {
    kind: PACKAGE_KIND,
    metadata: { id: "~/library" },
    data: {
      authority: "~",
      package: "library",
      description: "The books you read and want to read.",
    },
  },
  {
    kind: KIND_KIND,
    metadata: { id: BOOK_KIND },
    data: {
      authority: "~",
      package: "library",
      description:
        "A book you want to read, are reading or have read. What it is, who wrote it and what you made of it.",
      names: { singular: "book" },
      displayTemplate: "{name}",
      properties: {
        name: { type: "string", description: "the book's title" },
        author: { type: "string", description: "who wrote it" },
        cover: {
          type: "url",
          description: "the address of a picture of its cover",
        },
        status: {
          type: "enum",
          description: "where you are with it",
          values: [
            { value: "want", label: "Want to read" },
            { value: "reading", label: "Reading" },
            { value: "read", label: "Read" },
          ],
        },
        rating: {
          type: "int",
          min: 1,
          max: 5,
          description: "how much you liked it, one to five",
        },
        finishedDate: { type: "date", description: "the day you finished it" },
        notes: { type: "text", description: "what you made of it" },
        tags: {
          type: "string",
          repeated: true,
          description: "what it is about, a word or two each",
        },
      },
    },
  },
]

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms))
const say = (line) =>
  console.log(`[fake-provider] ${String(line).replace(/[\r\n]+/g, " ")}`)

function readBody(req) {
  return new Promise((resolve, reject) => {
    const chunks = []
    req.on("data", (c) => chunks.push(c))
    req.on("end", () => resolve(Buffer.concat(chunks).toString("utf8")))
    req.on("error", reject)
  })
}

/** A message's text, whether the wire sent a string or content parts. */
function text(message) {
  const c = message?.content
  if (typeof c === "string") return c
  if (Array.isArray(c))
    return c.map((p) => (typeof p === "string" ? p : (p?.text ?? ""))).join("")
  return ""
}

/** The tool the request offers whose name ends with `word`: the engine may
 * name its tools by alias. */
function toolNamed(body, word) {
  const tool = (body.tools ?? []).find((t) =>
    String(t?.function?.name ?? "").endsWith(word)
  )
  return tool?.function?.name
}

/** The newest program an assistant reply in this conversation carried, by
 * its name in PROGRAMS. */
function lastProgram(messages) {
  for (let i = messages.length - 1; i >= 0; i--) {
    const m = messages[i]
    if (m.role !== "assistant") continue
    const t = text(m)
    if (!t.includes("```openui-lang")) continue
    if (t.includes("root = Dashboard(")) return "reading"
    if (t.includes("Flashcard(")) return "words"
    return /\$minRating\b/.test(t) ? "rating" : "books"
  }
  return undefined
}

const DRAFT_KIND = "~/apps/draft"

/** The draft a turn's context names, by its id: the engine sends the
 * context after the owner's words, in the same message. */
function draftNamed(message) {
  const m = /about: substrate:\/\/~\/apps\/draft\/([^\s]+)/.exec(text(message))
  return m ? m[1] : undefined
}

/** A view's answer as the text it numbered and the version it gave. */
function viewed(result) {
  try {
    const v = JSON.parse(result)
    if (typeof v.text !== "string") return undefined
    const body = v.text
      .replace(/\n$/, "")
      .split("\n")
      .map((line) => line.replace(/^\d+\t/, ""))
      .join("\n")
    return { text: body, version: v.version }
  } catch {
    return undefined
  }
}

/** How many times `needle` is in `hay`. */
function count(hay, needle) {
  let n = 0
  for (let at = hay.indexOf(needle); at >= 0; at = hay.indexOf(needle, at + 1))
    n++
  return n
}

/** The exact replacements that turn one program into another, a run of
 * changed lines each: what a model writes when it changes a few statements
 * and leaves the rest. Each `old` carries the lines around the run until it
 * matches one place, since a replace refuses one that matches none or
 * several. */
export function editsBetween(from, to) {
  const a = from.split("\n")
  const b = to.split("\n")
  // The longest common run of lines, by the usual table.
  const lcs = Array.from({ length: a.length + 1 }, () =>
    new Array(b.length + 1).fill(0)
  )
  for (let i = a.length - 1; i >= 0; i--)
    for (let j = b.length - 1; j >= 0; j--)
      lcs[i][j] =
        a[i] === b[j]
          ? lcs[i + 1][j + 1] + 1
          : Math.max(lcs[i + 1][j], lcs[i][j + 1])
  const hunks = []
  let i = 0
  let j = 0
  while (i < a.length || j < b.length) {
    if (i < a.length && j < b.length && a[i] === b[j]) {
      i++
      j++
      continue
    }
    const hunk = { at: i, bAt: j, gone: 0, come: 0 }
    while (
      (i < a.length || j < b.length) &&
      !(i < a.length && j < b.length && a[i] === b[j])
    ) {
      if (j < b.length && (i >= a.length || lcs[i][j + 1] >= lcs[i + 1][j])) {
        j++
        hunk.come++
      } else {
        i++
        hunk.gone++
      }
    }
    hunks.push(hunk)
  }
  // Later runs first, so the line numbers of the earlier ones still hold
  // for the text each edit is matched against.
  let now = a.slice()
  const edits = []
  for (const h of hunks.reverse()) {
    let before = 0
    let after = 0
    const old = () => now.slice(h.at - before, h.at + h.gone + after).join("\n")
    while (
      (old() === "" || count(now.join("\n"), old()) !== 1) &&
      (h.at - before > 0 || h.at + h.gone + after < now.length)
    ) {
      if (h.at - before > 0) before++
      if (h.at + h.gone + after < now.length) after++
    }
    const fresh = [
      ...now.slice(h.at - before, h.at),
      ...b.slice(h.bAt, h.bAt + h.come),
      ...now.slice(h.at + h.gone, h.at + h.gone + after),
    ]
    edits.push({ old: old(), new: fresh.join("\n") })
    now = [
      ...now.slice(0, h.at - before),
      ...fresh,
      ...now.slice(h.at + h.gone + after),
    ]
  }
  return edits
}

/** A change to a program that exists, in its draft: view, replace, say. */
function changeDraft(body, id, ask, calls, results) {
  const edit = toolNamed(body, "edit")
  const mine = calls.filter((c) => c.function?.name === edit)
  if (mine.length === 0)
    return toolCall(edit, {
      op: "view",
      kind: DRAFT_KIND,
      id,
      property: "program",
    })
  const seen = viewed(results.get(mine[0].id) ?? "")
  const wantsRating = /rating/i.test(ask)
  if (
    mine.length === 1 &&
    seen &&
    wantsRating &&
    !/\$minRating\b/.test(seen.text)
  ) {
    const edits = editsBetween(seen.text.trimEnd(), PROGRAMS.rating.trimEnd())
    if (edits.length)
      return toolCall(edit, {
        op: "replace",
        kind: DRAFT_KIND,
        id,
        property: "program",
        ifVersion: seen.version,
        edits,
      })
  }
  const replaced =
    mine.length > 1 && !/"error"/.test(results.get(mine[1].id) ?? "")
  return {
    kind: "reply",
    text: replaced
      ? "Added a rating filter behind the star in the head: pick a least rating to see only the books you rated that high or higher."
      : wantsRating
        ? "The app has a rating filter already, so I left it as it is."
        : "I left the app as it is: nothing in it needed to change for that.",
  }
}

/** Which of the package's agents is asking, from the first sentence of
 * its prompt. */
function asker(body) {
  const system = text((body.messages ?? []).find((m) => m.role === "system"))
  if (system.startsWith("You pick how Substrate Apps draws")) return "chooser"
  if (system.includes("You are the dashboard builder")) return "dashboard"
  return "app"
}

/** The chooser's one word for a request. */
function choice(ask) {
  return /dashboard|overview|stats|trend|report|per month/i.test(ask)
    ? "dashboard"
    : "app"
}

/** Whether a request to the app builder is for the page of flashcards. */
const wantsWords = (ask) => /flashcard|words? i am learning/i.test(ask)

/** What to answer next: a tool call or a reply, from the messages since
 * the owner's last one. */
function decide(body) {
  const messages = body.messages ?? []
  let lastUser = -1
  for (let i = messages.length - 1; i >= 0; i--)
    if (messages[i].role === "user") {
      lastUser = i
      break
    }
  const ask = text(messages[lastUser])
  const since = messages.slice(lastUser + 1)
  const calls = since
    .filter((m) => m.role === "assistant")
    .flatMap((m) => m.tool_calls ?? [])
  const results = new Map(
    since.filter((m) => m.role === "tool").map((m) => [m.tool_call_id, text(m)])
  )
  const query = toolNamed(body, "query")
  const vocabulary = toolNamed(body, "vocabulary")
  const before = lastProgram(messages.slice(0, lastUser))

  // A program that exists is changed in its draft, unless the message is
  // the renderer's problems, which the script answers whole.
  const draft = draftNamed(messages[lastUser])
  const problems = /\[(parser|runtime|query|mutation)\//i.test(ask)
  if (draft && toolNamed(body, "edit") && !problems)
    return changeDraft(body, draft, ask, calls, results)

  if (before) {
    if (/problem|error|\[(parser|runtime|query|mutation)\//i.test(ask))
      return reply(
        before,
        "Fixed what the app reported. Here is the whole program again."
      )
    if (before === "reading" || before === "words")
      return reply(before, "Here it is as it stands, whole.")
    if (/rating/i.test(ask))
      return reply(
        "rating",
        "Added a rating filter behind the star in the head: pick a least rating to see only the books you rated that high or higher."
      )
    return reply(before, "Here is the app as it stands, whole.")
  }

  const who = asker(body)
  if (who === "dashboard") {
    if (calls.length === 0)
      return toolCall(query, { kind: KIND_KIND, id: BOOK_KIND })
    if (ABSENT.test(results.get(calls[0].id) ?? ""))
      return {
        kind: "reply",
        text: "You have no books collection yet, so there is nothing for a reading dashboard to show. Build a books app from Apps first, add a few books, and ask again.",
      }
    return reply(
      "reading",
      "A reading dashboard over ~/library/book: how many books you finished in the period and how that compares with the one before, your average rating, books finished by month, and where every book stands."
    )
  }
  if (who === "app" && wantsWords(ask)) {
    if (calls.length === 0)
      return toolCall(query, { kind: KIND_KIND, id: WORD_KIND })
    const declared = calls.filter((c) => c.function?.name === vocabulary).length
    if (ABSENT.test(results.get(calls[0].id) ?? "") && declared < 2)
      return toolCall(vocabulary, {
        documents: WORD_DOCUMENTS,
        plan: declared === 0,
      })
    return reply(
      "words",
      "I made a words collection, ~/language/word, and a page of flashcards over it: tap a card to see its meaning, mark the ones you know, and add new words at the bottom."
    )
  }

  if (calls.length === 0)
    return toolCall(query, { kind: KIND_KIND, id: BOOK_KIND })

  const found = results.get(calls[0].id) ?? ""
  if (!ABSENT.test(found))
    return reply(
      "books",
      "You have a books collection already, so the app reads it: your books by status, with search, a count of each and a chart."
    )
  const declared = calls.filter((c) => c.function?.name === vocabulary).length
  if (declared === 0)
    return toolCall(vocabulary, { documents: BOOK_DOCUMENTS, plan: true })
  if (declared === 1)
    return toolCall(vocabulary, { documents: BOOK_DOCUMENTS, plan: false })
  if (calls.length === 3)
    return toolCall(query, { kind: KIND_KIND, id: BOOK_KIND })
  return reply(
    "books",
    "I made a books collection, ~/library/book, and an app over it: your books by status, with search, a count of each and a chart."
  )
}

/** How a `query` result reads when the kind it asked for is not there. */
const ABSENT = /"record":\s*null|not.?found|no such|does not exist|"error"/i

let callSeq = 0
function toolCall(name, args) {
  if (!name) throw new Error("the request offers no such tool")
  callSeq += 1
  return {
    kind: "tool",
    id: `call_fake_${Date.now().toString(36)}_${callSeq}`,
    name,
    args: JSON.stringify(args),
  }
}

function reply(program, prose) {
  return {
    kind: "reply",
    text: `${prose}\n\n\`\`\`openui-lang\n${PROGRAMS[program].trimEnd()}\n\`\`\`\n\nOpen it from your apps whenever you like.`,
  }
}

/** Pieces of a reply: a few words of prose at a time, a line or part of
 * one in the program. */
function pieces(textToSend) {
  const out = []
  const re = /[^\n]{1,48}\n?|\n/g
  let m
  while ((m = re.exec(textToSend))) out.push(m[0])
  return out
}

function usage(body, completion) {
  const prompt = JSON.stringify(body.messages ?? []).length / 4
  return {
    prompt_tokens: Math.round(prompt),
    completion_tokens: completion,
    total_tokens: Math.round(prompt) + completion,
  }
}

async function streamAnswer(res, body, answer) {
  const id = `chatcmpl-fake-${Date.now().toString(36)}`
  const base = {
    id,
    object: "chat.completion.chunk",
    created: Math.floor(Date.now() / 1000),
    model: body.model,
  }
  const send = (obj) => res.write(`data: ${JSON.stringify(obj)}\n\n`)
  res.writeHead(200, {
    "content-type": "text/event-stream",
    "cache-control": "no-cache",
    connection: "keep-alive",
  })
  send({
    ...base,
    choices: [
      {
        index: 0,
        delta: { role: "assistant", content: "" },
        finish_reason: null,
      },
    ],
  })
  let completion = 0
  if (answer.kind === "tool") {
    send({
      ...base,
      choices: [
        {
          index: 0,
          delta: {
            tool_calls: [
              {
                index: 0,
                id: answer.id,
                type: "function",
                function: { name: answer.name, arguments: "" },
              },
            ],
          },
          finish_reason: null,
        },
      ],
    })
    for (const part of answer.args.match(/[\s\S]{1,200}/g) ?? []) {
      send({
        ...base,
        choices: [
          {
            index: 0,
            delta: {
              tool_calls: [{ index: 0, function: { arguments: part } }],
            },
            finish_reason: null,
          },
        ],
      })
      completion += Math.ceil(part.length / 4)
    }
    send({
      ...base,
      choices: [{ index: 0, delta: {}, finish_reason: "tool_calls" }],
    })
  } else {
    for (const part of pieces(answer.text)) {
      if (res.destroyed) return
      send({
        ...base,
        choices: [{ index: 0, delta: { content: part }, finish_reason: null }],
      })
      completion += Math.ceil(part.length / 4)
      if (PAUSE_MS > 0) await sleep(PAUSE_MS)
    }
    send({ ...base, choices: [{ index: 0, delta: {}, finish_reason: "stop" }] })
  }
  send({ ...base, choices: [], usage: usage(body, completion) })
  res.write("data: [DONE]\n\n")
  res.end()
}

/** A short answer with no tool behind it, streamed or whole as the
 * request asks. */
async function shortAnswer(res, body, words) {
  if (body.stream)
    return streamAnswer(res, body, { kind: "reply", text: words })
  wholeAnswer(res, body, words)
}

function titleOf(body) {
  const ask = text((body.messages ?? []).at(-1))
  if (/dashboard/i.test(ask)) return "Reading dashboard"
  if (/flashcard|word/i.test(ask)) return "Word cards"
  return /rating/i.test(ask) ? "Books with a rating filter" : "Books"
}

function wholeAnswer(res, body, title) {
  res.writeHead(200, { "content-type": "application/json" })
  res.end(
    JSON.stringify({
      id: `chatcmpl-fake-title-${Date.now().toString(36)}`,
      object: "chat.completion",
      created: Math.floor(Date.now() / 1000),
      model: body.model,
      choices: [
        {
          index: 0,
          message: { role: "assistant", content: title },
          finish_reason: "stop",
        },
      ],
      usage: usage(body, 3),
    })
  )
}

const server = createServer(async (req, res) => {
  try {
    const path = new URL(req.url ?? "/", "http://127.0.0.1").pathname
    if (req.method !== "POST" || !path.endsWith("/chat/completions")) {
      res.writeHead(404, { "content-type": "application/json" })
      res.end(JSON.stringify({ error: { message: `no route ${path}` } }))
      return
    }
    const body = JSON.parse(await readBody(req))
    if (!body.tools?.length) {
      if (asker(body) === "chooser") {
        const word = choice(text((body.messages ?? []).at(-1)))
        say(`chooser: ${word}`)
        await shortAnswer(res, body, word)
        return
      }
      say("title call")
      await shortAnswer(res, body, titleOf(body))
      return
    }
    const answer = decide(body)
    say(
      answer.kind === "tool"
        ? `tool call ${answer.name} ${answer.args.slice(0, 80)}`
        : `reply, ${answer.text.length} characters`
    )
    if (body.stream === false) {
      res.writeHead(400, { "content-type": "application/json" })
      res.end(JSON.stringify({ error: { message: "the fake streams only" } }))
      return
    }
    await streamAnswer(res, body, answer)
  } catch (e) {
    say(`failed: ${e instanceof Error ? e.message : String(e)}`)
    if (!res.headersSent)
      res.writeHead(500, { "content-type": "application/json" })
    res.end(JSON.stringify({ error: { message: "fake provider error" } }))
  }
})

if (process.argv[1] && new URL(import.meta.url).pathname === process.argv[1])
  server.listen(PORT, "127.0.0.1", () =>
    say(`listening on http://127.0.0.1:${PORT}/v1`)
  )

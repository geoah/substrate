// The whole walk, as screenshots: a new owner connects Substrate Apps to
// their substrate, installs its package, asks for an app, uses it, and asks
// for a change. Against the scripted model or a real one: the model is
// whatever the repository's provider row reaches.
//
//   node dev/demo.mjs <screenshot dir>
//
// DEMO_PROVIDER=fake points the repository's anthropic row at
// dev/fake-provider.mjs first (start it yourself). Unset, the row is left
// as it is, so a key written there runs the real model. DEMO_AFTER_SIGN_IN
// is a command run once signed in, with SUBSTRATE_TOKEN and SUBSTRATE_URL
// in its environment: where a provider row is given its key, so no key
// passes through this script. DEMO_PROMPT and DEMO_CHANGE are the two
// requests (DEMO_CHANGE=none asks for no change), DEMO_TURN_MS how long one
// may take. DEMO_AFTER_BUILD is a command run in place of the books this
// script adds, with DEMO_KIND (the kind the program names) beside the token
// and the address: records for an app that is not about books.
// DEMO_COVERS=0 leaves the books it adds without covers. DEMO_THEN is
// more requests, separated by "|", each built as an app of its own after
// the first ("A dashboard of my reading|Flashcards for the words I am
// learning"): the chooser picks the library each is drawn with.
import { execFileSync } from "node:child_process"
import { writeFile } from "node:fs/promises"
import { join } from "node:path"
import {
  APP_URL,
  IDENTITY,
  PASSWORD,
  SERVER_URL,
  connect,
  ensureRegistered,
  install,
  launch,
  setUp,
  shot,
  startBuild,
} from "./drive.mjs"

const dir = process.argv[2]
if (!dir) {
  console.error("usage: node dev/demo.mjs <screenshot dir>")
  process.exit(2)
}
const PROMPT = process.env.DEMO_PROMPT || "An app for the books I read"
const CHANGE = process.env.DEMO_CHANGE || "Add a rating filter"
const TURN_MS = Number(process.env.DEMO_TURN_MS || 300_000)
const FAKE_URL = process.env.DEMO_FAKE_URL || "http://127.0.0.1:8132/v1"

const say = (m) => console.log(`demo: ${m}`)

/** The session's token, which the kit keeps in this browser. */
async function token(page) {
  return page.evaluate(() => {
    for (let i = 0; i < localStorage.length; i++) {
      try {
        const v = JSON.parse(localStorage.getItem(localStorage.key(i)))
        if (v && typeof v.token === "string") return v.token
      } catch {
        // Not JSON: not the session.
      }
    }
    return null
  })
}

async function api(tok, method, path, body) {
  const res = await fetch(new URL(path, SERVER_URL), {
    method,
    headers: {
      authorization: `Bearer ${tok}`,
      "content-type": "application/json",
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const text = await res.text()
  if (!res.ok) throw new Error(`${method} ${path}: ${res.status} ${text}`)
  return text ? JSON.parse(text) : null
}

/** The build is over when the screen says idle; the phase is on the screen
 * as data so a driver need not read words. */
async function idle(page, timeout) {
  await page.waitForFunction(
    () =>
      document.querySelector('[data-screen="build"]')?.dataset.phase === "idle",
    null,
    { timeout }
  )
  await page.waitForTimeout(1500)
}

const BOOKS = [
  ["Piranesi", "Susanna Clarke", 5, "A house with endless halls."],
  ["Kindred", "Octavia E. Butler", 5, "Hard to put down."],
  ["The Dispossessed", "Ursula K. Le Guin", 4, "Two worlds, one physicist."],
  [
    "A Psalm for the Wild-Built",
    "Becky Chambers",
    4,
    "A tea monk and a robot.",
  ],
  ["Middlemarch", "George Eliot", null, "For the winter."],
  ["The Overstory", "Richard Powers", 3, "Long, and about trees."],
  ["Stoner", "John Williams", null, ""],
]

// Where each book's cover is, by its ISBN at Open Library. The app draws
// a cover through the substrate's image proxy, so the server asks for it
// and this browser never does; a book the catalogue has no picture of
// answers 404 there (default=false) and the app draws its placeholder.
const ISBN = {
  Piranesi: "9781635575637",
  Kindred: "9780807083697",
  "The Dispossessed": "9780061054884",
  "A Psalm for the Wild-Built": "9781250236210",
  Middlemarch: "9780141439549",
  "The Overstory": "9780393356687",
  Stoner: "9781590171998",
  Pachinko: "9781455563920",
  "The Remains of the Day": "9780679731726",
  Circe: "9780316556347",
  "Lincoln in the Bardo": "9780812995343",
  Gilead: "9780312424404",
  Hamnet: "9780525657606",
  "Station Eleven": "9780804172448",
  "The Sellout": "9781250083258",
  Exhalation: "9781101947883",
  "Wolf Hall": "9780312429980",
  "The Goldfinch": "9780316055437",
  Beloved: "9781400033416",
}

/** The address of a book's cover, for a property that holds one.
 * DEMO_COVERS=0 gives the books none, for pictures without cover art. */
function coverOf(name) {
  const isbn = process.env.DEMO_COVERS === "0" ? undefined : ISBN[name]
  return isbn
    ? `https://covers.openlibrary.org/b/isbn/${isbn}-M.jpg?default=false`
    : undefined
}

const holdsPicture = (key, p) =>
  /cover|image|picture|photo/i.test(key) && ["url", "string"].includes(p.type)

/** A few records of the kind the app is about, shaped from its own
 * declaration, so the walk shows an app with data whatever the builder
 * named the properties. */
async function seed(tok, kind) {
  const record = await api(
    tok,
    "GET",
    // A declaration's id is its kind reference, one path segment.
    `/api/v1/substrate.reamde.dev/core/kind/${encodeURIComponent(kind)}`
  )
  const decl = record.properties ?? {}
  const props = decl.properties ?? {}
  const heading =
    /\{([a-zA-Z]+)\}/.exec(decl.displayTemplate ?? "")?.[1] ?? "name"
  const enumValues = (p) =>
    (p.values ?? []).map((v) => (typeof v === "string" ? v : v.value))
  let made = 0
  for (const [i, [name, author, rating, notes]] of BOOKS.entries()) {
    const out = {}
    for (const [key, p] of Object.entries(props)) {
      const lower = key.toLowerCase()
      if (key === heading) out[key] = name
      else if (p.type === "enum") {
        const values = enumValues(p)
        if (values.length) out[key] = values[i % values.length]
      } else if (/author|writer/.test(lower) && p.type === "string")
        out[key] = author
      else if (/rating|stars|score/.test(lower) && rating !== null)
        out[key] = rating
      else if (/note|review|thought/.test(lower) && notes) out[key] = notes
      else if (holdsPicture(key, p) && coverOf(name)) out[key] = coverOf(name)
      else if (/page/.test(lower) && ["int", "float"].includes(p.type))
        out[key] = 180 + i * 61
      else if (p.required && p.type === "string") out[key] = name
      else if (p.required && p.type === "bool") out[key] = false
    }
    // A finished date only where the status says the book is finished.
    const done = Object.values(out).some((v) =>
      /^(read|done|finished)$/.test(v)
    )
    for (const [key, p] of Object.entries(props))
      if (p.type === "date" && /finish|read|done|completed/i.test(key) && done)
        out[key] = `2026-0${(i % 8) + 1}-1${i % 9}`
    try {
      await api(tok, "POST", "/api/v1/records", { kind, properties: out })
      made++
    } catch (e) {
      say(`could not add ${name}: ${e.message}`)
    }
  }
  say(`added ${made} records of ${kind}`)
  await seedFinished(tok, kind, props, heading)
}

const FINISHED = [
  ["Pachinko", "Min Jin Lee", 4],
  ["The Remains of the Day", "Kazuo Ishiguro", 5],
  ["Circe", "Madeline Miller", 4],
  ["Lincoln in the Bardo", "George Saunders", 3],
  ["Gilead", "Marilynne Robinson", 4],
  ["Hamnet", "Maggie O'Farrell", 4],
  ["Station Eleven", "Emily St. John Mandel", 4],
  ["The Sellout", "Paul Beatty", 3],
  ["Exhalation", "Ted Chiang", 5],
  ["Wolf Hall", "Hilary Mantel", 5],
  ["The Goldfinch", "Donna Tartt", 3],
  ["Beloved", "Toni Morrison", 5],
]

/** Books finished over the last year and a half, where the kind has a
 * status that says finished and a date for it: what a dashboard over the
 * same kind has to count. */
async function seedFinished(tok, kind, props, heading) {
  const entries = Object.entries(props)
  const status = entries.find(
    ([, p]) =>
      p.type === "enum" &&
      (p.values ?? []).some((v) =>
        /^(read|done|finished)$/.test(typeof v === "string" ? v : v.value)
      )
  )
  const date = entries.find(
    ([key, p]) => p.type === "date" && /finish|read|done|completed/i.test(key)
  )
  if (!status || !date) return
  const done = (status[1].values ?? [])
    .map((v) => (typeof v === "string" ? v : v.value))
    .find((v) => /^(read|done|finished)$/.test(v))
  let made = 0
  for (const [i, [name, author, rating]] of FINISHED.entries()) {
    const day = new Date(Date.now() - (9 + i * 41) * 86_400_000)
    const out = {
      [heading]: name,
      [status[0]]: done,
      [date[0]]: day.toISOString().slice(0, 10),
    }
    for (const [key, p] of entries) {
      if (/author|writer/i.test(key) && p.type === "string") out[key] = author
      if (/rating|stars|score/i.test(key) && ["int", "float"].includes(p.type))
        out[key] = rating
      if (holdsPicture(key, p) && coverOf(name)) out[key] = coverOf(name)
    }
    try {
      await api(tok, "POST", "/api/v1/records", { kind, properties: out })
      made++
    } catch (e) {
      say(`could not add ${name}: ${e.message}`)
    }
  }
  say(`added ${made} finished books`)
}

const { browser, page, offHost } = await launch({
  viewport: { width: 1360, height: 860 },
})
try {
  // Connect.
  await ensureRegistered()
  await page.goto(APP_URL)
  await page.getByLabel("Repository or server").waitFor()
  await shot(page, dir, "01-connect")
  await connect(page)

  // The substrate's own page: sign in, then approve full access.
  const server = new URL(SERVER_URL).origin
  const identity = page.getByLabel(/name|identity/i).first()
  if (await identity.isVisible().catch(() => false)) {
    await identity.fill(IDENTITY)
    await page
      .getByLabel(/password/i)
      .first()
      .fill(PASSWORD)
    await page
      .getByRole("button", { name: /sign in|log in|continue/i })
      .first()
      .click()
  }
  const approve = page.getByRole("button", { name: /approve|allow/i }).first()
  await approve.waitFor()
  await page.waitForTimeout(500)
  await shot(page, dir, "02-approve-full-access")
  const full = page.getByRole("checkbox").first()
  if (await full.isVisible().catch(() => false))
    if (!(await full.isChecked())) await full.check()
  await approve.click()
  await page.waitForURL((url) => url.origin !== server)

  // Set up.
  const { asked } = await setUp(page)
  if (asked) {
    await page.waitForTimeout(300)
    await shot(page, dir, "03-set-up")
    await install(page)
  }
  await page.locator('[data-screen="apps"]').waitFor()
  const tok = await token(page)
  if (!tok) throw new Error("no session token in the page")
  if (process.env.DEMO_PROVIDER === "fake") {
    await api(
      tok,
      "PATCH",
      "/api/v1/substrate.reamde.dev/llm/provider/anthropic",
      {
        properties: {
          wire: "openai",
          baseURL: FAKE_URL,
          apiKey: "fake-provider",
        },
      }
    )
    say(`the anthropic row points at ${FAKE_URL}`)
    await page.reload()
    await page.locator('[data-screen="apps"]').waitFor()
  }
  if (process.env.DEMO_AFTER_SIGN_IN) {
    execFileSync("sh", ["-s"], {
      input: process.env.DEMO_AFTER_SIGN_IN,
      stdio: ["pipe", "inherit", "inherit"],
      env: { ...process.env, SUBSTRATE_TOKEN: tok, SUBSTRATE_URL: SERVER_URL },
    })
    await page.reload()
    await page.locator('[data-screen="apps"]').waitFor()
  }
  await page.waitForTimeout(800)
  await shot(page, dir, "04-apps-empty")

  // Build.
  const started = Date.now()
  await startBuild(page, PROMPT)
  await page
    .waitForFunction(
      () =>
        /Reading|Declaring|Checking|Planning/.test(
          document.querySelector('[aria-label="Chat"]')?.textContent || ""
        ),
      null,
      { timeout: TURN_MS }
    )
    .catch(() => say("no tool line seen"))
  await shot(page, dir, "05-build-reading")
  await page
    .waitForFunction(
      () =>
        (document.querySelector("[data-app-renderer]")?.textContent ?? "")
          .length > 40 &&
        document.querySelector('[data-screen="build"]')?.dataset.phase ===
          "streaming",
      null,
      { timeout: TURN_MS }
    )
    .then(() => page.waitForTimeout(300))
    .then(() => shot(page, dir, "06-build-streaming"))
    .catch(() => say("the preview never drew mid-stream"))
  await idle(page, TURN_MS)
  say(`the build took ${Math.round((Date.now() - started) / 1000)} s`)
  await shot(page, dir, "07-build-done")
  const chat = await page.locator('[aria-label="Chat"]').innerText()
  await writeFile(join(dir, "chat-after-build.txt"), chat)

  // What was saved, and data for it.
  const appId = /#\/build\/([^?]+)/.exec(page.url())?.[1]
  const app = await api(tok, "GET", `/api/v1/~/apps/app/${appId}`).catch(
    () => null
  )
  if (!app) throw new Error("the build saved no app record")
  const program = app.properties.program
  if (typeof program !== "string")
    throw new Error("the build saved no program string")
  await writeFile(join(dir, "program-after-build.openui"), program)
  say(
    `saved ${app.properties.name} (${program.split("\n").length} lines, icon ${app.properties.icon})`
  )
  const kind = /kind:\s*"(~\/[a-z0-9]+\/[a-z0-9]+)"/i.exec(program)?.[1]
  if (!kind) say("the program names no kind under ~")
  else if (process.env.DEMO_AFTER_BUILD)
    execFileSync("sh", ["-s"], {
      input: process.env.DEMO_AFTER_BUILD,
      stdio: ["pipe", "inherit", "inherit"],
      env: {
        ...process.env,
        SUBSTRATE_TOKEN: tok,
        SUBSTRATE_URL: SERVER_URL,
        DEMO_KIND: kind,
      },
    })
  else await seed(tok, kind)
  await page.waitForTimeout(1500)
  await shot(page, dir, "08-build-with-records")

  // The app itself.
  await page.getByRole("button", { name: "Open" }).click()
  await page.locator('[data-screen="app"]').waitFor()
  await page.locator("[data-app-renderer]").waitFor()
  await page.waitForTimeout(2000)
  await shot(page, dir, "09-app")
  const tabs = page.locator('[data-app-renderer] [role="tab"]')
  if ((await tabs.count()) > 1) {
    await tabs.nth(1).click()
    await page.waitForTimeout(1500)
    await shot(page, dir, "10-app-second-tab")
    await tabs.nth(0).click()
    await page.waitForTimeout(500)
  }
  const add = page
    .locator("[data-app-renderer]")
    .getByRole("button", { name: /add|new/i })
    .first()
  if (await add.isVisible().catch(() => false)) {
    await add.click()
    await page.waitForTimeout(1200)
    await shot(page, dir, "11-app-add-form")
    await page.keyboard.press("Escape")
    await page.waitForTimeout(600)
  }
  await page.emulateMedia({ colorScheme: "dark" })
  await page.waitForTimeout(800)
  await shot(page, dir, "12-app-dark")
  await page.emulateMedia({ colorScheme: "light" })
  await page.setViewportSize({ width: 390, height: 844 })
  await page.waitForTimeout(1000)
  // The window alone: the bar of screens stays at its bottom, and a
  // picture of the whole page would show it in the middle of the list.
  await page.screenshot({ path: join(dir, "13-app-phone.png") })
  say(`wrote ${join(dir, "13-app-phone.png")}`)
  await page.setViewportSize({ width: 1360, height: 860 })

  if (CHANGE !== "none") {
    // A change, in the same chat.
    await page.getByRole("button", { name: "Edit App" }).click()
    await page.locator('[data-screen="build"]').waitFor()
    await idle(page, TURN_MS)
    await page.locator("#build-message").fill(CHANGE)
    await page.getByRole("button", { name: "Send" }).click()
    await page.waitForTimeout(1500)
    await idle(page, TURN_MS)
    await shot(page, dir, "14-change-done")
    const changed = await api(tok, "GET", `/api/v1/~/apps/app/${appId}`)
    if (typeof changed.properties.program !== "string")
      throw new Error("the changed build saved no program string")
    await writeFile(
      join(dir, "program-after-change.openui"),
      changed.properties.program
    )
    await writeFile(
      join(dir, "chat-after-change.txt"),
      await page.locator('[aria-label="Chat"]').innerText()
    )
    await page.getByRole("tab", { name: "Code" }).click()
    await page.waitForTimeout(600)
    await shot(page, dir, "15-code")
  }

  // What the turns cost, as the thread's own tally has it.
  const threadRef = (await api(tok, "GET", `/api/v1/~/apps/app/${appId}`))
    .properties.thread?.ref
  if (threadRef) {
    const thread = await api(tok, "GET", `/api/v1/${threadRef}`).catch(
      () => null
    )
    const tally = Object.fromEntries(
      Object.entries(thread?.properties ?? {}).filter(([k]) =>
        /cost|token|turn|model|provider/i.test(k)
      )
    )
    say(`the thread's tally: ${JSON.stringify(tally)}`)
  }

  // Home, with the app on it.
  await page.getByRole("button", { name: "Apps" }).click()
  await page.locator('[data-screen="apps"]').waitFor()
  await page.waitForTimeout(800)
  await shot(page, dir, "16-apps")

  // More apps, each from its own request: the chooser picks its library.
  const then = (process.env.DEMO_THEN ?? "")
    .split("|")
    .map((p) => p.trim())
    .filter(Boolean)
  for (const [i, prompt] of then.entries()) {
    const n = 20 + i * 10
    const began = Date.now()
    await startBuild(page, prompt)
    await idle(page, TURN_MS)
    const library = await page
      .locator("[data-library]")
      .getAttribute("data-library")
      .catch(() => null)
    say(
      `${JSON.stringify(prompt)} was built as ${library} in ${Math.round((Date.now() - began) / 1000)} s`
    )
    await page.waitForTimeout(1500)
    await shot(page, dir, `${n}-then-build`)
    await writeFile(
      join(dir, `chat-then-${i + 1}.txt`),
      await page.locator('[aria-label="Chat"]').innerText()
    )
    const id = /#\/build\/([^?]+)/.exec(page.url())?.[1]
    const built = await api(tok, "GET", `/api/v1/~/apps/app/${id}`).catch(
      () => null
    )
    if (!built) {
      say("that build saved no app record")
      await page.getByRole("button", { name: "Apps" }).click()
      continue
    }
    if (typeof built.properties.program !== "string")
      throw new Error("that build saved no program string")
    await writeFile(
      join(dir, `program-then-${i + 1}.openui`),
      built.properties.program
    )
    say(
      `saved ${built.properties.name} (${built.properties.library} ${built.properties.libraryVersion}, ${built.properties.program.split("\n").length} lines)`
    )
    const ref = built.properties.thread?.ref
    const thread = ref
      ? await api(tok, "GET", `/api/v1/${ref}`).catch(() => null)
      : null
    if (thread)
      say(
        `its thread: ${JSON.stringify({ costUSD: thread.properties.costUSD, turns: thread.properties.turns, model: thread.properties.model })}`
      )
    await page.getByRole("button", { name: "Open" }).click()
    await page.locator('[data-screen="app"]').waitFor()
    await page.locator("[data-app-renderer]").waitFor()
    await page.waitForTimeout(2500)
    await page.screenshot({
      path: join(dir, `${n + 1}-then-app.png`),
      fullPage: true,
    })
    await page.emulateMedia({ colorScheme: "dark" })
    await page.waitForTimeout(800)
    await page.screenshot({
      path: join(dir, `${n + 2}-then-app-dark.png`),
      fullPage: true,
    })
    await page.emulateMedia({ colorScheme: "light" })
    await page.setViewportSize({ width: 390, height: 844 })
    await page.waitForTimeout(1000)
    await page.screenshot({
      path: join(dir, `${n + 3}-then-app-phone.png`),
      fullPage: true,
    })
    await page.setViewportSize({ width: 1360, height: 860 })
    await page.getByRole("button", { name: "Apps" }).click()
    await page.locator('[data-screen="apps"]').waitFor()
    await page.waitForTimeout(800)
  }
  if (then.length) await shot(page, dir, "90-apps")

  say(
    offHost.size
      ? `requests off localhost: ${[...offHost].join(", ")}`
      : "no request left localhost"
  )
} catch (e) {
  await shot(page, dir, "99-failed").catch(() => {})
  console.error(`demo: FAILED: ${e.stack || e}`)
  process.exitCode = 1
} finally {
  await browser.close()
}

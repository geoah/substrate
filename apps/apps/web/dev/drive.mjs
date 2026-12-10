// Drives Substrate Apps in a real browser against a running substrate: the
// dev substrate's door registers without an invite code or a second factor,
// so a run can start from nothing.
//
//   node dev/drive.mjs <screenshot dir>
//
// Each step is exported, so another script starts signed in:
//
//   import { launch, signedIn, shot } from "./drive.mjs"
//   const { browser, page } = await launch()
//   await signedIn(page)            // registered, connected, approved, set up
//   ...
//
// One sign-in per run: the browser context keeps the session, and repeated
// sign-ins of one identity within a minute stay on the server's login page.
//
// The environment moves it: SUBSTRATE_APPS_URL (the app, default
// http://127.0.0.1:5181/), SUBSTRATE_URL (the substrate, default
// http://localhost:8131), SUBSTRATE_APPS_IDENTITY and
// SUBSTRATE_APPS_PASSWORD (the person it registers or signs in as, default
// owner.localhost and a fixed development password), and
// SUBSTRATE_APPS_BROWSER=chromium for Playwright's chromium over Chrome.

import { mkdir } from "node:fs/promises"
import { join } from "node:path"
import { pathToFileURL } from "node:url"

import { chromium } from "playwright-core"

export const APP_URL =
  process.env.SUBSTRATE_APPS_URL || "http://127.0.0.1:5181/"
export const SERVER_URL = process.env.SUBSTRATE_URL || "http://localhost:8131"
export const IDENTITY = process.env.SUBSTRATE_APPS_IDENTITY || "owner.localhost"
// A development password for a development substrate's throwaway repository.
export const PASSWORD =
  process.env.SUBSTRATE_APPS_PASSWORD || "substrate-apps-dev"

const TIMEOUT_MS = 20_000

function say(message) {
  console.log(`drive: ${message}`)
}

/** Chrome where it is installed, else Playwright's chromium. Every request
 * the page makes off localhost is logged, so a run shows anything the app
 * fetches from a third party. */
export async function launch(opts = {}) {
  const channel =
    process.env.SUBSTRATE_APPS_BROWSER === "chromium" ? undefined : "chrome"
  const browser = await chromium.launch({ channel, headless: true })
  const context = await browser.newContext({
    viewport: opts.viewport ?? { width: 1280, height: 860 },
    colorScheme: opts.colorScheme ?? "light",
  })
  context.setDefaultTimeout(TIMEOUT_MS)
  const page = await context.newPage()
  const offHost = new Set()
  page.on("request", (req) => {
    const host = new URL(req.url()).hostname
    // A data: or blob: address is the page's own: a picture the substrate
    // fetched is drawn from a blob.
    if (
      !["localhost", "127.0.0.1"].includes(host) &&
      !/^(data|blob):/.test(req.url())
    )
      offHost.add(req.url())
  })
  page.on("pageerror", (err) => say(`page error: ${err.message}`))
  page.on("response", (res) => {
    if (res.status() >= 400)
      say(`${res.status()} ${res.request().method()} ${res.url()}`)
  })
  page.on("console", (msg) => {
    if (msg.type() === "error") say(`console error: ${msg.text()}`)
  })
  return { browser, context, page, offHost }
}

// The server paces the sign-in doors per caller, register and login in one
// bucket, at one request per 5 s: a login right after a register is a 429.
const AUTH_PACE_MS = 6_000

/** Registers the person and their repository unless the substrate has them
 * already. Through the API, not the console's form: the door is the same.
 * Waits out the server's pacing after, so the sign-in that follows lands. */
export async function ensureRegistered() {
  try {
    await register()
  } finally {
    await new Promise((resolve) => setTimeout(resolve, AUTH_PACE_MS))
  }
}

async function register() {
  const res = await fetch(new URL("/register", SERVER_URL), {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({
      identity: IDENTITY,
      password: PASSWORD,
      skipTotp: true,
      label: "substrate-apps drive",
    }),
  })
  if (res.status === 201) {
    say(`registered ${IDENTITY}`)
    return
  }
  const body = await res.text()
  if (res.status === 409 || /already|taken|exists/i.test(body)) {
    say(`${IDENTITY} is registered already`)
    return
  }
  throw new Error(`register answered ${res.status}: ${body}`)
}

/** The app's connect screen: the substrate's address, checked, then Sign
 * In, which leaves for the server's own page. */
export async function connect(page) {
  await page.goto(APP_URL)
  const field = page.getByLabel("Repository or server")
  await field.waitFor()
  await field.fill(SERVER_URL)
  await page.locator('form button[type="submit"]').click()
  await page.getByText("Server found").waitFor()
  say(`server found: ${SERVER_URL}`)
  await page.locator('form button[type="submit"]').click()
  await page.waitForURL((url) => url.origin === new URL(SERVER_URL).origin)
  say(`at the server's page: ${new URL(page.url()).pathname}`)
}

/** The server's sign-in, then its approval of full access; ends back on the
 * app. */
export async function signInAndApprove(page) {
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
    say("signed in on the server's page")
  }
  const approve = page.getByRole("button", { name: /approve|allow/i }).first()
  await approve.waitFor()
  const full = page.getByRole("checkbox").first()
  if (await full.isVisible().catch(() => false)) {
    if (!(await full.isChecked())) await full.check()
  }
  await approve.click()
  say("approved")
  await page.waitForURL((url) => url.origin !== server)
}

/** Set up: installs ~/apps when the app asks, and waits for Apps. */
export async function setUp(page) {
  const apps = page.locator('[data-screen="apps"]')
  const install = page.getByRole("button", { name: "Install" })
  await Promise.race([apps.waitFor(), install.waitFor()])
  if (await install.isVisible().catch(() => false)) {
    say("Set up asks to install ~/apps")
    return { asked: true }
  }
  return { asked: false }
}

export async function install(page) {
  await page.getByRole("button", { name: "Install" }).click()
  await page.locator('[data-screen="apps"]').waitFor()
  say("installed ~/apps")
}

/** Every step from a fresh context to the Apps screen. */
export async function signedIn(page, opts = {}) {
  await ensureRegistered()
  await connect(page)
  if (opts.shots) await shot(page, opts.shots, "02-server-page")
  await signInAndApprove(page)
  const { asked } = await setUp(page)
  if (asked) {
    if (opts.shots) await shot(page, opts.shots, "03-setup")
    await install(page)
  }
  await page.locator('[data-screen="apps"]').waitFor()
}

export async function shot(page, dir, name) {
  await mkdir(dir, { recursive: true })
  const path = join(dir, `${name}.png`)
  await page.screenshot({ path, fullPage: true })
  say(`wrote ${path}`)
  return path
}

/** Creates an empty app through New App and opens it: no program, so its
 * page draws the library's sample. */
export async function createEmptyApp(page, name) {
  await page.getByRole("button", { name: "New App" }).click()
  await page.getByLabel("Name").fill(name)
  await page.getByRole("button", { name: "Create" }).click()
  await page.locator('[data-screen="app"]').waitFor()
  await page.locator("[data-app-renderer]").waitFor()
  say(`created and opened ${name}`)
}

/** The prompt box on Apps: a new app's build, opened with the prompt. */
export async function startBuild(page, prompt) {
  await page.locator('[data-screen="apps"]').waitFor()
  await page.getByLabel("A new app").fill(prompt)
  await page.getByRole("button", { name: "Build" }).click()
  await page.locator('[data-screen="build"]').waitFor()
  // The message shows once the chooser has picked the library it is built
  // in, which is one small model call.
  await page.getByText(prompt).waitFor({ timeout: 60_000 })
  say(`build opened with ${JSON.stringify(prompt)}`)
}

/** Deletes every app on Apps, through each card's Delete. */
export async function deleteApps(page) {
  await page.locator('[data-screen="apps"]').waitFor()
  const cards = page.locator("[data-app-card]")
  for (let n = await cards.count(); n > 0; n--) {
    await cards
      .first()
      .getByRole("button", { name: /^Delete / })
      .click()
    await page.getByRole("button", { name: "Delete", exact: true }).click()
    await page.waitForFunction(
      (want) => document.querySelectorAll("[data-app-card]").length === want,
      n - 1
    )
  }
  say("deleted every app")
}

async function main() {
  const dir = process.argv[2]
  if (!dir) {
    console.error("usage: node dev/drive.mjs <screenshot dir>")
    process.exit(2)
  }
  const { browser, page, offHost } = await launch()
  try {
    await page.goto(APP_URL)
    await page.getByLabel("Repository or server").waitFor()
    await shot(page, dir, "01-connect")
    await signedIn(page, { shots: dir })
    await shot(page, dir, "04-apps")
    await createEmptyApp(
      page,
      `Sample ${new Date().toISOString().slice(11, 19)}`
    )
    await page.waitForTimeout(1500)
    await shot(page, dir, "05-app-sample")
    await page.getByRole("tab", { name: "Pace" }).click()
    await page.waitForTimeout(800)
    await shot(page, dir, "06-app-sample-chart")
    await page.getByRole("tab", { name: "Add a book" }).click()
    await page.waitForTimeout(500)
    await shot(page, dir, "07-app-sample-form")
    await page.getByRole("button", { name: "Edit App" }).click()
    await page.locator('[data-screen="build"]').waitFor()
    await shot(page, dir, "08-build")
    await page.getByRole("button", { name: "Apps" }).click()
    await startBuild(page, "An app for the books I read")
    await shot(page, dir, "09-build-from-prompt")
    await page.getByRole("button", { name: "Apps" }).click()
    await deleteApps(page)
    await shot(page, dir, "10-apps-after-delete")
    await page.emulateMedia({ colorScheme: "dark" })
    await createEmptyApp(page, "Dark sample")
    await page.waitForTimeout(1500)
    await shot(page, dir, "11-app-sample-dark")
    await page.getByRole("button", { name: "Apps" }).click()
    await deleteApps(page)
    await page.emulateMedia({ colorScheme: "light" })
    await page.goto(new URL("#/settings", APP_URL).toString())
    await page.locator('[data-screen="settings"]').waitFor()
    await shot(page, dir, "12-settings")
    if (offHost.size) say(`requests off localhost: ${[...offHost].join(", ")}`)
    else say("no request left localhost")
  } finally {
    await browser.close()
  }
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  main().catch((err) => {
    console.error(`drive: ${err.stack || err.message}`)
    process.exit(1)
  })
}

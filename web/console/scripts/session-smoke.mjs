// Real storage events, navigation and form state in two tabs. Serve the
// built console and synthetic replies directly in Playwright so the test
// needs no running server and can hold a reply across a navigation.
import assert from "node:assert/strict"
import { join } from "node:path"

const origin = "https://console.example.com"
const dist = join(import.meta.dirname, "../dist")

export async function checkSessions(browser) {
  const context = await browser.newContext()
  context.setDefaultTimeout(20_000)
  const writes = []
  const errors = []
  const pending = Promise.withResolvers()
  const delayedReads = []
  let watches = 0
  let offline = false
  context.on("weberror", (err) => errors.push(err.error().message))
  await context.route("**/*", async (route) => {
    const req = route.request()
    const { pathname, searchParams } = new URL(req.url())
    if (req.isNavigationRequest())
      return route.fulfill({ path: join(dist, "index.html") })
    if (pathname.startsWith("/assets/") || pathname.endsWith(".svg")) {
      return route.fulfill({ path: join(dist, pathname) })
    }
    if (req.method() !== "GET") writes.push(pathname)
    if (req.headers().authorization === "Bearer session-grace.example.com") {
      if (req.url().includes("first-search"))
        errors.push("reused a previous search")
    }
    if (pathname === "/login") {
      const name = req.postDataJSON().identity
      return route.fulfill({
        json: {
          identity: name,
          repository: name,
          secret: "session-" + name,
          token: { id: "id-" + name },
        },
      })
    }
    if (pathname.startsWith("/tokens/")) {
      if (offline) return route.abort("internetdisconnected")
      return route.fulfill({ status: 204 })
    }
    if (pathname === "/repository/rename")
      return route.fulfill({
        json: { name: "renamed.example.com", formerNames: [] },
      })
    if (pathname === "/.well-known/substrate/server.json") {
      return route.fulfill({
        json: {
          registration: { inviteRequired: false, totpRequired: false },
          features: [{ name: "auth", revision: 6 }],
        },
      })
    }
    if (pathname === "/identity/release-notes")
      return route.fulfill({ json: { releases: [] } })
    if (pathname === "/identity") {
      const name = req.headers().authorization?.slice("Bearer session-".length)
      return route.fulfill({
        json: { name, secondFactor: false, repositories: [] },
      })
    }
    if (searchParams.get("q") === "first-search") {
      delayedReads.push(req)
      await pending.promise
    }
    if (searchParams.has("watch")) {
      watches++
      await pending.promise
      return route.fulfill({ body: '{"bookmark":1}\n' })
    }
    return route.fulfill({
      json: { items: [], records: [], properties: {}, count: 0, rows: [] },
    })
  })
  const first = await context.newPage()
  const other = await context.newPage()
  const menu = (page, name) =>
    page.getByRole("button", { name: name + ": account menu" })
  async function signIn(page, name) {
    await page.getByLabel("Your name").fill(name)
    await page.getByLabel("Password", { exact: true }).fill("example-password")
    await page.getByRole("button", { name: "Sign in", exact: true }).click()
    await menu(page, name).waitFor()
  }
  async function signOut(page, name) {
    await menu(page, name).click()
    await page.getByRole("menuitem", { name: /Sign out/ }).click()
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Sign out" })
      .click()
  }
  try {
    await first.goto(origin + "/login")
    await signIn(first, "ada.example.com")
    const sealed = await first.evaluate(() =>
      localStorage.getItem("substrate.session")
    )
    assert.ok(sealed.startsWith("v1."))
    assert.ok(!sealed.includes("session-ada"))
    await first.reload()
    await menu(first, "ada.example.com").waitFor()
    const search = first.waitForRequest(
      (r) => r.url().includes("records") && r.url().includes("first-search")
    )
    await first.goto(origin + "/search?q=first-search")
    await search
    await first
      .getByRole("link", { name: "Settings", exact: true })
      .first()
      .click()
    await other.goto(origin + "/settings")
    for (const page of [first, other])
      await page.getByRole("button", { name: "Rename…" }).click()
    await first.getByLabel("New name").fill("unsaved")
    await other.getByLabel("New name").fill("renamed")
    await other.getByLabel("Current password").fill("example-password")
    await other.getByRole("button", { name: "Rename", exact: true }).click()
    await menu(first, "renamed.example.com").waitFor()
    assert.equal(await first.getByLabel("New name").count(), 0)
    await signOut(other, "renamed.example.com")
    await first.getByLabel("Your name").waitFor()
    await signIn(other, "grace.example.com")
    await menu(first, "grace.example.com").waitFor()
    assert.ok(watches > 0)
    assert.equal(delayedReads.length, 1)
    pending.resolve()
    await first.goBack()
    await menu(first, "grace.example.com").waitFor()
    assert.equal(new URL(first.url()).pathname, "/")
    assert.equal(new URL(first.url()).search, "")
    offline = true
    await signOut(other, "grace.example.com")
    await other
      .getByRole("alert")
      .filter({ hasText: "didn’t confirm" })
      .waitFor()
    await first.getByLabel("Your name").waitFor()
    assert.deepEqual(writes, [
      "/login",
      "/repository/rename",
      "/tokens/id-ada.example.com",
      "/login",
      "/tokens/id-grace.example.com",
    ])
    await other.close()
    offline = false
    // A legacy session upgrades once, surviving reload with no bearer
    // left behind in either of the browser's Web Storage areas.
    await first.evaluate(() => {
      localStorage.setItem("substrate.token", "session-prior.example.com")
      localStorage.setItem("substrate.tokenid", "id-prior.example.com")
      localStorage.setItem("substrate.repository", "prior.example.com")
    })
    await first.reload()
    await menu(first, "prior.example.com").waitFor()
    assert.equal(
      await first.evaluate(() => localStorage.getItem("substrate.token")),
      null
    )
    await first.reload()
    await menu(first, "prior.example.com").waitFor()
    await first.evaluate(() => {
      const saved = localStorage.getItem("substrate.session")
      localStorage.setItem("substrate.session", saved.slice(0, -8) + "AAAAAAAA")
    })
    await first.reload()
    await first.getByLabel("Your name").waitFor()
    await first.addInitScript(() => {
      Object.defineProperty(globalThis, "indexedDB", {
        get() {
          throw new DOMException("storage blocked", "SecurityError")
        },
      })
    })
    await first.reload()
    await signIn(first, "temporary.example.com")
    assert.ok(
      await first.evaluate(() =>
        localStorage.getItem("substrate.session").startsWith("tab.")
      )
    )
    await first.reload()
    await first.getByLabel("Your name").waitFor()
    assert.deepEqual(errors, [])
  } finally {
    pending.resolve()
    await context.close()
  }
}

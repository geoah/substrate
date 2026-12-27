// Run after a production build. Chromium disables installation in an
// incognito context, so use a temporary profile for this check.
import assert from "node:assert/strict"
import { chromium } from "playwright-core"
import { preview } from "vite"

const apps = ["Books", "Cards", "Unknown icon"].map((name, index) => ({
  kind: "~/apps/app",
  id: `app${index}`,
  version: 1,
  properties: {
    name,
    icon: ["book-open", "layers", "../icon-512"][index],
    library: "openui-intelligent",
    program: 'root = Col([Title("Hello")])',
  },
}))

async function check(context, base) {
  const page = context.pages()[0]
  const cdp = await context.newCDPSession(page)
  await cdp.send("Page.enable")
  await page.addInitScript(() => {
    localStorage.setItem(
      "substrate.session.apps",
      JSON.stringify({
        server: "https://api.example.org",
        repository: "owner.example.org",
        clientID: new URL("client.json", location.href).href,
        token: "test",
        scopes: ["full"],
        signedInAt: Date.now(),
        details: [],
      })
    )
  })
  await page.route("https://api.example.org/**", (route) => {
    const path = decodeURIComponent(new URL(route.request().url()).pathname)
    if (path.endsWith("/changes"))
      return route.fulfill({ contentType: "text/event-stream", body: "" })
    if (path.endsWith("/records"))
      return route.fulfill({ json: { records: apps } })
    const app = apps.find((a) => path.endsWith(`/${a.kind}/${a.id}`))
    return route.fulfill({
      json: app ?? { properties: {}, version: 1, id: "sample" },
    })
  })

  await page.goto(base)
  const pageIcons = () =>
    page
      .locator('link[rel="icon"], link[rel="apple-touch-icon"]')
      .evaluateAll((links) => links.map((link) => link.href))
  const builderIcons = await pageIcons()
  const shell = await cdp.send("Page.getAppManifest")
  assert.equal(shell.manifest.startUrl, base)
  assert.deepEqual(
    (await cdp.send("Page.getInstallabilityErrors")).installabilityErrors,
    []
  )
  for (const app of apps) {
    await page.locator(`[data-app-card="${app.id}"] button`).first().click()
    await page.getByRole("button", { name: "Install App" }).waitFor()
    const { manifest, errors, data } = await cdp.send("Page.getAppManifest")
    assert.deepEqual(errors, [])
    assert.equal(manifest.startUrl, `${base}#/app/${app.id}`)
    assert.equal(manifest.id, `${base}?app=${app.id}`)
    assert.equal(manifest.name, app.properties.name)
    assert.equal(manifest.scope, base)
    assert.equal(manifest.display, "kStandalone")
    const expected = app.id === "app2" ? "app-window" : app.properties.icon
    const icon = `${base}icons/${expected}.png`
    assert.equal(new URL(JSON.parse(data).icons[0].src, base).href, icon)
    assert.deepEqual(await pageIcons(), [icon, icon])
    const { installabilityErrors } = await cdp.send(
      "Page.getInstallabilityErrors"
    )
    assert.deepEqual(installabilityErrors, [])

    await page.getByRole("button", { name: "Apps", exact: true }).click()
    await page.waitForFunction(() => document.title === "Substrate Apps")
    assert.deepEqual(await pageIcons(), builderIcons)
    assert.equal(
      (await cdp.send("Page.getAppManifest")).manifest.name,
      "Substrate Apps"
    )
  }

  await page.goto(`${base}#/app/app1`)
  await context.setOffline(true)
  await page.reload()
  await context.setOffline(false)
  await page.getByRole("button", { name: "Try Again" }).click()
  await page.waitForFunction(() => document.title === "Cards")
  assert.equal(page.url(), `${base}#/app/app1`)
  assert.deepEqual(await page.evaluate(() => caches.keys()), [])
}

const server = await preview({ preview: { host: "127.0.0.1", port: 0 } })
try {
  const context = await chromium.launchPersistentContext("", {
    channel: process.env.SUBSTRATE_APPS_BROWSER || "chrome",
    executablePath: process.env.CHROME_PATH,
    viewport: { width: 375, height: 750 },
  })
  try {
    await check(context, server.resolvedUrls.local[0])
    console.log(
      "Chromium verified each app’s install icon and retry reopened Cards."
    )
  } finally {
    await context.close()
  }
} finally {
  await server.close()
}

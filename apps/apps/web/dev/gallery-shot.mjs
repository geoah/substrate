// Screenshots of the gallery (dev/gallery.html): one program per file.
//
//   node dev/gallery-shot.mjs <out dir> [program ...]
//
// GALLERY_URL moves it (default http://127.0.0.1:5181/dev/gallery.html),
// GALLERY_WIDTH and GALLERY_SCHEME (light, dark) change the page,
// GALLERY_QUERY adds to the address (empty=1), and GALLERY_CLICK presses
// what it names first, naming the file after it: a button, a tab or a
// choice whose name begins with it (the GALLERY_CLICK_NTH one, from 0),
// or several in turn, separated by "|". GALLERY_HEIGHT sets the window's
// height, and GALLERY_FULL=0 pictures the window alone and not the whole
// page, which is how a sheet or a bar pinned to the window is seen.

import { mkdir } from "node:fs/promises"
import { join } from "node:path"

import { chromium } from "playwright-core"

const [out, ...names] = process.argv.slice(2)
if (!out) {
  console.error("usage: node dev/gallery-shot.mjs <out dir> [program ...]")
  process.exit(2)
}
const url = process.env.GALLERY_URL || "http://127.0.0.1:5181/dev/gallery.html"
const width = Number(process.env.GALLERY_WIDTH || 1280)
const colorScheme = process.env.GALLERY_SCHEME || "light"
const extra = process.env.GALLERY_QUERY ? `&${process.env.GALLERY_QUERY}` : ""
const clicks = (process.env.GALLERY_CLICK ?? "").split("|").filter(Boolean)
const nth = Number(process.env.GALLERY_CLICK_NTH || 0)
const height = Number(process.env.GALLERY_HEIGHT || 860)
const fullPage = process.env.GALLERY_FULL !== "0"

await mkdir(out, { recursive: true })
const browser = await chromium.launch({
  channel:
    process.env.SUBSTRATE_APPS_BROWSER === "chromium" ? undefined : "chrome",
  headless: true,
})
const context = await browser.newContext({
  viewport: { width, height },
  colorScheme,
  deviceScaleFactor: 2,
})
const page = await context.newPage()
const offHost = new Set()
page.on("request", (req) => {
  const host = new URL(req.url()).hostname
  if (host !== "127.0.0.1" && host !== "localhost") offHost.add(host)
})
page.on("console", (m) => {
  if (m.type() === "error") console.log(`console: ${m.text()}`)
})
for (const name of names.length ? names : ["example"]) {
  await page.goto(`${url}?p=${encodeURIComponent(name)}${extra}`)
  await page.waitForSelector("[data-app-renderer]")
  await page.waitForLoadState("networkidle")
  await page.evaluate(() => document.fonts.ready)
  await page.waitForTimeout(600)
  for (const click of clicks) {
    const named = {
      name: new RegExp(`^${click.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}`),
    }
    const target = page
      .getByRole("button", named)
      .or(page.getByRole("tab", named))
      .or(page.getByRole("radio", named))
      .nth(nth)
    await target.click()
    await page.waitForTimeout(900)
  }
  const after = clicks.length
    ? `-${clicks
        .join("-")
        .toLowerCase()
        .replace(/[^a-z0-9]+/g, "-")}`
    : ""
  const file = join(out, `${name}${after}-${colorScheme}-${width}.png`)
  await page.screenshot({ path: file, fullPage })
  console.log(file)
}
if (offHost.size)
  console.log(`requests left localhost: ${[...offHost].join(", ")}`)
await browser.close()

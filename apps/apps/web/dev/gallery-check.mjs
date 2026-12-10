// Checks of the gallery (dev/gallery.html) that need a real browser: what
// is laid out, measured. Unit tests draw the components without layout, so
// an overlap, a label cut short or a bar in the wrong place passes them.
//
//   pnpm dev, then: node dev/gallery-check.mjs
//
// It prints a line per check and exits 1 when one fails. GALLERY_URL moves
// it (default http://127.0.0.1:5181/dev/gallery.html), and
// SUBSTRATE_APPS_BROWSER=chromium takes Playwright's chromium over Chrome.

import { chromium } from "playwright-core"

const url = process.env.GALLERY_URL || "http://127.0.0.1:5181/dev/gallery.html"
const PHONES = [320, 360, 390]

const browser = await chromium.launch({
  channel:
    process.env.SUBSTRATE_APPS_BROWSER === "chromium" ? undefined : "chrome",
  headless: true,
})
let failed = 0
function say(ok, what, detail = "") {
  if (!ok) failed++
  console.log(`${ok ? "ok  " : "FAIL"} ${what}${detail ? `: ${detail}` : ""}`)
}

/** A page of the gallery, with every console error kept. */
async function open(program, { width = 390, height = 844, query = "" } = {}) {
  const context = await browser.newContext({ viewport: { width, height } })
  const page = await context.newPage()
  const errors = []
  page.on("console", (m) => {
    if (m.type() === "error") errors.push(m.text().slice(0, 160))
  })
  page.on("pageerror", (e) => errors.push(String(e).slice(0, 160)))
  await page.goto(`${url}?p=${program}${query}`)
  await page.waitForSelector("[data-app-renderer]")
  await page.waitForLoadState("networkidle")
  await page.evaluate(() => document.fonts.ready)
  await page.waitForTimeout(500)
  return { page, errors, close: () => context.close() }
}

/** Text that is cut short in what is drawn: an ellipsis, a clamp of
 * lines, or text spilling out of its box. A row that scrolls sideways is
 * not one: it is meant to. */
function cutText() {
  const root =
    document.querySelector("dialog[open]") ??
    document.querySelector("[data-app-renderer]")
  const found = new Set()
  for (const el of root.querySelectorAll("*")) {
    const cs = getComputedStyle(el)
    const box = el.getBoundingClientRect()
    if (cs.display === "none" || box.width === 0 || box.height === 0) continue
    const text = (el.innerText || "").trim().replace(/\s+/g, " ").slice(0, 40)
    if (!text) continue
    const hides = cs.overflowX === "hidden" || cs.overflowX === "clip"
    if (
      hides &&
      el.scrollWidth - el.clientWidth > 1 &&
      (cs.textOverflow === "ellipsis" || cs.whiteSpace === "nowrap")
    )
      found.add(`"${text}" (ellipsis)`)
    else if (
      cs.webkitLineClamp &&
      cs.webkitLineClamp !== "none" &&
      el.scrollHeight - el.clientHeight > 1
    )
      found.add(`"${text}" (clamped)`)
  }
  return [...found]
}

// 1. The worked example and the hand-written islands, on three phones:
// nothing a person reads is cut short, on any screen of the bar.
for (const program of ["example", "islands"])
  for (const width of PHONES) {
    const { page, errors, close } = await open(program, { width, height: 800 })
    const cut = []
    const screens = await page.locator('.sa-dock [role="tab"]').count()
    for (let n = 0; n < Math.max(1, screens); n++) {
      if (screens) await page.locator('.sa-dock [role="tab"]').nth(n).click()
      await page.waitForTimeout(350)
      cut.push(...(await page.evaluate(cutText)))
    }
    say(
      cut.length === 0,
      `${program} at ${width} px: no text cut short`,
      cut.slice(0, 3).join(", ")
    )
    say(
      errors.length === 0,
      `${program} at ${width} px: no console errors`,
      errors[0]
    )
    await close()
  }

// 2. The edges, on the narrowest phone.
{
  const { page, errors, close } = await open("edges", {
    width: 320,
    height: 640,
  })
  const tabs = await page.locator('.sa-dock [role="tab"]').evaluateAll((els) =>
    els.map((e) => {
      const r = e.getBoundingClientRect()
      return [r.left, r.right]
    })
  )
  const bar = await page.locator(".sa-tabbar-docked").boundingBox()
  const overlap = tabs.some(
    ([, right], n) => n + 1 < tabs.length && right > tabs[n + 1][0] + 0.5
  )
  const inside = tabs.every(
    ([left, right]) => left >= bar.x - 0.5 && right <= bar.x + bar.width + 0.5
  )
  say(
    tabs.length === 5 && !overlap && inside,
    "five screens share a 320 px bar without overlapping"
  )
  say(
    (await page.locator("button button").count()) === 0,
    "no button is drawn inside a button"
  )
  // A list in Markdown keeps its markers: the app shell's reset takes
  // them off every other list.
  await page.locator('.sa-dock [role="tab"]').nth(2).click()
  await page.waitForTimeout(400)
  const markers = await page.evaluate(() =>
    ["ol", "ul"].map(
      (tag) =>
        getComputedStyle(
          document.querySelector(`${tag}.openui-intelligent-markdown-list`) ??
            document.body
        ).listStyleType
    )
  )
  say(
    markers.join() === "decimal,disc",
    "a Markdown list is drawn with its numbers and its bullets",
    markers.join()
  )
  // A chosen tile's corner check covers nothing the program drew in it.
  const covered = await page.evaluate(() => {
    const tile = document.querySelector(
      '.openui-intelligent-pressable[aria-pressed="true"]'
    )
    const box = tile.getBoundingClientRect()
    const mark = getComputedStyle(tile, "::before")
    const right = box.right - parseFloat(mark.right)
    const top = box.top + parseFloat(mark.top)
    const check = {
      left: right - parseFloat(mark.width),
      right,
      top,
      bottom: top + parseFloat(mark.height),
    }
    return [...tile.querySelectorAll("*")]
      .filter((el) => el.childElementCount === 0 && el.textContent.trim())
      .filter((el) => {
        const r = el.getBoundingClientRect()
        return (
          r.left < check.right - 0.5 &&
          r.right > check.left + 0.5 &&
          r.top < check.bottom - 0.5 &&
          r.bottom > check.top + 0.5
        )
      })
      .map((el) => el.textContent.trim())
  })
  say(
    covered.length === 0,
    "a chosen tile's check covers none of the tile's words",
    covered.join(", ")
  )
  // A short screen: the dock at the foot of the window, and nothing to scroll.
  await page.locator('.sa-dock [role="tab"]').last().click()
  await page.waitForTimeout(400)
  const dock = await page.locator(".sa-dock").boundingBox()
  const gap = 640 - (dock.y + dock.height)
  const scroll = await page.evaluate(
    () => document.documentElement.scrollHeight - innerHeight
  )
  say(
    gap >= 0 && gap <= 48 && scroll <= 1,
    "on a short screen the dock rests at the window's foot",
    `${Math.round(gap)} px above it, ${scroll} px to scroll`
  )
  say(errors.length === 0, "edges at 320 px: no console errors", errors[0])
  await close()
}

// 3. The edges, on a phone: the keyboard, a refused write, a write.
{
  const { page, errors, close } = await open("edges")
  await page.keyboard.press("Tab")
  const first = await page.evaluate(
    () =>
      document.activeElement?.closest(".sa-dock") !== null &&
      document.activeElement?.getAttribute("role")
  )
  say(first === "tab", "Tab comes first to the bar of screens")
  await page.keyboard.press("End")
  const last = await page.evaluate(() =>
    document.activeElement?.getAttribute("aria-selected")
  )
  say(last === "true", "End opens the last screen and keeps the bar's focus")
  await page.keyboard.press("Home")
  // The marker lies on the open pill, measured.
  const mark = await page
    .locator(".sa-tabpills")
    .first()
    .evaluate((el) => {
      const open = el
        .querySelector('[aria-selected="true"]')
        .getBoundingClientRect()
      const m = new DOMMatrixReadOnly(
        getComputedStyle(el, "::before").transform
      )
      return Math.abs(m.m41 - (open.left - el.getBoundingClientRect().left))
    })
  say(
    mark < 1.5,
    "a pill's marker lies on the open pill",
    `${mark.toFixed(1)} px off`
  )
  await page.getByRole("button", { name: "Open the sheet" }).click()
  await page.waitForSelector("dialog[open]")
  // A sheet is modal by hand (Dialog.tsx), so that what OpenUI's controls
  // open in the page's body can be pressed over it: a menu, a calendar.
  const held = await page.evaluate(() => {
    const layer = document.querySelector("dialog[open]")
    return {
      inBody: layer.parentElement === document.body,
      rest: [...document.body.children]
        .filter((el) => el !== layer && el.getClientRects().length > 0)
        .every((el) => el.inert),
      focus: layer.contains(document.activeElement),
    }
  })
  say(
    held.inBody && held.rest && held.focus,
    "an open sheet holds the focus and the rest of the page inert",
    JSON.stringify(held)
  )
  await page.getByRole("button", { name: "Fail a write here" }).click()
  await page.waitForTimeout(500)
  const said = page.locator("dialog[open] .sa-dialog-refusal")
  say(
    (await said.count()) === 1 && (await said.isVisible()),
    "a refused write is said in the open sheet"
  )
  await page.locator("dialog[open] .sa-notice-dismiss").click()
  await page.locator("dialog[open]").getByRole("combobox").click()
  const option = page.getByRole("option", { name: "Second choice" })
  await option.waitFor()
  const menuOnTop = await option.evaluate((el) => {
    const r = el.getBoundingClientRect()
    const at = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)
    return el.contains(at) || at?.contains(el)
  })
  await page.keyboard.press("Escape")
  await page.waitForTimeout(300)
  const stillOpen = (await page.locator("dialog[open]").count()) === 1
  await page.locator("dialog[open]").getByRole("combobox").click()
  await page
    .getByRole("option", { name: "Second choice" })
    .click({ timeout: 3000 })
    .catch(() => {})
  await page.waitForTimeout(300)
  say(
    menuOnTop &&
      stillOpen &&
      (await page.locator("dialog[open]").getByText("Picked b").count()) === 1,
    "a Select in a sheet opens over it, takes a choice, and Escape closes the menu alone"
  )
  await page.locator("dialog[open] .openui-date-picker-trigger").first().click()
  const calendar = page.locator(".openui-date-picker-content")
  await calendar.waitFor({ timeout: 3000 }).catch(() => {})
  const calendarOnTop =
    (await calendar.count()) === 1 &&
    (await calendar.evaluate((el) => {
      const r = el.getBoundingClientRect()
      const at = document.elementFromPoint(
        r.x + r.width / 2,
        r.y + r.height / 2
      )
      return el.contains(at)
    }))
  say(calendarOnTop, "a DatePicker's calendar in a sheet is drawn over it")
  // The calendar does not listen for Escape: the sheet closes it, and
  // stays for the next one.
  await page.keyboard.press("Escape")
  await page.waitForTimeout(300)
  say(
    (await calendar.count()) === 0 &&
      (await page.locator("dialog[open]").count()) === 1,
    "Escape closes a calendar over a sheet, and the sheet stays"
  )
  await page.keyboard.press("Escape")
  await page.waitForTimeout(300)
  const after = await page.evaluate(() => ({
    sheets: document.querySelectorAll("dialog[open]").length,
    inert: document.querySelectorAll("body > [inert]").length,
    focus: document.activeElement?.getAttribute("aria-label"),
  }))
  say(
    after.sheets === 0 && after.inert === 0 && after.focus === "Open the sheet",
    "a closed sheet lets the page go and gives the focus back to what opened it",
    JSON.stringify(after)
  )
  await page.locator('.sa-dock [role="tab"]').nth(1).click()
  await page.getByRole("button", { name: "Rename a book" }).click()
  await page.waitForTimeout(700)
  say(
    (await page.getByText("Renamed by a write").count()) > 0,
    "a write is followed by the lists reading again"
  )
  say(errors.length === 0, "edges at 390 px: no console errors", errors[0])
  await close()
}

// 4. The icons in a head that open a panel are named for it.
{
  const { page, close } = await open("books-rating")
  const names = await page
    .locator(".openui-intelligent-popover-trigger")
    .evaluateAll((els) => els.map((e) => e.getAttribute("aria-label")))
  say(
    names.length === 2 && names.join() === "Sort by,Rating",
    "a popover's trigger is named for what it opens",
    names.join(", ")
  )
  await close()
}

// 5. Right to left: the marker still lies on the open pill, and the
// corner island is at the other corner.
{
  const { page, close } = await open("edges", { query: "&dir=rtl" })
  const mark = await page
    .locator(".sa-tabpills")
    .first()
    .evaluate((el) => {
      const open = el
        .querySelector('[aria-selected="true"]')
        .getBoundingClientRect()
      const m = new DOMMatrixReadOnly(
        getComputedStyle(el, "::before").transform
      )
      return Math.abs(m.m41 - (open.left - el.getBoundingClientRect().left))
    })
  say(
    mark < 1.5,
    "right to left, a pill's marker lies on the open pill",
    `${mark.toFixed(1)} px off`
  )
  const corner = await page
    .locator('.sa-dock .sa-island[data-float="bottom-end"]')
    .boundingBox()
  say(corner.x < 195, "right to left, the corner island is at the left")
  await close()
}

await browser.close()
console.log(failed ? `${failed} failed` : "all passed")
process.exit(failed ? 1 : 0)

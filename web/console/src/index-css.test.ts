/** The palette's reading promises, checked against the stylesheet itself so a
 * retuned token cannot quietly fall back below what a person reads. */

import { describe, expect, it } from "vitest"

// Vitest empties an imported stylesheet, `?raw` included, so the file is read
// from disk. The console's tsconfig carries no Node types, so the specifier
// is a `string` tsc does not try to resolve.
const NODE_FS: string = "node:fs"
const fs: { readFileSync: (path: URL, encoding: "utf8") => string } =
  await import(/* @vite-ignore */ NODE_FS)
const css = fs.readFileSync(new URL("./index.css", import.meta.url), "utf8")

function block(selector: string): string {
  const start = css.indexOf(`${selector} {`)
  return css.slice(start, css.indexOf("}", start))
}

function token(scope: string, name: string): string {
  const match = new RegExp(`--${name}:\\s*(#[0-9a-f]{6});`).exec(block(scope))
  if (!match) throw new Error(`--${name} is not a hex colour in ${scope}`)
  return match[1]
}

function parseHex(hex: string): [number, number, number] {
  const n = parseInt(hex.slice(1), 16)
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255]
}

function rgbaToken(
  scope: string,
  name: string
): { rgb: [number, number, number]; a: number } {
  const match = new RegExp(`--${name}:\\s*rgba\\(([^)]+)\\);`).exec(
    block(scope)
  )
  if (!match) throw new Error(`--${name} is not an rgba colour in ${scope}`)
  const [r, g, b, a] = match[1].split(",").map(Number)
  return { rgb: [r, g, b], a }
}

function composite(
  fg: [number, number, number],
  alpha: number,
  bg: [number, number, number]
): string {
  const channels = fg.map((c, i) => Math.round(c * alpha + bg[i] * (1 - alpha)))
  return `#${channels.map((c) => c.toString(16).padStart(2, "0")).join("")}`
}

function luminance(hex: string): number {
  const [r, g, b] = [1, 3, 5].map((i) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x)
  return (hi + 0.05) / (lo + 0.05)
}

describe("the palette", () => {
  it("points text-faint at the text tone and keeps the decoration tone", () => {
    expect(css).toContain("--color-faint: var(--faint-text);")
    expect(css).toContain("--color-faint-deco: var(--faint);")
  })

  it("reads faint text more clearly than the decoration tone, on every surface", () => {
    for (const scope of [":root", ".dark"]) {
      const text = token(scope, "faint-text")
      const deco = token(scope, "faint")
      for (const surface of [
        "background",
        "sidebar",
        "panel",
        "muted",
        "secondary",
      ]) {
        const on = token(scope, surface)
        expect(contrast(text, on), `${scope} on ${surface}`).toBeGreaterThan(
          contrast(deco, on)
        )
        expect(
          contrast(text, on),
          `${scope} faint-text on ${surface}`
        ).toBeGreaterThanOrEqual(4.5)
      }
      if (scope === ":root") {
        expect(
          contrast(text, token(":root", "primary-soft")),
          ":root faint-text on primary-soft"
        ).toBeGreaterThanOrEqual(4.5)
      } else {
        const { rgb, a } = rgbaToken(".dark", "primary-soft")
        for (const base of ["background", "card"]) {
          const blended = composite(rgb, a, parseHex(token(".dark", base)))
          expect(
            contrast(text, blended),
            `.dark faint-text on primary-soft over ${base}`
          ).toBeGreaterThanOrEqual(4.5)
        }
      }
    }
  })

  it("keeps dark and light primary, destructive, and soft-pill pairs AA readable", () => {
    const pairs = [
      ["warning", "warn-soft"],
      ["ok", "ok-soft"],
      ["primary-text", "primary-soft"],
      ["destructive", "bad-soft"],
    ]
    for (const [ink, fill] of pairs) {
      expect(
        contrast(token(":root", ink), token(":root", fill)),
        `light ${ink} on ${fill}`
      ).toBeGreaterThanOrEqual(4.5)
      const { rgb, a } = rgbaToken(".dark", fill)
      for (const surface of ["background", "card"]) {
        const blended = composite(rgb, a, parseHex(token(".dark", surface)))
        expect(
          contrast(token(".dark", ink), blended),
          `dark ${ink} on ${fill} over ${surface}`
        ).toBeGreaterThanOrEqual(4.5)
      }
    }
    for (const scope of [":root", ".dark"]) {
      expect(
        contrast(
          token(scope, "destructive-foreground"),
          token(scope, "destructive")
        ),
        `${scope} destructive button text`
      ).toBeGreaterThanOrEqual(4.5)
      for (const surface of ["background", "panel"]) {
        expect(
          contrast(token(scope, "primary-text"), token(scope, surface)),
          `${scope} primary-text on ${surface}`
        ).toBeGreaterThanOrEqual(4.5)
      }
    }
  })

  it("reads every provider brand token cleanly on the page background in both modes", () => {
    const brands = [
      "google",
      "linear",
      "slack",
      "beeper",
      "whoop",
      "applehealth",
      "firecrawl",
      "synci",
      "hue",
      "switchbot",
      "aqara",
      "unifi",
      "homekit",
      "ashby",
      "granola",
      "wiz",
      "datadog",
    ]
    for (const scope of [":root", ".dark"]) {
      const bg = token(scope, "background")
      for (const brand of brands) {
        expect(
          contrast(token(scope, `brand-${brand}`), bg),
          `${scope} --brand-${brand}`
        ).toBeGreaterThanOrEqual(4.5)
      }
    }
  })

  // A kind hue's ink carries words, not only a glyph: an enum value ("High")
  // is its label on its hue at 12px.
  it("reads every kind hue's ink on its own tile, in both modes", () => {
    const hues = [
      "gray",
      "brown",
      "orange",
      "yellow",
      "green",
      "teal",
      "blue",
      "purple",
      "pink",
      "red",
    ]
    for (const scope of [":root", ".dark"]) {
      for (const hue of hues) {
        const ratio = contrast(
          token(scope, `kind-${hue}-fg`),
          token(scope, `kind-${hue}-bg`)
        )
        expect(ratio, `${scope} ${hue}`).toBeGreaterThanOrEqual(4.5)
      }
    }
  })
})

import { createHash } from "node:crypto"
import { readdirSync, readFileSync, statSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { substrateSite } from "@substrate/vite"
import { createElement } from "react"
import { renderToStaticMarkup } from "react-dom/server"
import { defineConfig, type Plugin } from "vite"
import app from "../app.json" with { type: "json" }

// A home screen can fetch its icon after the tab has closed. Serve a
// static PNG for every icon a saved app can name, without its record ID.
function installIcons(): Plugin {
  return {
    name: "apps-install-icons",
    apply: "build",
    async generateBundle() {
      const { Resvg } = await import("@resvg/resvg-js")
      const { dynamicIconImports, iconNames } =
        await import("lucide-react/dynamic")
      for (const name of iconNames) {
        const { default: Icon } = await dynamicIconImports[name]()
        // Match the 24px glyph on a 44px tile in the Apps list.
        const glyph = renderToStaticMarkup(
          createElement(Icon, { x: 10, y: 10, size: 24, color: "white" })
        )
        const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="512" height="512" viewBox="0 0 44 44">${glyph}</svg>`
        const image = new Resvg(svg, {
          background: app.accent.light,
          font: { loadSystemFonts: false },
        }).render()
        this.emitFile({
          type: "asset",
          fileName: `icons/${name}.png`,
          source: image.asPng(),
        })
      }
    },
  }
}

function hashTree(hash: ReturnType<typeof createHash>, target: string): void {
  const st = statSync(target)
  if (st.isDirectory()) {
    for (const entry of readdirSync(target).sort()) {
      hashTree(hash, join(target, entry))
    }
    return
  }
  if (!target.endsWith(".test.ts") && !target.endsWith(".test.tsx")) {
    hash.update(target)
    hash.update("\0")
    hash.update(readFileSync(target))
    hash.update("\0")
  }
}

/** Content stamp over the package documents, component versions, tool specs,
 * and OpenUI dependency pins so returning visits skip loading both UI
 * libraries when all ~/apps record signatures still match this stamp. */
function packageStamp(): string {
  const root = import.meta.dirname
  const hash = createHash("sha256")
  for (const rel of [
    "package.json",
    "src/package",
    "src/runtime/components",
    "src/runtime/tools.ts",
    "src/runtime/libraryMeta.ts",
    "src/runtime/loadDashboard.tsx",
    "src/runtime/loadIntelligent.tsx",
  ]) {
    hashTree(hash, join(root, rel))
  }
  return hash.digest("hex").slice(0, 16)
}

// SUBSTRATE_WEB_URL is where a build is served (an https URL ending in /);
// without it, the build is a local app served at / (@substrate/vite). The
// root is this folder wherever the build runs from: the version stamped is
// its package.json's.
export default defineConfig({
  root: import.meta.dirname,
  define: {
    __SUBSTRATE_APPS_PACKAGE_STAMP__: JSON.stringify(packageStamp()),
  },
  plugins: [
    react(),
    tailwindcss(),
    installIcons(),
    substrateSite({
      app: new URL("../app.json", import.meta.url),
      shortName: "Apps",
    }),
  ],
  resolve: {
    // @openuidev/react-lang mounts this widget in development, and it loads
    // its code from a CDN at run time; the stand-in mounts nothing.
    alias: {
      "@openuidev/devtools": fileURLToPath(
        new URL("./src/runtime/devtools.ts", import.meta.url)
      ),
    },
  },
  server: { port: 5181, strictPort: true },
  build: { target: "es2022", sourcemap: true },
})

import { createHash } from "node:crypto"
import { readdirSync, readFileSync, statSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { substrateSite } from "@substrate/vite"
import { defineConfig } from "vite"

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

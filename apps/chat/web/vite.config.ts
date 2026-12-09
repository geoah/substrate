import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { substrateSite } from "@substrate/vite"
import { defineConfig } from "vite"

export default defineConfig({
  root: import.meta.dirname,
  plugins: [
    react(),
    tailwindcss(),
    substrateSite({
      app: new URL("../app.json", import.meta.url),
      shortName: "Chat",
    }),
  ],
  server: { port: 5174, strictPort: true },
  build: { target: "es2022", sourcemap: true },
})

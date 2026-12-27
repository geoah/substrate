// Only the tab displaying a saved app knows its name. Ask that tab for
// the manifest so a static host needs neither a session nor a copy of it.
self.addEventListener("activate", (event) =>
  event.waitUntil(self.clients.claim())
)

async function appManifest(event) {
  const client = await self.clients.get(event.clientId)
  if (!client) return new Response(null, { status: 404 })

  const { port1, port2 } = new MessageChannel()
  try {
    const manifest = await new Promise((resolve) => {
      const timer = setTimeout(() => resolve(null), 3000)
      port1.onmessage = ({ data }) => {
        clearTimeout(timer)
        resolve(data)
      }
      client.postMessage({ manifest: event.request.url }, [port2])
    })
    if (!manifest) return new Response(null, { status: 404 })
    return Response.json(manifest, {
      headers: {
        "Content-Type": "application/manifest+json",
        "Cache-Control": "no-store",
      },
    })
  } finally {
    port1.close()
  }
}

const base = new URL(self.registration.scope)
const manifest = new URL("app.webmanifest", base)

self.addEventListener("fetch", (event) => {
  const request = event.request
  if (request.method !== "GET") return
  const url = new URL(request.url)
  if (url.origin !== base.origin) return
  if (url.pathname === manifest.pathname) {
    event.respondWith(appManifest(event))
  } else if (
    request.mode === "navigate" &&
    url.pathname === base.pathname &&
    !url.search
  ) {
    // Leave API calls and sign-in callbacks alone. Reload keeps the app hash.
    event.respondWith(fetch(request).catch(offline))
  }
})

function offline() {
  return new Response(
    `<!doctype html>
    <html lang="en">
      <meta name="viewport" content="width=device-width, initial-scale=1">
      <meta name="color-scheme" content="light dark">
      <title>Substrate Apps</title>
      <style>body { font: 1rem system-ui; margin: 15vh auto; padding: 1.5rem; max-width: 24rem }</style>
      <h1>Can’t reach Apps</h1>
      <p>Check your connection, then reload to open your app.</p>
      <button type="button" onclick="location.reload()">Try Again</button>
    </html>`,
    {
      status: 503,
      headers: {
        "Content-Type": "text/html; charset=utf-8",
        "Cache-Control": "no-store",
      },
    }
  )
}

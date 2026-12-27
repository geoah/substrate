import { Alert, BarButton, useMediaQuery } from "@substrate/react"
import { Download } from "lucide-react"
import type { IconName } from "lucide-react/dynamic"
import { useEffect, useState, useSyncExternalStore } from "react"
import { routeHash } from "../route"

const base = import.meta.env.BASE_URL

function controller() {
  const worker = navigator.serviceWorker?.controller
  return worker?.scriptURL ===
    new URL(`${base}apps-worker.js`, location.origin).href
    ? worker
    : null
}

function installManifest(id: string, name: string, iconURL: string) {
  return {
    // Browsers discard fragments from install IDs. Keep the launch route
    // in the hash so opening the app sends no record ID to the host.
    id: `${base}?app=${encodeURIComponent(id)}`,
    start_url: base + routeHash({ screen: "app", id }),
    scope: base,
    name,
    short_name: name,
    display: "standalone",
    background_color: "#f2f2f7",
    theme_color: "#6e56cf",
    icons: [
      {
        src: iconURL,
        sizes: "512x512",
        type: "image/png",
        purpose: "any maskable",
      },
    ],
  }
}

function subscribe(change: () => void) {
  navigator.serviceWorker?.addEventListener("controllerchange", change)
  return () =>
    navigator.serviceWorker?.removeEventListener("controllerchange", change)
}

interface InstallPrompt extends Event {
  prompt(): Promise<unknown>
}

export function InstallApp({
  id,
  name,
  icon,
}: {
  id: string
  name: string
  icon: IconName
}) {
  const worker = useSyncExternalStore(subscribe, controller)
  const standalone = useMediaQuery("(display-mode: standalone)")
  const [installed, setInstalled] = useState(false)
  const [help, setHelp] = useState(false)
  const [prompt, setPrompt] = useState<InstallPrompt>()

  useEffect(() => {
    const link = document.querySelector<HTMLLinkElement>('link[rel="manifest"]')
    if (!worker || !link) return
    const apple = document.querySelector<HTMLMetaElement>(
      'meta[name="apple-mobile-web-app-title"]'
    )
    const iconURL = `${base}icons/${icon}.png`
    const icons = document.querySelectorAll<HTMLLinkElement>(
      'link[rel="icon"], link[rel="apple-touch-icon"]'
    )
    const previous = {
      icons: Array.from(icons, (link) => link.href),
      href: link.href,
      title: document.title,
      apple: apple?.content,
    }
    const url = new URL(`${base}app.webmanifest`, location.origin)
    url.searchParams.set("app", id)
    const answer = (event: MessageEvent<{ manifest?: string }>) => {
      if (event.source === worker && event.data?.manifest === url.href)
        event.ports[0]?.postMessage(installManifest(id, name, iconURL))
    }
    const offer = (event: Event) => {
      event.preventDefault()
      setPrompt(event as InstallPrompt)
    }
    const finish = () => setInstalled(true)
    window.addEventListener("appinstalled", finish)
    navigator.serviceWorker.addEventListener("message", answer)
    window.addEventListener("beforeinstallprompt", offer)
    document.title = name
    if (apple) apple.content = name
    for (const image of icons) image.href = iconURL
    link.href = url.href
    return () => {
      window.removeEventListener("appinstalled", finish)
      navigator.serviceWorker.removeEventListener("message", answer)
      window.removeEventListener("beforeinstallprompt", offer)
      document.title = previous.title
      if (apple) apple.content = previous.apple ?? ""
      icons.forEach((image, index) => {
        image.href = previous.icons[index]
      })
      link.href = previous.href
    }
  }, [worker, id, name, icon])

  if (!worker || standalone || installed) return null
  return (
    <>
      <BarButton
        aria-label="Install App"
        title="Install App"
        onClick={() => {
          if (!prompt) return setHelp(true)
          setPrompt(undefined)
          void prompt.prompt().catch(() => setHelp(true))
        }}
      >
        <Download className="size-5" aria-hidden />
      </BarButton>
      <Alert
        open={help}
        title={`Install ${name}`}
        message="On iPhone or iPad, tap Share in Safari, then Add to Home Screen. In other browsers, look for Install app or Add to Home Screen in the browser menu."
        onCancel={() => setHelp(false)}
        buttons={[{ label: "Done", onClick: () => setHelp(false) }]}
      />
    </>
  )
}

import { SubstrateApp, webManifest } from "@substrate/react"
import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import { App } from "./App"
import { AppKind } from "./package"
import { usePackageInstalled } from "./setupState"
import "./index.css"

if (import.meta.env.PROD && "serviceWorker" in navigator) {
  void navigator.serviceWorker
    .register(`${import.meta.env.BASE_URL}apps-worker.js`)
    .catch(() => {
      // Private browsing can disable workers. The app still runs in a tab.
    })
}

// app.json's id and scope. `full` alone, with no package detail: the
// builder declares kinds and a built app reaches whatever kinds it is
// about, which no scoped token can, and a full request installs nothing,
// so Set up applies ~/apps itself.
const manifest = webManifest({
  id: "apps",
  name: "Substrate Apps",
  scopes: ["full"],
  details: [],
  softwareVersion: __APP_VERSION__,
})

/** The shell over the app kind once Set up has installed it. */
function Root() {
  const installed = usePackageInstalled()
  return (
    <SubstrateApp
      manifest={manifest}
      kinds={installed ? [AppKind] : []}
      kept="apps"
      tagline="Small apps over your own records, built by asking."
      icon={
        <img
          src={`${import.meta.env.BASE_URL}icon-512.png`}
          alt=""
          className="size-24 rounded-[22%] shadow-md"
        />
      }
    >
      <App />
    </SubstrateApp>
  )
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <Root />
  </StrictMode>
)

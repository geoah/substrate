import { SubstrateApp, webManifest } from "@substrate/react"
import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import { App } from "./App"
import "./index.css"

const manifest = webManifest({
  id: "chat",
  name: "Substrate Chat",
  scopes: ["full"],
  details: [],
  packageNames: {},
  softwareVersion: __APP_VERSION__,
})

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <SubstrateApp
      manifest={manifest}
      kept="conversations"
      kinds={[]}
      tagline="Talk live with Moss on your Substrate."
    >
      <App />
    </SubstrateApp>
  </StrictMode>
)

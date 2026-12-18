import { useState } from "react"
import { BuildScreen } from "./builder"
import { useRoute } from "./route"
import { type LibraryId } from "./runtime"
import { AppScreen } from "./screens/AppScreen"
import { AppsScreen } from "./screens/AppsScreen"
import { SettingsScreen } from "./screens/SettingsScreen"
import { SetupGate } from "./screens/SetupGate"

interface PendingBuild {
  id: string
  prompt?: string
  library?: LibraryId
}

/** The screens, behind Set up: Apps, a build, one app, and Settings. */
export function App() {
  const [route, go] = useRoute()
  const [pendingBuild, setPendingBuild] = useState<PendingBuild | null>(null)
  const home = () => go({ screen: "apps" })
  const launch =
    route.screen === "build" && pendingBuild?.id === route.id
      ? pendingBuild
      : undefined
  return (
    <SetupGate>
      {route.screen === "build" ? (
        <BuildScreen
          key={route.id}
          appId={route.id}
          prompt={launch?.prompt}
          library={launch?.library}
          onPromptConsumed={() =>
            setPendingBuild((cur) => (cur?.id === route.id ? null : cur))
          }
          onBack={home}
          onOpen={() => go({ screen: "app", id: route.id })}
        />
      ) : route.screen === "app" ? (
        <AppScreen
          key={route.id}
          id={route.id}
          onBack={home}
          onEdit={() => go({ screen: "build", id: route.id })}
        />
      ) : route.screen === "settings" ? (
        <SettingsScreen onBack={home} />
      ) : (
        <AppsScreen
          onOpen={(id) => go({ screen: "app", id })}
          onBuild={(id, prompt, library) => {
            setPendingBuild({ id, prompt, library })
            go({ screen: "build", id })
          }}
          onSettings={() => go({ screen: "settings" })}
        />
      )}
    </SetupGate>
  )
}

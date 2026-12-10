import { BuildScreen } from "./builder"
import { useRoute } from "./route"
import { AppScreen } from "./screens/AppScreen"
import { AppsScreen } from "./screens/AppsScreen"
import { SettingsScreen } from "./screens/SettingsScreen"
import { SetupGate } from "./screens/SetupGate"

/** The screens, behind Set up: Apps, a build, one app, and Settings. */
export function App() {
  const [route, go] = useRoute()
  const home = () => go({ screen: "apps" })
  return (
    <SetupGate>
      {route.screen === "build" ? (
        <BuildScreen
          key={route.id}
          appId={route.id}
          prompt={route.prompt}
          library={route.library}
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
          onBuild={(id, prompt, library) =>
            go({ screen: "build", id, prompt, library })
          }
          onSettings={() => go({ screen: "settings" })}
        />
      )}
    </SetupGate>
  )
}

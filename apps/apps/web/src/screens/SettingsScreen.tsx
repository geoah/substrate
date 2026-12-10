import { LargeTitle, NavBar, SubstrateSettings } from "@substrate/react"
import { AppKind } from "../package"

/** Settings: the kit's sections, in every app's order. */
export function SettingsScreen(props: { onBack: () => void }) {
  return (
    <div className="mx-auto w-full max-w-2xl pb-16" data-screen="settings">
      <NavBar onBack={props.onBack} backLabel="Apps" />
      <LargeTitle>Settings</LargeTitle>
      <div className="px-4">
        <SubstrateSettings kindLabels={{ [AppKind.kind]: "App" }} />
      </div>
    </div>
  )
}

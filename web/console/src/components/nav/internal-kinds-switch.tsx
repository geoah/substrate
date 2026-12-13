import { ToggleSwitch } from "@/components/nav/toggle-switch"
import { useConsolePreferences } from "@/hooks/use-console-preferences"

const LABEL = "Show internal kinds"

export function InternalKindsSwitch({ labeled = true }: { labeled?: boolean }) {
  const { preferences, busy, set } = useConsolePreferences()
  const control = (
    <ToggleSwitch
      checked={preferences.showInternalKinds}
      onChange={(on) => set("showInternalKinds", on)}
      label={LABEL}
      disabled={busy}
    />
  )
  if (!labeled) return control
  return (
    <label className="inline-flex min-h-8 cursor-pointer items-center gap-2 text-[13px] text-muted-foreground">
      {control}
      {LABEL}
    </label>
  )
}

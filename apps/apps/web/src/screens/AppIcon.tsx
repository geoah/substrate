import { AppWindow } from "lucide-react"
import { DynamicIcon, iconNames, type IconName } from "lucide-react/dynamic"

const known = new Set<string>(iconNames)

export function appIconName(name: string): IconName {
  return known.has(name) ? (name as IconName) : "app-window"
}

/** An app's lucide icon by name, or a plain window for a name lucide lacks.
 * Each icon is its own chunk of this build, loaded when first drawn. */
export function AppIcon(props: { name: string; className?: string }) {
  const className = props.className ?? "size-5 shrink-0 text-accent-text"
  return (
    <DynamicIcon
      name={appIconName(props.name)}
      className={className}
      aria-hidden
      fallback={() => <AppWindow className={className} aria-hidden />}
    />
  )
}

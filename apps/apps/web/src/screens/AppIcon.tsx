import { AppWindow } from "lucide-react"
import { DynamicIcon, iconNames, type IconName } from "lucide-react/dynamic"

const known = new Set<string>(iconNames)

/** An app's lucide icon by name, or a plain window for a name lucide lacks.
 * Each icon is its own chunk of this build, loaded when first drawn. */
export function AppIcon(props: { name: string; className?: string }) {
  const className = props.className ?? "size-5 shrink-0 text-accent-text"
  return known.has(props.name) ? (
    <DynamicIcon
      name={props.name as IconName}
      className={className}
      aria-hidden
      fallback={() => <AppWindow className={className} aria-hidden />}
    />
  ) : (
    <AppWindow className={className} aria-hidden />
  )
}

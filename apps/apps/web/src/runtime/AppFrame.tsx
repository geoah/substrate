import { useMediaQuery } from "@substrate/react"
import type { ReactNode } from "react"
import {
  ThemeScopeContext,
  libraryMetaOf,
  useLibrary,
  type LibraryId,
} from "./libraries"

// How wide each library's programs are drawn, and whether the surface pads
// them: an app reads as one column, wide enough for a list beside nothing
// and narrow enough to read like a phone's screen, and a dashboard wants
// the width for cards side by side and pads itself.
const SHAPE: Readonly<Record<LibraryId, { width: string; pad: string }>> = {
  "openui-intelligent": { width: "max-w-[820px]", pad: "p-4 sm:p-6" },
  "openui-dashboard": { width: "max-w-[1440px]", pad: "overflow-hidden" },
}

/** Where a built app is drawn, on the app's page and in the gallery alike:
 * one column, on the surface OpenUI's components are toned for (their
 * tinted fills are washes over this colour, and vanish on the page's
 * grey). The surface is painted inside the library's own theme, which
 * sets its colours on an element of its own and nowhere outside it. What
 * the app says about the program, not the program's own, goes above and
 * below the surface. */
export function AppFrame(props: {
  children: ReactNode
  /** The library the program is written in, as the app's record names
   * it. */
  library?: string
  above?: ReactNode
  below?: ReactNode
}) {
  const { id } = libraryMetaOf(props.library)
  const loaded = useLibrary(props.library)
  const shape = SHAPE[id]
  const mode = useMediaQuery("(prefers-color-scheme: dark)") ? "dark" : "light"
  const surface = (
    <div className={`app-surface rounded-[20px] ${shape.pad}`}>
      {props.children}
    </div>
  )
  return (
    <div
      className={`mx-auto w-full ${shape.width} space-y-4 px-4`}
      data-app-frame=""
    >
      {props.above}
      {loaded ? (
        <ThemeScopeContext.Provider value={loaded.id}>
          <loaded.Theme mode={mode}>{surface}</loaded.Theme>
        </ThemeScopeContext.Provider>
      ) : (
        surface
      )}
      {props.below}
    </div>
  )
}

import own from "../../package.json"
import { COMPONENTS_VERSION } from "./components/version"

/** What an app record's `library` holds: which component library its
 * program is written in. The two share component names that mean different
 * things (`Card`, `Table`, `Row`), so a program is in one of them, never a
 * mix. Each is one of OpenUI's libraries with Substrate Apps' own
 * components added: an app reads and writes records, a dashboard only
 * reads them. */
export type LibraryId = "openui-intelligent" | "openui-dashboard"

export const LIBRARY_IDS: readonly LibraryId[] = [
  "openui-intelligent",
  "openui-dashboard",
]

/** Light metadata for one component library, kept separate from the OpenUI
 * runtime packages so screens and setup checks can read versions, labels and
 * root names without pulling in component bundles eagerly. */
export interface LibraryMeta {
  readonly id: LibraryId
  /** What an app record's `libraryVersion` holds. A program's arguments
   * are positional, so a version that reorders a component's props changes
   * what a stored program means: every package behind it is pinned exactly
   * in package.json, a test holds the pins to what is installed, and the
   * version of Substrate Apps' own components is its last part. */
  readonly version: string
  /** What the owner reads: App, Dashboard. */
  readonly label: string
  /** One line on what it is for, for the owner and for the chooser. */
  readonly blurb: string
  /** Its root component, which a program's `root` statement calls. */
  readonly root: string
}

const pin = (name: keyof typeof own.dependencies): string =>
  own.dependencies[name]

const OWN = `apps.${COMPONENTS_VERSION}`

export const LIBRARY_META: Readonly<Record<LibraryId, LibraryMeta>> = {
  "openui-intelligent": {
    id: "openui-intelligent",
    version: `${pin("@openuidev/intelligent-ui-library")}+${OWN}`,
    label: "App",
    blurb:
      "Screens over records: lists and walls of pictures, details, forms, filters and counts. Also a page that keeps nothing, such as a calculator or a quiz.",
    root: "Col",
  },
  "openui-dashboard": {
    id: "openui-dashboard",
    version: `${pin("@openuidev/dashboard-library")}+functions.${pin("@openuidev/intelligent-ui-library")}+${OWN}`,
    label: "Dashboard",
    blurb:
      "Numbers, trends and breakdowns of records, with filters. It shows data and changes none.",
    root: "Dashboard",
  },
}

/** The library apps are built in unless something says a dashboard. */
export const DEFAULT_LIBRARY: LibraryId = "openui-intelligent"

/** Whether a record's `library` is one this build draws. An app saved by
 * an earlier build may name one that is gone (`openui`, OpenUI's default
 * library): its program cannot be drawn, and is built again. */
export function isLibraryId(id: string | null | undefined): id is LibraryId {
  // Its own names alone: "constructor" is in every object.
  return !!id && Object.hasOwn(LIBRARY_META, id)
}

/** Light metadata for the library an app record names; defaults to the app
 * library for a record that names none or one this build does not draw. */
export function libraryMetaOf(id: string | null | undefined): LibraryMeta {
  return LIBRARY_META[isLibraryId(id) ? id : DEFAULT_LIBRARY]
}

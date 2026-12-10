import * as intelligent from "@openuidev/intelligent-ui-library"
import type { ReactNode } from "react"
import {
  Chips,
  Dialog,
  Empty,
  Facts,
  Image,
  Island,
  Notice,
  Popover,
  Progress,
  Rating,
  RecordItem,
  Records,
  Tab,
  Tabs,
  Tags,
} from "./components"
import type { AppLibrary } from "./libraries"
import { extendLibrary, mergePromptOptions } from "./libraryHelpers"
import { LIBRARY_META } from "./libraryMeta"
import { INTELLIGENT_DARK_THEME, INTELLIGENT_LIGHT_THEME } from "./theme"

// The app library: OpenUI's page library (layout, text, inputs, a grid, a
// tile anything can sit in, charts and drawings) and what an app over
// records needs beside it. Two of OpenUI's components are left out, for
// reaching the network: a sandboxed page that may load scripts from CDNs,
// and a video embedded from its host. Its Image is replaced by one that
// asks the owner's substrate for the picture, and its Popover by one whose
// trigger is named for what it opens. An app in the owner's substrate asks
// no third party for anything.
const apps = extendLibrary(intelligent.library, {
  components: {
    remove: ["HtmlView", "YouTube"],
    override: [Image, Popover],
    add: [
      Tabs,
      Tab,
      Dialog,
      Records,
      RecordItem,
      Chips,
      Island,
      Rating,
      Tags,
      Progress,
      Facts,
      Notice,
      Empty,
    ],
  },
})

/** A program in a library that calls the assistant, which a stored app
 * does not have. */
function callsAssistant(example: string): boolean {
  return example.includes("@ToAssistant")
}

// The page library's rules an app builder is not given, by how each
// begins. They are written for a model answering a question with a page:
// when to hand over to an assistant a stored app does not have, a
// component left out of the app library (HtmlView), drawings that explain
// how a thing works, pictures from a conversation, and what to do with an
// earlier answer. And three that Substrate Apps' own rules and worked
// example say in their own way: how an answer is composed, a picture
// beside text, and what to do about a detail the request left out. A
// builder's prompt is capped, and each costs it.
const NOT_FOR_APPS = [
  "Compose the answer like a page",
  "A photo beside text is a media row",
  "When the request leaves out a detail",
  "Use @ToAssistant only",
  "Pick the medium that shows the idea",
  "Draw with Svg whenever",
  "Use Image only with a URL",
  "To change a page from an earlier answer",
  "Answer a plain knowledge or safety question",
  // Covered beside APP_RULES' date-comparison and @Today() rules below.
  "Dates relative to now",
]

function IntelligentTheme(props: {
  mode: "light" | "dark"
  children: ReactNode
}) {
  return (
    <intelligent.ThemeProvider
      mode={props.mode}
      lightTheme={INTELLIGENT_LIGHT_THEME}
      darkTheme={INTELLIGENT_DARK_THEME}
    >
      {props.children}
    </intelligent.ThemeProvider>
  )
}

export function createIntelligentLibrary(): AppLibrary {
  return {
    ...LIBRARY_META["openui-intelligent"],
    library: apps,
    prompt: (extra = {}) =>
      apps.prompt(
        mergePromptOptions(
          {
            ...intelligent.promptOptions,
            additionalRules: (intelligent.additionalRules ?? []).filter(
              (rule) => !NOT_FOR_APPS.some((start) => rule.startsWith(start))
            ),
            // Its examples that fit: not the ones that call the assistant,
            // and not its guide with drawings, which is four and a half
            // kilobytes of a prompt that is capped at 64.
            examples: (intelligent.examples ?? []).filter(
              (e) => !callsAssistant(e) && !e.includes("Svg(")
            ),
          },
          extra
        )
      ),
    Theme: IntelligentTheme,
  }
}

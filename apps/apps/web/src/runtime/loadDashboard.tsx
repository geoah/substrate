import * as dashboard from "@openuidev/dashboard-library"
import * as intelligent from "@openuidev/intelligent-ui-library"
import type { ReactNode } from "react"
import { Image } from "./components/Image"
import { Notice } from "./components/Notice"
import { RecordItem, Records } from "./components/Records"
import type { AppLibrary } from "./libraries"
import { extendLibrary, mergePromptOptions } from "./libraryHelpers"
import { LIBRARY_META } from "./libraryMeta"
import { DASHBOARD_DARK_THEME, DASHBOARD_LIGHT_THEME } from "./theme"

// Extra functions from OpenUI's page library: the clock and
// calendar (@Today, @AddDays, @DaysBetween), grouping rows (@GroupBy,
// @Bucket, @Between) and text (@Format, @Plural). A library takes
// functions beside its components, so the dashboard library is extended
// with the ones a dashboard has a use for, less any whose name one of its
// components holds. Each one costs the builder's prompt its description,
// and a builder's prompt is capped.
const DASHBOARD_FUNCTIONS = [
  "Today",
  "FormatDate",
  "AddDays",
  "DaysBetween",
  "StartOf",
  "GroupBy",
  "Between",
  "Bucket",
  "Format",
  "Plural",
  "Default",
  "Join",
  "Top",
  "Cumulative",
  "MovingAvg",
  "Change",
  "Duration",
  "Percent",
  "Includes",
  "Find",
  "Take",
  "Unique",
]

// The dashboard library: OpenUI's own, whose cards hold only what the
// library lists. A list of records and a notice join what a card holds,
// and an image is what a record in such a list leads with. Then the
// functions.
const dashboards = extendLibrary(
  extendLibrary(dashboard.library, {
    components: {
      add: [
        { component: Records, slots: ["Card.content"] },
        RecordItem,
        Image,
        { component: Notice, slots: ["Card.content"] },
      ],
    },
  }),
  {
    functions: {
      add: Object.values(intelligent.library.functions).filter(
        (f) =>
          DASHBOARD_FUNCTIONS.includes(f.name) &&
          !(f.name in dashboard.library.components)
      ),
    },
  }
)

// Dashboard-library rules written for SQL/static-data hosts or redundant with
// Substrate Apps' own record-reading rules. Filtering them keeps the prompt
// under the 64 KiB agent limit cleanly.
const NOT_FOR_DASHBOARDS = [
  "A date filter's $variable holds",
  "Without a data tool,",
  "Previous values are the same measure",
  "With a data tool,",
  "Add a filter only when",
  "Write the statements in this order:",
]

function DashboardTheme(props: {
  mode: "light" | "dark"
  children: ReactNode
}) {
  return (
    <dashboard.ThemeProvider
      mode={props.mode}
      lightTheme={DASHBOARD_LIGHT_THEME}
      darkTheme={DASHBOARD_DARK_THEME}
    >
      {props.children}
    </dashboard.ThemeProvider>
  )
}

export function createDashboardLibrary(): AppLibrary {
  return {
    ...LIBRARY_META["openui-dashboard"],
    library: dashboards,
    prompt: (extra = {}) =>
      dashboards.prompt(
        mergePromptOptions(
          {
            ...dashboard.promptOptions,
            additionalRules: (dashboard.additionalRules ?? []).filter(
              (rule) =>
                !NOT_FOR_DASHBOARDS.some((start) => rule.startsWith(start))
            ),
            // Upstream examples use run_sql or hardcoded static numbers; the
            // builder learns from Substrate Apps' live READING_DASHBOARD example.
            examples: [],
          },
          extra
        )
      ),
    Theme: DashboardTheme,
  }
}

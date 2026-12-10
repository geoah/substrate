import type { ThemeProviderProps as DashboardThemeProviderProps } from "@openuidev/dashboard-library"
import type { Theme as IntelligentTheme } from "@openuidev/intelligent-ui-library"

type DashboardTheme = NonNullable<DashboardThemeProviderProps["lightTheme"]>

/** Substrate Apps' purple accent (`#6E56CF` light / `#A594F9` dark from
 * app.json) mapped onto OpenUI's Intelligent UI and react-components tokens.
 * Note that `textAccentPrimary` in `@openuidev/react-components` is contrast
 * ink drawn on top of `interactiveAccentDefault`, while `textBrand` is
 * brand-coloured text on neutral surfaces. */
export const INTELLIGENT_LIGHT_THEME: IntelligentTheme = {
  textBrand: "#6E56CF",
  interactiveAccentDefault: "#6E56CF",
  interactiveAccentHover: "#5E47BF",
  interactiveAccentPressed: "#523DB0",
  interactiveAccentDisabled: "rgba(110, 86, 207, 0.4)",
  textAccentPrimary: "#FFFFFF",
  textAccentSecondary: "rgba(255, 255, 255, 0.86)",
  textAccentTertiary: "rgba(255, 255, 255, 0.72)",
  borderAccent: "rgba(110, 86, 207, 0.22)",
  borderAccentEmphasis: "#6E56CF",
  intelligentFocus: "#6E56CF",
  intelligentChart1: "#6E56CF",
  intelligentPurple: "#6E56CF",
  intelligentPurpleSoft: "rgba(110, 86, 207, 0.12)",
}

export const INTELLIGENT_DARK_THEME: IntelligentTheme = {
  textBrand: "#A594F9",
  interactiveAccentDefault: "#A594F9",
  interactiveAccentHover: "#B6A8FA",
  interactiveAccentPressed: "#927DF6",
  interactiveAccentDisabled: "rgba(165, 148, 249, 0.4)",
  textAccentPrimary: "#14121F",
  textAccentSecondary: "rgba(20, 18, 31, 0.8)",
  textAccentTertiary: "rgba(20, 18, 31, 0.62)",
  borderAccent: "rgba(165, 148, 249, 0.28)",
  borderAccentEmphasis: "#A594F9",
  intelligentFocus: "#A594F9",
  intelligentChart1: "#A594F9",
  intelligentPurple: "#A594F9",
  intelligentPurpleSoft: "rgba(165, 148, 249, 0.16)",
}

/** Substrate Apps' purple accent for OpenUI's dashboard components. */
export const DASHBOARD_LIGHT_THEME: DashboardTheme = {
  accent: "#6E56CF",
  accentInk: "#FFFFFF",
  series1: "#6E56CF",
}

export const DASHBOARD_DARK_THEME: DashboardTheme = {
  accent: "#A594F9",
  accentInk: "#14121F",
  series1: "#A594F9",
}

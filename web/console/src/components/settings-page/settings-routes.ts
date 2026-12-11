/** Canonical Settings route descriptors shared between the expandable
 * sidebar section list and the inline Settings sub-navigation strip. */

export type SettingsPath =
  | "/settings"
  | "/settings/sessions"
  | "/settings/apps"
  | "/settings/assistants"
  | "/settings/developer"

export interface SettingsNavItem {
  to: SettingsPath
  label: string
  exact?: boolean
}

export const SETTINGS_NAV_ITEMS: readonly SettingsNavItem[] = [
  { to: "/settings", label: "General", exact: true },
  { to: "/settings/sessions", label: "Sessions" },
  { to: "/settings/apps", label: "Apps" },
  { to: "/settings/assistants", label: "AI assistants" },
  { to: "/settings/developer", label: "Developer" },
]

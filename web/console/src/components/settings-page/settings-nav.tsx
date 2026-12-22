/** Inline Settings section strip on desktop and mobile. */

import { Link } from "@tanstack/react-router"

import { cn } from "@/lib/utils"

import { SETTINGS_NAV_ITEMS, type SettingsPath } from "./settings-routes"

export function SettingsSubNav({ active }: { active: SettingsPath }) {
  return (
    <nav
      aria-label="Settings sections"
      className="mt-4 flex gap-5 overflow-x-auto shadow-[inset_0_-1px_0_var(--border)]"
    >
      {SETTINGS_NAV_ITEMS.map((item) => {
        const current = item.to === active
        return (
          <Link
            key={item.to}
            to={item.to}
            activeOptions={{ exact: item.to === "/settings" }}
            aria-current={current ? "page" : undefined}
            className={cn(
              "shrink-0 border-b-2 border-transparent pb-2 text-[13px] whitespace-nowrap text-muted-foreground no-underline outline-none hover:text-foreground focus-visible:text-foreground",
              current && "border-foreground font-medium text-foreground"
            )}
          >
            {item.label}
          </Link>
        )
      })}
    </nav>
  )
}

import * as React from "react"

import { cn } from "@/lib/utils"

const toolbarToggleClasses =
  "inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-border-strong bg-background px-2.5 text-[12.5px] text-muted-foreground outline-none transition-colors hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring/50 disabled:pointer-events-none disabled:opacity-50 aria-pressed:border-transparent aria-pressed:bg-primary-soft aria-pressed:text-primary-text [@media(pointer:coarse)]:min-h-10 [@media(pointer:coarse)]:px-3"

export function ToolbarToggle({
  active,
  className,
  type = "button",
  "aria-pressed": ariaPressed,
  ...props
}: React.ComponentProps<"button"> & { active?: boolean }) {
  return (
    <button
      type={type}
      data-slot="toolbar-toggle"
      aria-pressed={ariaPressed ?? active}
      className={cn(toolbarToggleClasses, className)}
      {...props}
    />
  )
}

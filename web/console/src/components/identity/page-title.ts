import { cn } from "@/lib/utils"

/** The title's type, for a heading a page draws itself (an input that edits
 * the title in place) so it reads the same as the one `PageHeader` draws. */
export function pageTitleClass(
  size: "page" | "record" = "page",
  singleLine = false
): string {
  return cn(
    singleLine ? "truncate" : "text-balance [overflow-wrap:break-word]",
    size === "page"
      ? "text-[24px] leading-tight font-[650] tracking-[-0.02em] sm:text-[26px]"
      : "text-[24px] leading-[1.2] font-bold tracking-[-0.025em] sm:text-[32px] sm:leading-[1.15]"
  )
}

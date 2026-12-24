/** A hidden value that can have many lines, as a key or a certificate has. A
 * password field would join them. */

import type { ComponentProps } from "react"

import { Textarea } from "@/components/ui/textarea"
import { cn } from "@/lib/utils"

export function SecretTextarea({
  className,
  ...props
}: ComponentProps<typeof Textarea>) {
  return (
    <Textarea
      autoComplete="off"
      autoCapitalize="none"
      autoCorrect="off"
      spellCheck={false}
      {...props}
      className={cn(
        "max-h-48 font-mono text-base break-all [-webkit-text-security:disc] placeholder:font-sans placeholder:[-webkit-text-security:none] md:text-sm",
        className
      )}
    />
  )
}

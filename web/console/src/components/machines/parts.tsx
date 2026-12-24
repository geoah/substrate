/** What the forms and pages of machines, repositories and environments
 * share: a command to copy, a choice drawn as rows, and the folded rest of a
 * form. */

import { useId, useState, type ReactNode } from "react"
import { CheckIcon, ChevronRightIcon, CopyIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible"
import { cn } from "@/lib/utils"

/** A command or a key that the reader takes somewhere else. */
export function CopyBox({ value, what }: { value: string; what: string }) {
  const [copied, setCopied] = useState("")
  const done = copied === value
  return (
    <div className="rounded-lg border bg-panel">
      <pre className="px-3 py-2.5 font-mono text-[12.5px] leading-relaxed break-all whitespace-pre-wrap">
        {value}
      </pre>
      <div className="flex justify-end border-t px-2 py-1.5">
        <Button
          type="button"
          size="sm"
          variant="ghost"
          onClick={() =>
            void navigator.clipboard?.writeText(value).then(
              () => setCopied(value),
              () => {}
            )
          }
        >
          {done ? <CheckIcon /> : <CopyIcon />}
          {done ? "Copied" : `Copy ${what}`}
        </Button>
      </div>
    </div>
  )
}

export interface RowChoice<T extends string> {
  value: T
  label: string
  /** One sentence under the label. */
  help?: ReactNode
  disabled?: boolean
}

/** One of a few, each with a sentence that says what it means. */
export function RowChoices<T extends string>({
  legend,
  options,
  value,
  onChange,
}: {
  legend: string
  options: readonly RowChoice<T>[]
  value: T | ""
  onChange: (value: T) => void
}) {
  const name = useId()
  return (
    <fieldset className="min-w-0">
      <legend className="mb-1.5 text-sm font-medium">{legend}</legend>
      <div className="divide-y divide-border overflow-hidden rounded-surface border bg-background">
        {options.map((option) => (
          <label
            key={option.value}
            className={cn(
              "flex items-start gap-3 px-3.5 py-3 text-sm",
              option.disabled ? "opacity-60" : "cursor-pointer hover:bg-hover"
            )}
          >
            <input
              type="radio"
              className="mt-0.5 size-4 shrink-0"
              name={name}
              value={option.value}
              checked={value === option.value}
              disabled={option.disabled}
              onChange={() => onChange(option.value)}
            />
            <span className="min-w-0 [overflow-wrap:anywhere]">
              <span className="font-medium">{option.label}</span>
              {option.help && (
                <span className="mt-0.5 block text-[13px] text-muted-foreground">
                  {option.help}
                </span>
              )}
            </span>
          </label>
        ))}
      </div>
    </fieldset>
  )
}

/** The part of a form that most people never open. Its fields stay in the
 * form while it is folded. */
export function MoreOptions({
  label = "More settings",
  open = false,
  onOpen,
  children,
}: {
  label?: string
  open?: boolean
  onOpen?: () => void
  children: ReactNode
}) {
  return (
    <Collapsible
      defaultOpen={open}
      onOpenChange={(next) => next && onOpen?.()}
      className="group/more border-t pt-3"
    >
      <CollapsibleTrigger className="inline-flex min-h-8 cursor-pointer items-center gap-1 text-sm font-medium">
        <ChevronRightIcon className="size-4 group-data-open/more:rotate-90" />
        {label}
      </CollapsibleTrigger>
      <CollapsibleContent keepMounted className="space-y-5 pt-3">
        {children}
      </CollapsibleContent>
    </Collapsible>
  )
}

/** A field's name above it and one quiet sentence under it. */
export function FormField({
  label,
  help,
  htmlFor,
  children,
}: {
  label: string
  help?: ReactNode
  htmlFor: string
  children: ReactNode
}) {
  return (
    <div className="min-w-0 space-y-1.5">
      <label htmlFor={htmlFor} className="block text-sm font-medium">
        {label}
      </label>
      {children}
      {help && (
        <p id={`${htmlFor}-help`} className="text-[13px] text-muted-foreground">
          {help}
        </p>
      )}
    </div>
  )
}

/** One setting that is on or off, with a sentence that says what it does. */
export function CheckRow({
  checked,
  onChange,
  label,
  help,
  disabled,
}: {
  checked: boolean
  onChange: (checked: boolean) => void
  label: string
  help: string
  disabled?: boolean
}) {
  return (
    <label className="flex cursor-pointer items-start gap-3 text-sm">
      <input
        type="checkbox"
        className="mt-0.5 size-4 shrink-0"
        checked={checked}
        disabled={disabled}
        onChange={(event) => onChange(event.target.checked)}
      />
      <span className="min-w-0">
        <span className="font-medium">{label}</span>
        <span className="mt-0.5 block text-[13px] text-muted-foreground">
          {help}
        </span>
      </span>
    </label>
  )
}

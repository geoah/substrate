/** What the Scheduled list shows, and in which order: the ones still to come,
 * the ended ones or all of them, words to find, and a menu each to narrow,
 * group and sort. */

import type { ReactNode } from "react"
import {
  ArrowDownUpIcon,
  ChevronDownIcon,
  ListFilterIcon,
  Rows3Icon,
  type LucideIcon,
} from "lucide-react"

import { SectionFilter } from "@/components/providers/section-filter"
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Segmented } from "@/components/ui/segmented"
import { ToolbarToggle } from "@/components/ui/toolbar-toggle"
import { agentName } from "@/lib/agent-chat"
import { lowerFirst } from "@/lib/kind-names"
import { packageName } from "@/lib/package-jobs"
import {
  filtersOn,
  NO_FILTERS,
  type Group,
  type Repeats,
  type ScheduledView,
  type Show,
  type Sort,
  type Source,
} from "@/lib/scheduled"

type Options<T extends string> = { value: T; label: string }[]

const SHOW_OPTIONS: Options<Show> = [
  { value: "active", label: "Active" },
  { value: "ended", label: "Ended" },
  { value: "all", label: "All" },
]
const SOURCE_OPTIONS: Options<Source> = [
  { value: "any", label: "Agents and packages" },
  { value: "agents", label: "Agents" },
  { value: "packages", label: "Packages" },
]
const REPEAT_OPTIONS: Options<Repeats> = [
  { value: "any", label: "Any" },
  { value: "repeating", label: "Repeating" },
  { value: "once", label: "Once" },
]
const groupOptions = (withPackages: boolean): Options<Group> => [
  { value: "chat", label: "Chat" },
  { value: "agent", label: withPackages ? "Agent or package" : "Agent" },
  { value: "none", label: "No grouping" },
]
const sortOptions = (show: Show): Options<Sort> => [
  { value: "next", label: show === "ended" ? "Last ended" : "Next run" },
  { value: "last", label: "Last run" },
  { value: "newest", label: "Newest" },
  { value: "name", label: "Name" },
]

/** The menu's rows are a finger high where a finger points. */
const ITEM = "[@media(pointer:coarse)]:min-h-10"

export function ScheduledToolbar({
  view,
  agents,
  packages,
  onChange,
}: {
  view: ScheduledView
  /** The agents whose schedules the list holds. */
  agents: string[]
  /** The packages whose jobs the list holds, none where it holds no job. */
  packages: string[]
  onChange: (next: Partial<ScheduledView>) => void
}) {
  const on = filtersOn(view)
  const sorts = sortOptions(view.show)
  const sorted = sorts.find((option) => option.value === view.sort) ?? sorts[0]
  return (
    <div className="mt-5 flex flex-wrap items-center gap-2">
      <Segmented
        label="Which ones"
        value={view.show}
        options={SHOW_OPTIONS}
        onChange={(show) => onChange({ show })}
      />
      <SectionFilter
        value={view.q}
        onChange={(q) => onChange({ q })}
        placeholder="Find"
        label="Find in the list"
        className="mb-0 min-w-32 flex-1 sm:order-last sm:ml-auto sm:max-w-56 [@media(pointer:coarse)]:[&_input]:h-10"
      />
      <div className="flex flex-wrap items-center gap-2 max-sm:w-full">
        <ToolbarMenu
          icon={ListFilterIcon}
          active={on > 0}
          words={
            on > 0 ? (
              <>
                Filter
                <span className="sr-only">, on:</span>{" "}
                <span className="tabular-nums">{on}</span>
              </>
            ) : (
              "Filter"
            )
          }
        >
          {(packages.length > 0 || view.from !== "any") && (
            <>
              <Choices
                label="From"
                value={view.from}
                options={SOURCE_OPTIONS}
                // Whose it is belongs to the one side it was chosen from.
                onChange={(from) => onChange({ from, agent: "", package: "" })}
              />
              <DropdownMenuSeparator />
            </>
          )}
          {view.from === "packages" ? (
            <Choices
              label="Package"
              value={view.package}
              options={[
                { value: "", label: "Any package" },
                ...packages.map((id) => ({
                  value: id,
                  label: packageName(id),
                })),
              ]}
              onChange={(id) => onChange({ package: id })}
            />
          ) : (
            <Choices
              label="Scheduled by"
              value={view.agent}
              options={[
                { value: "", label: "Any agent" },
                ...agents.map((id) => ({ value: id, label: agentName(id) })),
              ]}
              onChange={(agent) => onChange({ agent })}
            />
          )}
          <DropdownMenuSeparator />
          <Choices
            label="How often"
            value={view.repeats}
            options={REPEAT_OPTIONS}
            onChange={(repeats) => onChange({ repeats })}
          />
          <DropdownMenuSeparator />
          <DropdownMenuCheckboxItem
            className={ITEM}
            checked={view.trouble}
            onCheckedChange={(trouble) => onChange({ trouble })}
          >
            Only with trouble
          </DropdownMenuCheckboxItem>
          {on > 0 && (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                className={ITEM}
                onClick={() => onChange(NO_FILTERS)}
              >
                Clear filters
              </DropdownMenuItem>
            </>
          )}
        </ToolbarMenu>
        <ToolbarMenu
          icon={Rows3Icon}
          active={view.group !== "none"}
          words={view.group === "none" ? "Group" : `By ${view.group}`}
        >
          <Choices
            label="Group by"
            closes
            value={view.group}
            options={groupOptions(packages.length > 0)}
            onChange={(group) => onChange({ group })}
          />
        </ToolbarMenu>
        <ToolbarMenu
          icon={ArrowDownUpIcon}
          words={
            <>
              <span className="max-sm:sr-only">Sorted by</span>{" "}
              {lowerFirst(sorted.label)}
            </>
          }
        >
          <Choices
            label="Sort by"
            closes
            value={sorted.value}
            options={sorts}
            onChange={(sort) => onChange({ sort })}
          />
        </ToolbarMenu>
      </div>
    </div>
  )
}

function ToolbarMenu({
  icon: Icon,
  words,
  active,
  children,
}: {
  icon: LucideIcon
  words: ReactNode
  /** The menu changes what the list would show by itself. */
  active?: boolean
  children: ReactNode
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<ToolbarToggle active={active} />}>
        <Icon aria-hidden className="size-3.5" />
        <span className="first-letter:uppercase">{words}</span>
        <ChevronDownIcon aria-hidden className="size-3 opacity-70" />
      </DropdownMenuTrigger>
      <DropdownMenuContent className="w-auto min-w-52">
        {children}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function Choices<T extends string>({
  label,
  value,
  options,
  closes = false,
  onChange,
}: {
  label: string
  value: T
  options: Options<T>
  /** The menu holds this one choice, so making it is the end of it. */
  closes?: boolean
  onChange: (value: T) => void
}) {
  return (
    <DropdownMenuGroup>
      <DropdownMenuLabel>{label}</DropdownMenuLabel>
      <DropdownMenuRadioGroup
        value={value}
        onValueChange={(next) => onChange(next as T)}
      >
        {options.map((option) => (
          <DropdownMenuRadioItem
            key={option.value}
            value={option.value}
            closeOnClick={closes}
            className={ITEM}
          >
            {option.label}
          </DropdownMenuRadioItem>
        ))}
      </DropdownMenuRadioGroup>
    </DropdownMenuGroup>
  )
}

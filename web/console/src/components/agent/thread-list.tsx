/** The chats column: a clean header with a single New chat button, optional
 * agent filter dropdown when multiple primary agents exist, search, and
 * scannable two-line chat rows. Secondary/automated agents and automated
 * background runs stay tucked behind the ⋯ options menu. */

import { useMemo, useState } from "react"
import { Link } from "@tanstack/react-router"
import {
  ActivityIcon,
  ArchiveIcon,
  ArchiveRestoreIcon,
  ArrowLeftIcon,
  BotIcon,
  CheckIcon,
  ChevronDownIcon,
  EllipsisIcon,
  MailIcon,
  MailOpenIcon,
  MoreHorizontalIcon,
  PanelLeftCloseIcon,
  PinIcon,
  PinOffIcon,
  PlusIcon,
  SearchIcon,
  SquarePenIcon,
  XIcon,
} from "lucide-react"

import { AgentMark } from "@/components/agent/agent-mark"
import { AgentRef } from "@/components/agent/agent-ref"
import { Pill, type PillTone } from "@/components/identity/pill"
import { PurposeTag } from "@/components/identity/purpose-tag"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Skeleton } from "@/components/ui/skeleton"
import {
  agentListing,
  agentName,
  agentPurpose,
  groupByDay,
  sinceWords,
  threadActiveAt,
  type ChatRow,
} from "@/lib/agent-chat"
import type { SubstrateRecord } from "@/lib/api/types"
import {
  pausedLimit,
  unfinishedTone,
  type UnfinishedTurn,
} from "@/lib/agent-runs"
import { chatSections, threadWaiting } from "@/lib/thread-marks"
import { cn } from "@/lib/utils"
import { CHAT_PAGE, visibleChats } from "./visible-chats"

const AGENT_ROW =
  "flex h-9 w-full min-w-0 cursor-pointer items-center gap-2 rounded-lg px-2.5 text-left text-[13px] text-foreground no-underline transition-colors hover:bg-hover aria-[current=true]:bg-selection aria-[current=true]:font-medium"
const CHAT_ROW =
  "flex w-full cursor-pointer flex-col gap-0.5 rounded-lg px-2.5 py-2 pr-8 [@media(hover:none)]:pr-9 text-left transition-colors hover:bg-hover aria-[current=true]:bg-selection"
// Shown while the row is pointed at or holds the focus, while its menu is
// open, and always where nothing hovers (a touch screen).
const ROW_ACTION =
  "absolute top-1 right-1 inline-flex size-7 [@media(hover:none)]:size-8 cursor-pointer items-center justify-center rounded-md border bg-background text-muted-foreground opacity-0 group-focus-within/chat:opacity-100 group-hover/chat:opacity-100 hover:text-foreground focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-none aria-expanded:opacity-100 [@media(hover:none)]:opacity-100"
const DAY = "px-1.5 pt-2.5 pb-1 text-[11.5px] font-medium text-faint"

/** Which part of the chats the column shows. */
export type ChatsView = "chats" | "archived" | "automated"

const UNFINISHED_PILLS = {
  bad: { tone: "bad", words: "Failed" },
  warn: { tone: "warn", words: "Didn’t finish" },
  quiet: { tone: "neutral", words: "Stopped" },
} as const satisfies Record<
  UnfinishedTurn["tone"],
  { tone: PillTone; words: string }
>
const PAUSED_PILL = { tone: "warn", words: "Paused" } as const

/** The mark of a chat whose last turn didn't finish, or that waits at a
 * spend limit to go on, so it is found from the list; the chat itself says
 * why. */
function UnfinishedPill({ thread }: { thread: SubstrateRecord }) {
  const tone = unfinishedTone(thread)
  const pill = pausedLimit(thread)
    ? PAUSED_PILL
    : tone && UNFINISHED_PILLS[tone]
  if (!pill) return null
  return (
    <Pill tone={pill.tone} className="shrink-0">
      {pill.words}
    </Pill>
  )
}

/** No chat is pinned or archived where the page says nothing of either. */
const NONE: ReadonlySet<string> = new Set()

function Count({ n }: { n: number }) {
  if (!n) return null
  return (
    <span className="ml-auto shrink-0 text-[11.5px] font-normal text-faint tabular-nums">
      {n}
    </span>
  )
}

export function ThreadList({
  rows,
  loading,
  error,
  agents,
  selected,
  agent,
  onAgent,
  onSelect,
  onNewChat,
  onAddAgents,
  onCreateAgent,
  unread,
  onMarkUnread,
  onMarkRead,
  pinned = NONE,
  archived = NONE,
  onPin,
  onArchive,
  view = "chats",
  onView,
  archivedLoading = false,
  onArchivedNewer,
  onArchivedOlder,
  automatedLoading = false,
  onAutomatedNewer,
  onAutomatedOlder,
  onCollapse,
  inSheet = false,
}: {
  rows: ChatRow[]
  loading: boolean
  error?: string
  agents: SubstrateRecord[]
  /** The thread being read; empty for a new chat. */
  selected: string
  /** The agent the chats are narrowed to; empty for every agent's. */
  agent: string
  /** Narrows the chats to one agent, or to every agent's with "". */
  onAgent: (agent: string) => void
  onSelect: (thread: string) => void
  /** Starts a new chat, with one agent or with the current one. */
  onNewChat: (agent?: string) => void
  /** Offers the shipped samples that bring agents. */
  onAddAgents?: () => void
  /** Opens the dialog to author a new custom local agent. */
  onCreateAgent?: () => void
  /** The chats the person has not read through. */
  unread?: ReadonlySet<string>
  /** Marks a chat unread, or read; absent where the server keeps no marks,
   * and the rows then offer neither. */
  onMarkUnread?: (thread: string) => void
  onMarkRead?: (thread: string) => void
  /** The chats the person pinned, and the ones they archived. */
  pinned?: ReadonlySet<string>
  archived?: ReadonlySet<string>
  /** Pins or unpins a chat, archives or unarchives one; absent where the
   * server keeps neither, and the rows and the Archived view are not
   * offered. */
  onPin?: (thread: string, on: boolean) => void
  onArchive?: (thread: string, on: boolean) => void
  /** The chats, the archived ones, or automated background runs. */
  view?: ChatsView
  onView?: (view: ChatsView) => void
  /** The archived chats are still being read. */
  archivedLoading?: boolean
  /** The Archived view shows one page of the archived chats, most recently
   * active first: these turn it, and each is absent where there is no such
   * page. */
  onArchivedNewer?: () => void
  onArchivedOlder?: () => void
  /** Automated runs are still being read. */
  automatedLoading?: boolean
  onAutomatedNewer?: () => void
  onAutomatedOlder?: () => void
  /** Hides the docked desktop Chats rail. */
  onCollapse?: () => void
  /** Renders inside a mobile/tablet slide-over Sheet whose close button sits top-right. */
  inSheet?: boolean
}) {
  const [query, setQuery] = useState("")
  const [limit, setLimit] = useState(CHAT_PAGE)
  const [agentsOpen, setAgentsOpen] = useState(false)
  const [agentQuery, setAgentQuery] = useState("")
  // A new narrowing, view, or search starts from the most recent page again.
  const [scope, setScope] = useState({ agent, query, view })
  if (scope.agent !== agent || scope.query !== query || scope.view !== view) {
    setScope({ agent, query, view })
    setLimit(CHAT_PAGE)
  }

  // The Archived view is there only where a chat can be archived.
  const showArchived = view === "archived" && Boolean(onArchive)
  const showAutomated = view === "automated"
  const sections = useMemo(
    () => chatSections(rows, { pinned, archived }),
    [rows, pinned, archived]
  )
  // An automated run the person archived goes to Archived, not here.
  const automated = useMemo(
    () => (showAutomated ? rows.filter((r) => !archived.has(r.thread.id)) : []),
    [rows, archived, showAutomated]
  )
  // What this view lists: automated runs, archived chats, or pinned + listed.
  const shown = useMemo(
    () =>
      showAutomated
        ? automated
        : showArchived
          ? sections.archived
          : [...sections.pinned, ...sections.listed],
    [automated, sections, showArchived, showAutomated]
  )
  const primaryAgents = useMemo(() => agentListing(agents, "").listed, [agents])
  const primaryIds = useMemo(
    () => new Set(primaryAgents.map((a) => a.id)),
    [primaryAgents]
  )
  const keepIds = useMemo(
    () => (selected ? new Set([selected]) : undefined),
    [selected]
  )
  // Every pinned chat that matches shows, however old and whichever agent it
  // is with: a pin is the person's own choice, so the primary-agent default
  // does not hide it. The page of recent chats is cut from the rest.
  const pins = useMemo(
    () =>
      showArchived || showAutomated
        ? []
        : visibleChats(sections.pinned, {
            agent,
            query,
            limit: sections.pinned.length,
          }).chats,
    [sections, showArchived, showAutomated, agent, query]
  )
  const { chats, matched, more } = useMemo(
    () =>
      visibleChats(
        showAutomated
          ? automated
          : showArchived
            ? sections.archived
            : sections.listed,
        {
          agent,
          query,
          limit,
          ...(showAutomated ? {} : { primaryAgents: primaryIds, keepIds }),
        }
      ),
    [
      automated,
      sections,
      showArchived,
      showAutomated,
      agent,
      query,
      limit,
      primaryIds,
      keepIds,
    ]
  )
  const groups = groupByDay(chats, (r) => threadActiveAt(r.thread))
  const counts = new Map<string, number>()
  let primaryShownCount = 0
  for (const r of shown) {
    if (r.agentId) counts.set(r.agentId, (counts.get(r.agentId) ?? 0) + 1)
    if (
      (r.agentId && primaryIds.has(r.agentId)) ||
      keepIds?.has(r.thread.id) ||
      threadWaiting(r.thread) > 0
    ) {
      primaryShownCount++
    }
  }
  const { listed, more: extra, background } = agentListing(agents, agent)
  const hiddenCount = extra.length + background.length
  const nonPrimaryCount = agents.filter((a) => !primaryIds.has(a.id)).length
  const picked = agent ? agentName(agent) : ""
  const solePrimaryId =
    primaryAgents.length === 1 ? primaryAgents[0].id : undefined
  const showFilterBar =
    !showAutomated && (primaryAgents.length > 1 || Boolean(agent))
  const showOptionsMenu = Boolean(
    onView ||
    onAddAgents ||
    onCreateAgent ||
    hiddenCount > 0 ||
    listed.length > 0
  )

  const agentNeedle = agentQuery.trim().toLowerCase()
  const filterAgents = (items: SubstrateRecord[]) =>
    !agentNeedle
      ? items
      : items.filter((a) => agentName(a.id).toLowerCase().includes(agentNeedle))
  const matchedListed = filterAgents(listed)
  const matchedExtra = filterAgents(extra)
  const matchedBackground = filterAgents(background)

  return (
    <div className="flex h-full min-h-0 flex-1 flex-col overflow-hidden bg-panel/45">
      <div className="flex shrink-0 flex-col gap-2 px-3 pt-3 pb-2">
        <div className={cn("flex items-center gap-1", inSheet && "pr-9")}>
          {(showArchived || showAutomated) && (
            <Button
              size="icon-xs"
              variant="ghost"
              onClick={() => onView?.("chats")}
              aria-label="Back to chats"
              title="Back to chats"
            >
              <ArrowLeftIcon />
            </Button>
          )}
          <h2 className="min-w-0 flex-1 truncate text-[13.5px] font-semibold">
            {showAutomated
              ? picked
                ? `Automated runs · ${picked}`
                : "Automated runs"
              : showArchived
                ? picked
                  ? `Archived chats with ${picked}`
                  : "Archived chats"
                : picked
                  ? `Chats with ${picked}`
                  : "Chats"}
          </h2>
          {view === "chats" && onArchive && onView && (
            <Button
              size="icon-xs"
              variant="ghost"
              className="text-muted-foreground"
              onClick={() => onView("archived")}
              aria-label="Archived"
              title="Archived chats"
            >
              <ArchiveIcon />
            </Button>
          )}
          {view === "chats" && showOptionsMenu && (
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <Button
                    size="icon-xs"
                    variant="ghost"
                    aria-label="Chat options"
                    title="More options"
                    className="text-muted-foreground"
                  />
                }
              >
                <MoreHorizontalIcon />
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" className="min-w-48">
                {onView && (
                  <DropdownMenuItem onClick={() => onView("automated")}>
                    <ActivityIcon /> Automated runs
                  </DropdownMenuItem>
                )}
                {agents.length > 0 && (
                  <DropdownMenuItem
                    onClick={() => {
                      setAgentQuery("")
                      setAgentsOpen(true)
                    }}
                  >
                    <BotIcon />
                    {hiddenCount > 0
                      ? `All agents (${listed.length + hiddenCount})`
                      : "All agents"}
                  </DropdownMenuItem>
                )}
                {(onAddAgents || onCreateAgent) && <DropdownMenuSeparator />}
                {onCreateAgent && (
                  <DropdownMenuItem onClick={onCreateAgent}>
                    <PlusIcon /> New agent
                  </DropdownMenuItem>
                )}
                {onAddAgents && (
                  <DropdownMenuItem onClick={onAddAgents}>
                    <PlusIcon /> Add agents
                  </DropdownMenuItem>
                )}
              </DropdownMenuContent>
            </DropdownMenu>
          )}
          {!inSheet && view === "chats" && onCollapse && (
            <Button
              size="icon-xs"
              variant="ghost"
              aria-label="Hide chats"
              title="Hide chats"
              className="text-muted-foreground"
              onClick={onCollapse}
            >
              <PanelLeftCloseIcon />
            </Button>
          )}
        </div>
        {view === "chats" && (
          <Button
            size="sm"
            variant="outline"
            onClick={() => onNewChat(agent || undefined)}
            title={picked ? `Start a chat with ${picked}` : "Start a new chat"}
            className="w-full justify-start gap-2 bg-background"
          >
            <SquarePenIcon />
            <span>New chat</span>
          </Button>
        )}
        {showArchived && (
          <p className="text-xs text-muted-foreground">
            Archived chats stay out of your list. One that waits on you shows in
            Chats until it is answered.
          </p>
        )}
        {showAutomated && (
          <p className="text-xs text-muted-foreground">
            Runs started by triggers, schedules, webhooks, or API calls.
          </p>
        )}
        <label className="flex h-9 items-center gap-2 rounded-lg border border-transparent bg-hover/70 px-2.5 text-base text-muted-foreground transition-colors focus-within:border-border-strong focus-within:bg-background focus-within:ring-2 focus-within:ring-ring/30 md:h-8 md:text-[13px]">
          <SearchIcon className="size-3.5 shrink-0 text-faint" />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={
              showAutomated
                ? "Search automated runs"
                : showArchived
                  ? "Search archived chats"
                  : picked
                    ? `Search chats with ${picked}`
                    : "Search chats"
            }
            aria-label={
              showAutomated
                ? "Search automated runs"
                : showArchived
                  ? "Search archived chats"
                  : "Search chats"
            }
            className="min-w-0 flex-1 bg-transparent text-foreground outline-none placeholder:text-faint"
          />
        </label>
        {showFilterBar && (
          <div className="flex items-center gap-1.5">
            {primaryAgents.length <= 1 && agent ? (
              <button
                type="button"
                onClick={() => onAgent("")}
                aria-label="Show primary agents’ chats"
                title="Clear agent filter"
                className="inline-flex h-7 max-w-full min-w-0 cursor-pointer items-center gap-1.5 rounded-full border border-border-strong bg-background px-2.5 text-[12px] text-foreground hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-none"
              >
                <AgentMark id={agent} size="xs" />
                <span className="truncate">{picked}</span>
                <XIcon className="size-3 shrink-0 text-faint" />
              </button>
            ) : (
              <>
                <DropdownMenu>
                  <DropdownMenuTrigger
                    render={
                      <button
                        type="button"
                        aria-label="Filter chats by agent"
                        className="inline-flex h-7 max-w-full min-w-0 cursor-pointer items-center gap-1.5 rounded-full border border-border-strong bg-background px-2.5 text-[12px] text-foreground hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-none"
                      />
                    }
                  >
                    {agent && <AgentMark id={agent} size="xs" />}
                    <span className="truncate">
                      {agent ? picked : "Primary agents"}
                    </span>
                    <ChevronDownIcon className="size-3 shrink-0 text-faint" />
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="start" className="min-w-52">
                    <DropdownMenuItem onClick={() => onAgent("")}>
                      <CheckIcon
                        className={cn("size-3.5", agent && "opacity-0")}
                      />
                      <span className="flex-1">Primary agents</span>
                      <Count n={primaryShownCount} />
                    </DropdownMenuItem>
                    {primaryAgents.length > 0 && <DropdownMenuSeparator />}
                    {primaryAgents.map((a) => (
                      <DropdownMenuItem
                        key={a.id}
                        onClick={() => onAgent(a.id)}
                      >
                        <AgentMark id={a.id} size="xs" />
                        <span className="min-w-0 flex-1 truncate">
                          {agentName(a.id)}
                        </span>
                        <Count n={counts.get(a.id) ?? 0} />
                      </DropdownMenuItem>
                    ))}
                    {nonPrimaryCount > 0 && (
                      <>
                        <DropdownMenuSeparator />
                        <DropdownMenuItem
                          onClick={() => {
                            setAgentQuery("")
                            setAgentsOpen(true)
                          }}
                        >
                          <BotIcon />
                          More agents ({nonPrimaryCount})…
                        </DropdownMenuItem>
                      </>
                    )}
                  </DropdownMenuContent>
                </DropdownMenu>
                {agent && (
                  <button
                    type="button"
                    onClick={() => onAgent("")}
                    aria-label="Show primary agents’ chats"
                    title="Clear agent filter"
                    className="inline-flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-full text-muted-foreground hover:bg-hover hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-none"
                  >
                    <XIcon className="size-3.5" />
                  </button>
                )}
              </>
            )}
          </div>
        )}
      </div>
      <nav
        aria-label={
          showAutomated
            ? "Automated runs"
            : showArchived
              ? "Archived chats"
              : "Chats"
        }
        className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-2 pb-3"
      >
        {loading ||
        (showArchived && archivedLoading) ||
        (showAutomated && automatedLoading) ? (
          <div className="flex flex-col gap-2 p-2">
            {Array.from({ length: 5 }, (_, i) => (
              <Skeleton key={i} className="h-9" />
            ))}
          </div>
        ) : error ? (
          <p className="px-2 py-3 text-[13px] text-muted-foreground">
            Your chats didn’t load: {error}
          </p>
        ) : matched === 0 && pins.length === 0 ? (
          <p className="px-2 py-3 text-[13px] text-muted-foreground">
            {query.trim()
              ? showAutomated
                ? `No automated run matches “${query.trim()}”.`
                : showArchived
                  ? `No archived chat matches “${query.trim()}”.`
                  : `No chat matches “${query.trim()}”.`
              : showAutomated
                ? "No automated runs yet."
                : showArchived
                  ? picked
                    ? `No archived chats with ${picked}.`
                    : "No archived chats."
                  : picked
                    ? `No chats with ${picked} yet.`
                    : "No chats yet. Start one with New chat above."}
          </p>
        ) : (
          <>
            {pins.length > 0 && (
              <section aria-label="Pinned">
                <div className={DAY}>Pinned</div>
                {pins.map(chatRow)}
              </section>
            )}
            {groups.map((group) => (
              <div key={group.day}>
                <div className={DAY}>{group.day}</div>
                {group.items.map(chatRow)}
              </div>
            ))}
            {more > 0 && (
              <Button
                size="xs"
                variant="ghost"
                className="mt-2 w-full text-muted-foreground"
                onClick={() => setLimit((n) => n + CHAT_PAGE)}
              >
                Show more ({more} older)
              </Button>
            )}
          </>
        )}
        {showArchived && (onArchivedNewer || onArchivedOlder) && (
          <div className="mt-2 flex gap-2">
            <Button
              size="xs"
              variant="ghost"
              className="flex-1 text-muted-foreground"
              disabled={!onArchivedNewer}
              onClick={onArchivedNewer}
            >
              Newer chats
            </Button>
            <Button
              size="xs"
              variant="ghost"
              className="flex-1 text-muted-foreground"
              disabled={!onArchivedOlder}
              onClick={onArchivedOlder}
            >
              Older chats
            </Button>
          </div>
        )}
        {showAutomated && (onAutomatedNewer || onAutomatedOlder) && (
          <div className="mt-2 flex gap-2">
            <Button
              size="xs"
              variant="ghost"
              className="flex-1 text-muted-foreground"
              disabled={!onAutomatedNewer}
              onClick={onAutomatedNewer}
            >
              Newer runs
            </Button>
            <Button
              size="xs"
              variant="ghost"
              className="flex-1 text-muted-foreground"
              disabled={!onAutomatedOlder}
              onClick={onAutomatedOlder}
            >
              Older runs
            </Button>
          </div>
        )}
      </nav>

      <Dialog open={agentsOpen} onOpenChange={setAgentsOpen}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>All agents</DialogTitle>
            <DialogDescription>
              Primary agents you chat with, plus supporting and background
              agents.
            </DialogDescription>
          </DialogHeader>
          <label className="flex h-9 items-center gap-2 rounded-md border bg-background px-2.5 text-base text-muted-foreground focus-within:ring-2 focus-within:ring-ring/40 md:h-8 md:text-[13px]">
            <SearchIcon className="size-3.5 shrink-0 text-faint" />
            <input
              value={agentQuery}
              onChange={(e) => setAgentQuery(e.target.value)}
              placeholder="Search agents…"
              aria-label="Search agents"
              className="min-w-0 flex-1 bg-transparent text-foreground outline-none placeholder:text-faint"
            />
          </label>
          <div className="flex max-h-[55vh] flex-col gap-3 overflow-y-auto pr-1">
            {matchedListed.length > 0 && (
              <section aria-label="Primary agents">
                <div className="px-2 pb-1 text-[11.5px] font-medium text-faint">
                  Primary
                </div>
                {matchedListed.map((a) => (
                  <button
                    key={a.id}
                    type="button"
                    aria-current={a.id === agent}
                    onClick={() => {
                      onAgent(a.id)
                      setAgentsOpen(false)
                    }}
                    className={AGENT_ROW}
                  >
                    <AgentRef id={a.id} agent={a} className="text-inherit" />
                    <Count n={counts.get(a.id) ?? 0} />
                  </button>
                ))}
              </section>
            )}
            {matchedExtra.length > 0 && (
              <section aria-label="Supporting agents">
                <div className="px-2 pb-1 text-[11.5px] font-medium text-faint">
                  Supporting
                </div>
                {matchedExtra.map((a) => (
                  <button
                    key={a.id}
                    type="button"
                    aria-current={a.id === agent}
                    onClick={() => {
                      onAgent(a.id)
                      setAgentsOpen(false)
                    }}
                    className={AGENT_ROW}
                  >
                    <span className="flex min-w-0 flex-1 items-center gap-1.5">
                      <AgentRef id={a.id} agent={a} className="text-inherit" />
                      <PurposeTag purpose={agentPurpose(a)} />
                    </span>
                    <Count n={counts.get(a.id) ?? 0} />
                  </button>
                ))}
              </section>
            )}
            {matchedBackground.length > 0 && (
              <section aria-label="Runs on its own">
                <div className="px-2 pb-1 text-[11.5px] font-medium text-faint">
                  Runs on its own
                </div>
                {matchedBackground.map((a) => (
                  <Link
                    key={a.id}
                    to="/agents/$id"
                    params={{ id: a.id }}
                    onClick={() => setAgentsOpen(false)}
                    aria-label={`${agentName(a.id)}, runs on its own: open details`}
                    className={AGENT_ROW}
                  >
                    <AgentRef id={a.id} agent={a} className="text-inherit" />
                  </Link>
                ))}
              </section>
            )}
            {matchedListed.length === 0 &&
              matchedExtra.length === 0 &&
              matchedBackground.length === 0 && (
                <p className="px-2 py-4 text-center text-[13px] text-muted-foreground">
                  No agents match “{agentQuery.trim()}”.
                </p>
              )}
          </div>
          {onCreateAgent && (
            <div className="flex justify-end border-t pt-3">
              <Button
                size="sm"
                variant="outline"
                onClick={() => {
                  setAgentsOpen(false)
                  onCreateAgent()
                }}
              >
                <PlusIcon />
                New agent
              </Button>
            </div>
          )}
        </DialogContent>
      </Dialog>
    </div>
  )

  /** One chat's row: compact single line when no agent subtitle is needed,
   * two quiet lines otherwise. */
  function chatRow(row: ChatRow) {
    const id = row.thread.id
    const isUnread = unread?.has(id) ?? false
    const isPinned = pinned.has(id)
    const isArchived = archived.has(id)
    const mark = isUnread ? onMarkRead : onMarkUnread
    const since = sinceWords(threadActiveAt(row.thread))
    const showAgentName =
      !agent &&
      Boolean(row.agentId) &&
      (primaryAgents.length > 1 || row.agentId !== solePrimaryId)
    const secondLineParts = [
      showAgentName ? agentName(row.agentId!) : "",
      // In the list only because it waits on a person.
      isArchived && !showArchived ? "Archived" : "",
    ].filter(Boolean)
    const meta = [...secondLineParts, since].filter(Boolean)
    const compact = secondLineParts.length === 0
    return (
      <div key={id} className="group/chat relative">
        <button
          type="button"
          aria-current={id === selected}
          data-unread={isUnread || undefined}
          onClick={() => onSelect(id)}
          className={CHAT_ROW}
        >
          <span className="flex min-w-0 items-center gap-1.5">
            {isUnread && (
              <>
                <span
                  aria-hidden
                  className="size-2 shrink-0 rounded-full bg-primary"
                />
                <span className="sr-only">{"Unread: "}</span>
              </>
            )}
            {isPinned && showArchived && (
              <>
                <PinIcon aria-hidden className="size-3 shrink-0 text-faint" />
                <span className="sr-only">{"Pinned: "}</span>
              </>
            )}
            <span
              className={cn(
                "min-w-0 flex-1 truncate text-[13px]",
                isUnread ? "font-semibold" : "font-medium"
              )}
            >
              {row.title}
            </span>
            {row.thread.properties.status === "running" && (
              <Pill tone="accent" live className="shrink-0">
                Working
              </Pill>
            )}
            <UnfinishedPill thread={row.thread} />
            {threadWaiting(row.thread) > 0 && (
              <Pill tone="warn" className="shrink-0">
                Waiting on you
              </Pill>
            )}
            {compact && since && (
              <span className="shrink-0 text-[11.5px] text-faint">{since}</span>
            )}
          </span>
          {!compact && (
            <span className="truncate text-[12px] text-faint">
              {meta.join(" · ")}
            </span>
          )}
        </button>
        {!showAutomated && (mark || onPin || onArchive) && (
          <DropdownMenu>
            <DropdownMenuTrigger
              aria-label={`Actions: ${row.title}`}
              title="Actions"
              className={ROW_ACTION}
            >
              <EllipsisIcon className="size-3.5" />
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-44">
              {onPin && (
                <DropdownMenuItem onClick={() => onPin(id, !isPinned)}>
                  {isPinned ? <PinOffIcon /> : <PinIcon />}
                  {isPinned ? "Unpin" : "Pin"}
                </DropdownMenuItem>
              )}
              {mark && (
                <DropdownMenuItem onClick={() => mark(id)}>
                  {isUnread ? <MailOpenIcon /> : <MailIcon />}
                  {isUnread ? "Mark as read" : "Mark as unread"}
                </DropdownMenuItem>
              )}
              {onArchive && (
                <DropdownMenuItem onClick={() => onArchive(id, !isArchived)}>
                  {isArchived ? <ArchiveRestoreIcon /> : <ArchiveIcon />}
                  {isArchived ? "Unarchive" : "Archive"}
                </DropdownMenuItem>
              )}
            </DropdownMenuContent>
          </DropdownMenu>
        )}
      </div>
    )
  }
}

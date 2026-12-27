/** Agents (`/agents`): a chat app over your agents — every conversation on
 * the left, the one being read in the middle, what its agent is and may do on
 * the right. Suggested changes are cards inside the thread; there is no
 * separate place to go and approve them.
 *
 * THE ADDRESS. `?thread=<id>` opens one conversation (a deep link);
 * `?agent=<agent id>` opens a new chat with that agent; `?prompt=<text>`
 * prefills the composer of a new chat (other pages link here with a question),
 * and `?send=1` beside it sends that question as soon as the agent can take
 * it, once (Add a collection's Ask an agent hands its request over this way).
 * `?environment=<id>` starts a new chat with that environment chosen.
 * A bare `/agents` opens a new chat, rather than auto-selecting an existing
 * thread. The chats column filters to primary agents by default and can be
 * narrowed to one agent; `?agent=` narrows it too, and New chat starts with
 * the agent it is narrowed to. `/agents/<agent id>` is the old per-agent
 * address and redirects to `?agent=` (its `?thread=` carried along).
 *
 * THE CHATS. The column is read in parts: every chat that waits on a person,
 * and three lists of threads the server narrows by the person's own marks
 * (decision 0322), the chats they have not archived, the ones they pinned
 * however old, and, while the Archived view is open, a page of the archived
 * ones. A server from before pin and archive serves the one list it always
 * did, and the page offers neither action.
 *
 * The llm/provider rows are not agents and are not listed; an agent's
 * provider shows on its panel, and a provider without a key says so where the
 * conversation would otherwise fail. */

import { useMemo, useRef, useState, useSyncExternalStore } from "react"
import { isTransportFailure } from "@/lib/api/retry"
import { useQuery } from "@tanstack/react-query"
import {
  ArchiveRestoreIcon,
  FileQuestionIcon,
  InfoIcon,
  MessagesSquareIcon,
  PanelLeftOpenIcon,
  SquarePenIcon,
} from "lucide-react"
import { parseAsString, useQueryStates } from "nuqs"

import { AgentCreateDialog } from "@/components/agent/agent-create-dialog"
import { AgentPanel } from "@/components/agent/agent-panel"
import { Conversation } from "@/components/agent/conversation"
import { ThreadList, type ChatsView } from "@/components/agent/thread-list"
import { AddSampleDialog } from "@/components/samples/add-sample-dialog"
import { Button } from "@/components/ui/button"
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from "@/components/ui/empty"
import { Sheet, SheetContent, SheetTitle } from "@/components/ui/sheet"
import { toast } from "@/components/ui/toast"
import { useAgentRuns } from "@/hooks/use-agent-runs"
import { useContainerWidth } from "@/hooks/use-container-width"
import { useLiveRecords } from "@/hooks/use-live-records"
import { earliestRead, useThreadMarks } from "@/hooks/use-thread-marks"
import {
  agentPurpose,
  byActivity,
  chatCapable,
  chatRows,
  openingMessages,
  threadAgentId,
  threadSubject,
  threadTitle,
} from "@/lib/agent-chat"
import {
  agentsQueryOptions,
  automatedRunsQueryOptions,
  CHAT_SESSION_CONFIG_REVISION,
  openingMessagesQueryOptions,
  policiesForAgent,
  THREAD_LISTS_KEY,
  writePoliciesQueryOptions,
} from "@/lib/api/agents"
import { discoveryQueryOptions, hasFeature } from "@/lib/api/discovery"
import { CORE_AUTHORITY, LLM_PACKAGE, LLM_PACKAGE_NAME } from "@/lib/api/http"
import { recordQueryOptions } from "@/lib/api/records"
import {
  chatListQueryOptions,
  PIN_ARCHIVE_REVISION,
  THREAD_MARKS_REVISION,
} from "@/lib/api/thread-marks"
import { ApiError, type SubstrateRecord } from "@/lib/api/types"
import { ASSISTANT_AGENT } from "@/lib/core-kinds"
import { createDraft } from "@/lib/draft"

/** A media query as state, fallback until container width is measured. */
function useMedia(query: string): boolean {
  return useSyncExternalStore(
    (notify) => {
      const mql = window.matchMedia(query)
      mql.addEventListener("change", notify)
      return () => mql.removeEventListener("change", notify)
    },
    () => window.matchMedia(query).matches,
    () => true
  )
}

/** How long an archive offers its Undo. */
export const UNDO_MS = 6000

/** The chats of every part read, each once, the one that last happened
 * first (`threadActiveAt`). */
function mergeChats(...parts: (SubstrateRecord[] | undefined)[]) {
  const seen = new Map<string, SubstrateRecord>()
  for (const part of parts)
    for (const thread of part ?? [])
      if (!seen.has(thread.id)) seen.set(thread.id, thread)
  return byActivity([...seen.values()])
}

const SEARCH = {
  thread: parseAsString.withDefault(""),
  agent: parseAsString.withDefault(""),
  prompt: parseAsString.withDefault(""),
  send: parseAsString.withDefault(""),
  about: parseAsString.withDefault(""),
  handoffFrom: parseAsString.withDefault(""),
  environment: parseAsString.withDefault(""),
}

export function AgentsPage() {
  const [search, setSearch] = useQueryStates(SEARCH, { history: "push" })
  const containerRef = useRef<HTMLDivElement>(null)
  const containerWidth = useContainerWidth(containerRef)
  const mediaRoomy = useMedia("(min-width: 900px)")
  // Enforce a 2-pane maximum inside <SidebarInset>: measure container width
  // when available (falling back to matchMedia in jsdom) so Chats docks only
  // when >= 720px of real workspace is available, and Agent Info opens on
  // demand as a clean slide-over drawer.
  const roomy = containerWidth !== null ? containerWidth >= 720 : mediaRoomy
  const [chatsOpen, setChatsOpen] = useState(true)
  const showDockedChats = roomy && chatsOpen
  const [panelSheet, setPanelSheet] = useState(false)
  const [chatsSheet, setChatsSheet] = useState(false)
  const [adding, setAdding] = useState(false)
  const [creatingAgent, setCreatingAgent] = useState(false)
  // The draft outlives switching the new chat's agent, which remounts the
  // conversation; `?prompt=` seeds it once.
  const [draft] = useState(() => createDraft(search.prompt))
  // A new chat whose run minted a thread keeps its conversation mounted.
  const [adopted, setAdopted] = useState<{ from: string; to: string }>()
  // Which new chat this is. A conversation that adopted a thread holds it as
  // its own, so the next new chat, even with the same agent, is another one.
  const [chat, setChat] = useState(0)
  // The agent the chats column is narrowed to. It follows `?agent=` whenever
  // the address names one, and stays while a chat from the narrowed list is
  // read (which drops `?agent=`).
  const [narrowed, setNarrowed] = useState(search.agent)
  const [addressed, setAddressed] = useState(search.agent)
  if (addressed !== search.agent) {
    setAddressed(search.agent)
    if (search.agent) setNarrowed(search.agent)
  }

  // Which part of the chats the column shows, and which page of the
  // archived or automated ones: facts of this window.
  const [view, setView] = useState<ChatsView>("chats")
  const [archivedPage, setArchivedPage] = useState(0)
  const [automatedPage, setAutomatedPage] = useState(0)

  const agents = useQuery(agentsQueryOptions())
  // Whether the server keeps pins and archives, and narrows a list by them.
  // The list waits for the answer: read before it, an older server would
  // refuse the filter, and a newer one would show the archived chats.
  const discovery = useQuery(discoveryQueryOptions)
  const flags = hasFeature(discovery.data, "records", PIN_ARCHIVE_REVISION)
  const counts = hasFeature(discovery.data, "records", THREAD_MARKS_REVISION)
  const canConfigureSession = hasFeature(
    discovery.data,
    "agents",
    CHAT_SESSION_CONFIG_REVISION
  )
  const asked = !discovery.isPending
  const conversations = useQuery({
    ...chatListQueryOptions(flags ? "unarchived" : "all"),
    enabled: asked,
  })
  const pinnedChats = useQuery({
    ...chatListQueryOptions("pinned"),
    enabled: flags,
  })
  // What waits on a person is read on its own, so neither an archive nor
  // the list's window can leave it out.
  const waitingChats = useQuery({
    ...chatListQueryOptions("waiting"),
    enabled: counts,
  })
  const archivedChats = useQuery({
    ...chatListQueryOptions("archived", archivedPage),
    enabled: flags && view === "archived",
  })
  const automatedRuns = useQuery({
    ...automatedRunsQueryOptions(automatedPage),
    enabled: asked && view === "automated",
  })
  const policies = useQuery(writePoliciesQueryOptions())

  const allAgents = useMemo(() => agents.data?.records ?? [], [agents.data])
  const runs = useAgentRuns(allAgents, canConfigureSession)
  // Primary agents first: the composer offers them above secondary
  // supporting agents, and a new chat with no better answer takes the first.
  const talkable = useMemo(
    () =>
      allAgents
        .filter(chatCapable)
        .sort(
          (a, b) =>
            Number(agentPurpose(a) !== "primary") -
            Number(agentPurpose(b) !== "primary")
        ),
    [allAgents]
  )
  const hasPrimary = talkable.some((a) => agentPurpose(a) === "primary")
  const primaryPickable = useMemo(
    () =>
      hasPrimary
        ? talkable.filter((a) => agentPurpose(a) === "primary")
        : talkable,
    [talkable, hasPrimary]
  )
  const secondaryPickable = useMemo(
    () =>
      hasPrimary ? talkable.filter((a) => agentPurpose(a) !== "primary") : [],
    [talkable, hasPrimary]
  )
  // The chats to open and to start from: the ones in the list, never one
  // the person put away, the one that last happened first.
  const recent = useMemo(
    () => byActivity(conversations.data?.records ?? []),
    [conversations.data]
  )
  const threads = useMemo(
    () =>
      view === "automated"
        ? byActivity(automatedRuns.data?.records ?? [])
        : mergeChats(
            recent,
            pinnedChats.data?.records,
            waitingChats.data?.records,
            view === "archived" ? archivedChats.data?.records : undefined
          ),
    [
      view,
      automatedRuns.data,
      recent,
      pinnedChats.data,
      waitingChats.data,
      archivedChats.data,
    ]
  )
  // A listed chat stays marked Working until its thread row is read again,
  // and the open conversation re-reads only at its own run's settle: without
  // this watch, a chat still running behind another one settles unseen. It
  // resumes from the list's own head, so a chat that settles after the list
  // was read and before the stream opens is heard too.
  //
  // Where a chat can be archived the watch stays open: a run the person put
  // away is in none of the lists read, and when it comes to wait on them it
  // has to come back.
  //
  // It opens once every list has answered, from the oldest of their heads:
  // opened sooner it would start at the server's head, and a chat that came
  // to wait after a list was read and before that would never be heard.
  const anyRunning = threads.some((t) => t.properties.status === "running")
  const listsRead =
    Boolean(conversations.data) &&
    (!flags || Boolean(pinnedChats.data)) &&
    (!counts || Boolean(waitingChats.data))
  const listsFrom = earliestRead(
    conversations.data,
    pinnedChats.data,
    waitingChats.data,
    view === "archived" ? archivedChats.data : undefined
  )
  useLiveRecords(
    listsRead && (anyRunning || flags) ? [`${LLM_PACKAGE}/thread`] : [],
    [[...THREAD_LISTS_KEY]],
    undefined,
    listsFrom
  )
  // Only threads without a `subject` need their opening message to be read.
  const untitledThreadIds = useMemo(
    () => threads.filter((t) => !threadSubject(t)).map((t) => t.id),
    [threads]
  )
  const openings = useQuery(openingMessagesQueryOptions(untitledThreadIds))
  const openingByThread = useMemo(
    () => openingMessages(openings.data?.records ?? []),
    [openings.data]
  )
  const rows = useMemo(
    () => chatRows(threads, openingByThread),
    [threads, openingByThread]
  )

  // Which conversation: the addressed thread, or a fresh new chat when
  // visiting `/agents` without `?thread=`.
  const threadId = search.thread || ""
  const listed = threads.find((t) => t.id === threadId)
  // A deep link reads its thread right away without waiting for the chat list.
  const single = useQuery({
    ...recordQueryOptions(CORE_AUTHORITY, LLM_PACKAGE_NAME, "thread", threadId),
    enabled: Boolean(threadId) && !listed,
  })
  const threadRecord =
    listed ?? (single.data?.properties ? single.data : undefined)
  // Only the server's own word that there is none counts, not a read that is
  // on its way or failed. A chat this page just started may not be there yet.
  const missing =
    Boolean(threadId) &&
    !threadRecord &&
    adopted?.to !== threadId &&
    single.error instanceof ApiError &&
    single.error.code === "not_found"
  // How far the person has read each chat: the dots in the list, and the
  // write that follows reading the one that is open.
  const marks = useThreadMarks(threads, threadRecord, listsFrom, counts)
  // Which chats are pinned and archived. The marks say, once the mark of
  // every listed chat is read. Until then, and when that read fails, a chat
  // the server answered in the pinned or the archived list is one: the
  // server narrowed those lists by the same marks.
  const pinnedIds = useMemo(() => {
    if (marks.known) return marks.pinned
    const out = new Set(marks.pinned)
    for (const t of pinnedChats.data?.records ?? []) out.add(t.id)
    return out
  }, [marks.known, marks.pinned, pinnedChats.data])
  const archivedIds = useMemo(() => {
    if (marks.known || view !== "archived") return marks.archived
    const out = new Set(marks.archived)
    for (const t of archivedChats.data?.records ?? []) out.add(t.id)
    return out
  }, [marks.known, marks.archived, archivedChats.data, view])
  const threadAgent = threadRecord ? threadAgentId(threadRecord) : undefined
  // A new chat's agent: the one asked for, else the last primary agent you
  // chatted with, else Moss, else the first primary agent.
  const primaryIds = useMemo(
    () => new Set(primaryPickable.map((a) => a.id)),
    [primaryPickable]
  )
  const lastPrimaryAgent = recent
    .map((t) => threadAgentId(t))
    .find((id): id is string => Boolean(id && primaryIds.has(id)))
  const defaultAgent =
    lastPrimaryAgent ??
    (primaryIds.has(ASSISTANT_AGENT)
      ? ASSISTANT_AGENT
      : (primaryPickable[0]?.id ?? talkable[0]?.id))
  const agentId = threadId ? threadAgent : search.agent || defaultAgent
  const agent = allAgents.find((a) => a.id === agentId)

  // An agent on `runsOn` continues a thread on the row and model the thread
  // is stamped with, and starts a new one on the first entry that can run.
  const nextTurn = agent ? runs.next(agent, threadRecord, threadId) : undefined
  const agentPolicies =
    agent && policies.data
      ? policiesForAgent(agent.id, policies.data.records)
      : []

  const title = threadId
    ? (rows.find((r) => r.thread.id === threadId)?.title ??
      threadTitle(threadRecord, undefined))
    : "New chat"

  const newKey = `new:${chat}:${agentId ?? ""}`
  // Back at a new chat whose conversation already adopted a thread (New
  // chat, or the browser's back button): that one is spent.
  if (!threadId && adopted?.from === newKey) {
    setChat(chat + 1)
    setAdopted(undefined)
  }
  const conversationKey = threadId
    ? adopted?.to === threadId
      ? adopted.from
      : threadId
    : newKey

  function openThread(id: string) {
    setChatsSheet(false)
    draft.set("")
    void setSearch({
      thread: id,
      agent: null,
      prompt: null,
      send: null,
      handoffFrom: null,
      environment: null,
    })
  }

  function startChat(nextAgent?: string) {
    setChatsSheet(false)
    draft.set("")
    void setSearch({
      thread: null,
      agent: nextAgent ?? (narrowed || agentId || defaultAgent) ?? null,
      prompt: null,
      handoffFrom: null,
      environment: null,
    })
  }

  /** Narrows the chats to one agent. Unless the conversation open is already
   * with it, a new chat with it opens, so the middle matches the list. */
  function pickAgent(next: string) {
    setNarrowed(next)
    if (next && next !== agentId) startChat(next)
  }

  const titleOf = (thread: string) =>
    rows.find((r) => r.thread.id === thread)?.title ?? "This chat"

  /** Pins or unpins a chat. A write that failed is said: the person asked
   * for it, and the row did not move. */
  async function pin(thread: string, on: boolean) {
    if (await marks.setPinned(thread, on)) return
    toast.add({
      type: "error",
      title: on
        ? "The chat couldn’t be pinned"
        : "The chat couldn’t be unpinned",
      description: titleOf(thread),
    })
  }

  /** Archives a chat at once, and offers to take it back for a few seconds:
   * no question is asked first, since nothing is lost and one click undoes
   * it. Unarchiving asks nothing either. */
  async function archive(thread: string, on: boolean) {
    const name = titleOf(thread)
    if (!(await marks.setArchived(thread, on))) {
      toast.add({
        type: "error",
        title: on
          ? "The chat couldn’t be archived"
          : "The chat couldn’t be unarchived",
        description: name,
      })
      return
    }
    if (!on) return
    const id = toast.add({
      title: "Chat archived",
      description: name,
      timeout: UNDO_MS,
      actionProps: {
        children: "Undo",
        onClick: () => {
          toast.close(id)
          void archive(thread, false)
        },
      },
    })
  }

  const list = (
    <ThreadList
      rows={rows}
      loading={conversations.isPending || agents.isPending}
      error={
        (conversations.data && isTransportFailure(conversations.error)
          ? undefined
          : conversations.error?.message) ??
        (agents.data && isTransportFailure(agents.error)
          ? undefined
          : agents.error?.message)
      }
      agents={allAgents}
      selected={threadId}
      agent={narrowed}
      onAgent={pickAgent}
      onSelect={openThread}
      onNewChat={startChat}
      onCreateAgent={() => {
        setChatsSheet(false)
        setCreatingAgent(true)
      }}
      onAddAgents={() => {
        setChatsSheet(false)
        setAdding(true)
      }}
      unread={marks.unread}
      onMarkUnread={marks.supported ? marks.markUnread : undefined}
      onMarkRead={marks.supported ? marks.markRead : undefined}
      pinned={pinnedIds}
      archived={archivedIds}
      // By the server's revision, not by a read of marks: with every chat
      // archived the list is empty, no mark is read, and the Archived view
      // is the one way back to them.
      onPin={flags ? pin : undefined}
      onArchive={flags ? archive : undefined}
      view={view}
      onView={(next) => {
        setView(next)
        setArchivedPage(0)
        setAutomatedPage(0)
      }}
      archivedLoading={archivedChats.isPending}
      onArchivedNewer={
        archivedPage > 0 ? () => setArchivedPage((n) => n - 1) : undefined
      }
      onArchivedOlder={
        archivedChats.data?.cursor && !archivedChats.isPlaceholderData
          ? () => setArchivedPage((n) => n + 1)
          : undefined
      }
      automatedLoading={automatedRuns.isPending}
      onAutomatedNewer={
        automatedPage > 0 ? () => setAutomatedPage((n) => n - 1) : undefined
      }
      onAutomatedOlder={
        automatedRuns.data?.cursor && !automatedRuns.isPlaceholderData
          ? () => setAutomatedPage((n) => n + 1)
          : undefined
      }
      onCollapse={roomy ? () => setChatsOpen(false) : undefined}
      inSheet={!roomy}
    />
  )
  const panel = agent ? (
    <AgentPanel
      agent={agent}
      policies={agentPolicies}
      threadId={threadId}
      threadRecord={threadRecord}
    />
  ) : (
    <p className="p-4 text-[13px] text-muted-foreground">
      {agents.isPending ? "Loading the agent…" : "No agent is selected."}
    </p>
  )

  const leading = !showDockedChats ? (
    <Button
      size="icon-sm"
      variant="ghost"
      aria-label={roomy ? "Show chats" : "Chats"}
      title={roomy ? "Show chats" : "Chats"}
      className="-ml-1 shrink-0 text-muted-foreground"
      onClick={() => (roomy ? setChatsOpen(true) : setChatsSheet(true))}
    >
      {roomy ? <PanelLeftOpenIcon /> : <MessagesSquareIcon />}
    </Button>
  ) : undefined

  return (
    <>
      <div ref={containerRef} className="flex min-h-0 flex-1 overflow-hidden">
        {showDockedChats && (
          <aside className="flex min-h-0 w-[252px] shrink-0 flex-col overflow-hidden border-r border-border/70">
            {list}
          </aside>
        )}
        <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
          {missing ? (
            <>
              {leading && (
                <header className="flex h-12 shrink-0 items-center border-b border-border/60 px-3 sm:px-5">
                  {leading}
                </header>
              )}
              <Empty>
                <EmptyHeader>
                  <EmptyMedia variant="icon">
                    <FileQuestionIcon />
                  </EmptyMedia>
                  <EmptyTitle>This chat isn’t here</EmptyTitle>
                  <EmptyDescription>
                    It may have been deleted, or the link is wrong.
                  </EmptyDescription>
                </EmptyHeader>
                <EmptyContent>
                  <Button size="sm" onClick={() => startChat()}>
                    Start a new chat
                  </Button>
                </EmptyContent>
              </Empty>
            </>
          ) : (
            <Conversation
              key={conversationKey}
              agentId={agentId}
              agent={agent}
              thread={threadId}
              threadRecord={threadRecord}
              title={title}
              leading={leading}
              onThread={(minted) => {
                setAdopted({ from: conversationKey, to: minted })
                void setSearch(
                  {
                    thread: minted,
                    agent: null,
                    prompt: null,
                    send: null,
                    about: null,
                    handoffFrom: null,
                    environment: null,
                  },
                  { history: "replace" }
                )
              }}
              draft={draft}
              pickable={primaryPickable.map((a) => a.id)}
              secondaryPickable={secondaryPickable.map((a) => a.id)}
              allAgents={talkable}
              onPickAgent={(next) =>
                void setSearch({
                  agent: next,
                  prompt: null,
                  environment: null,
                })
              }
              onCreateAgent={() => setCreatingAgent(true)}
              handoffFrom={search.handoffFrom || undefined}
              startEnvironment={search.environment || undefined}
              onHandoffDone={() =>
                void setSearch({ handoffFrom: null }, { history: "replace" })
              }
              onHandoffToAgent={(targetAgent, fromThread) => {
                draft.set("")
                void setSearch({
                  thread: null,
                  agent: targetAgent,
                  handoffFrom: fromThread,
                  prompt: null,
                  send: null,
                  environment: null,
                })
              }}
              keylessProvider={
                nextTurn?.canRun === false ? nextTurn.keyRow : undefined
              }
              // Sent once the agent and the provider rows are read, so a keyless
              // provider holds the question instead of sending it into a
              // refusal. Waiting for a known key would hold it forever where the
              // agent names a provider row that is not there, or the provider
              // read failed; sent, a refusal is shown and the question stays in
              // the composer.
              autoSend={
                search.send === "1" &&
                !threadId &&
                Boolean(search.prompt) &&
                Boolean(agent) &&
                !runs.pending
              }
              onAutoSent={() =>
                void setSearch({ send: null }, { history: "replace" })
              }
              context={search.about ? [search.about] : undefined}
              onContextDone={() =>
                void setSearch({ about: null }, { history: "replace" })
              }
              // Saying something in a chat takes it out of the archive: the
              // person is following it again, and its reply should find them.
              // The message is not held for it; an unarchive that fails is
              // said, and the header still offers it.
              onSpoke={() => {
                if (threadId && flags && archivedIds.has(threadId))
                  void archive(threadId, false)
              }}
              actions={
                <>
                  {threadId && flags && archivedIds.has(threadId) && (
                    <Button
                      size="sm"
                      variant="outline"
                      title="This chat is archived: it is out of your list"
                      onClick={() => void archive(threadId, false)}
                    >
                      <ArchiveRestoreIcon />
                      <span className="hidden sm:inline">Unarchive</span>
                    </Button>
                  )}
                  {!showDockedChats && (
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      aria-label="New chat"
                      title="New chat"
                      className="text-muted-foreground"
                      onClick={() => startChat()}
                    >
                      <SquarePenIcon />
                    </Button>
                  )}
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    aria-label={
                      panelSheet ? "Hide about this agent" : "About this agent"
                    }
                    title="Agent details"
                    aria-pressed={panelSheet}
                    className="text-muted-foreground"
                    onClick={() => setPanelSheet((v) => !v)}
                  >
                    <InfoIcon />
                  </Button>
                </>
              }
            />
          )}
        </div>
      </div>

      <AddSampleDialog plane="agents" open={adding} onOpenChange={setAdding} />
      <AgentCreateDialog
        open={creatingAgent}
        onOpenChange={setCreatingAgent}
        onCreated={(id) => startChat(id)}
      />
      <Sheet open={chatsSheet && !roomy} onOpenChange={setChatsSheet}>
        <SheetContent side="left" className="!w-[min(320px,88vw)] gap-0 p-0">
          <SheetTitle className="sr-only">Chats</SheetTitle>
          {list}
        </SheetContent>
      </Sheet>
      <Sheet open={panelSheet} onOpenChange={setPanelSheet}>
        <SheetContent
          side="right"
          className="!w-[min(380px,92vw)] gap-0 overflow-y-auto bg-panel p-0"
        >
          <SheetTitle className="sr-only">About this agent</SheetTitle>
          {panel}
        </SheetContent>
      </Sheet>
    </>
  )
}

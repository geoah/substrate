/** The transcript fold: `llm/message` rows in, reader-shaped turns out. The
 * rules under test are the ones a live stream and a page reload must agree on
 * — pairing a tool result to the call that asked for it, by id. */

import { describe, expect, it } from "vitest"

import {
  compactionOf,
  decisionNoticeOf,
  deliveryNoticeOf,
  EMPTY_OVERLAY,
  interactionIdOf,
  interactionNoticeOf,
  jobNoticeOf,
  nextRunNoticeOf,
  proposedRequestId,
  pushCompacted,
  pushDelta,
  pushToolStart,
  requestIdsOf,
  scheduleNoticeOf,
  scheduleWords,
  settleTool,
  toolOK,
  transcriptOf,
  type ToolCallView,
  type TurnView,
} from "./transcript"
import type { SubstrateRecord } from "./types"

let seq = 0

function row(properties: Record<string, unknown>): SubstrateRecord {
  seq++
  return {
    id: `m${seq}`,
    kind: "substrate.reamde.dev/llm/message",
    properties,
    labels: {},
    version: 1,
    createdAt: "2026-08-13T00:00:00Z",
    updatedAt: "2026-08-13T00:00:00Z",
  }
}

const call = (id: string, name: string, args: string) => ({
  id,
  name,
  arguments: args,
})

describe("transcriptOf", () => {
  it("folds a tool result into the call that dispatched it", () => {
    const turns = transcriptOf([
      row({ role: "user", content: "hi", turn: 0 }),
      row({
        role: "assistant",
        toolCalls: [call("c1", "titler", '{"id":"x"}')],
        turn: 1,
      }),
      row({
        role: "tool",
        content: '{"title":"ok"}',
        toolCallId: "c1",
        name: "titler",
        turn: 2,
      }),
      row({ role: "assistant", content: "done", turn: 3 }),
    ])

    expect(turns.map((t) => t.role)).toEqual(["user", "assistant", "assistant"])
    expect(turns[1].tools).toHaveLength(1)
    expect(turns[1].tools[0]).toMatchObject({
      id: "c1",
      name: "titler",
      arguments: '{"id":"x"}',
      output: '{"title":"ok"}',
      ok: true,
    })
    // The tool row is consumed by its call, never rendered as its own turn.
    expect(turns).toHaveLength(3)
  })

  it("pairs by id, not by name, when one turn calls a tool twice", () => {
    const turns = transcriptOf([
      row({
        role: "assistant",
        toolCalls: [
          call("c1", "stats", '{"n":1}'),
          call("c2", "stats", '{"n":2}'),
        ],
        turn: 0,
      }),
      // Out of dispatch order on purpose: the ids decide, not the arrival.
      row({ role: "tool", content: "second", toolCallId: "c2", name: "stats" }),
      row({ role: "tool", content: "first", toolCallId: "c1", name: "stats" }),
    ])

    expect(turns[0].tools.map((t) => t.output)).toEqual(["first", "second"])
  })

  it("leaves a call with no result unsettled, so it reads as running", () => {
    const turns = transcriptOf([
      row({ role: "assistant", toolCalls: [call("c1", "slow", "{}")] }),
    ])
    expect(turns[0].tools[0].output).toBeUndefined()
    expect(turns[0].tools[0].ok).toBeUndefined()
  })

  it("pairs a result whose call landed in an earlier turn", () => {
    const turns = transcriptOf([
      row({ role: "assistant", toolCalls: [call("c1", "slow", "{}")] }),
      row({ role: "assistant", content: "thinking" }),
      row({ role: "tool", content: "late", toolCallId: "c1", name: "slow" }),
    ])
    expect(turns[0].tools[0].output).toBe("late")
    expect(turns[1].tools).toHaveLength(0)
  })

  it("settles a background call again from its job's end, and reads that end as a notice", () => {
    const ended = {
      event: "toolCompleted",
      toolCallId: "c1",
      name: "librarian",
      callable: "agent:substrate.reamde.dev:assistant:librarian",
      ok: true,
      output: '{"reply":"Filed 12 plants."}',
    }
    const turns = transcriptOf([
      row({ role: "assistant", toolCalls: [call("c1", "librarian", "{}")] }),
      row({
        role: "tool",
        content: '{"job":"working"}',
        toolCallId: "c1",
        name: "librarian",
        job: { state: "done" },
      }),
      row({ role: "system", content: JSON.stringify(ended) }),
    ])
    expect(turns[0].tools[0].output).toBe('{"reply":"Filed 12 plants."}')
    expect(turns[0].tools[0].ok).toBe(true)
    expect(jobNoticeOf(turns[1])).toEqual({
      callId: "c1",
      name: "librarian",
      callable: "agent:substrate.reamde.dev:assistant:librarian",
      ok: true,
      output: '{"reply":"Filed 12 plants."}',
    })
    // Another system row is no job's end, and a job's end names its call.
    expect(
      jobNoticeOf({ ...turns[1], content: '{"event":"proposalDecision"}' })
    ).toBeUndefined()
    expect(
      jobNoticeOf({
        ...turns[1],
        content: JSON.stringify({ ...ended, toolCallId: "" }),
      })
    ).toBeUndefined()
  })

  it("gives an orphaned result its own turn rather than another turn's", () => {
    // Attributing the dispatch to a turn that did not make it is worse than
    // showing it unattached: the turn above really did not call this tool.
    const turns = transcriptOf([
      row({ role: "assistant", content: "prose" }),
      row({ role: "tool", content: "out", toolCallId: "gone", name: "ghost" }),
    ])
    expect(turns).toHaveLength(2)
    expect(turns[0].tools).toEqual([])
    expect(turns[1].tools[0]).toMatchObject({ name: "ghost", output: "out" })
  })

  it("does not let a duplicate result settle a second card", () => {
    const turns = transcriptOf([
      row({ role: "assistant", toolCalls: [call("c1", "t", "{}")] }),
      row({ role: "tool", content: "first", toolCallId: "c1", name: "t" }),
      row({ role: "tool", content: "again", toolCallId: "c1", name: "t" }),
    ])
    expect(turns[0].tools[0].output).toBe("first")
    // The second is an orphan, on its own — never overwriting the first.
    expect(turns).toHaveLength(2)
    expect(turns[1].tools[0].output).toBe("again")
  })

  it("drops a malformed call rather than rendering a nameless card", () => {
    const turns = transcriptOf([
      row({ role: "assistant", toolCalls: [{ arguments: "{}" }, "nonsense"] }),
    ])
    expect(turns[0].tools).toEqual([])
  })

  it("carries the stamped callable beside the alias, from either row", () => {
    const count = "function:ada.localhost:notes:count"
    const turns = transcriptOf([
      row({
        role: "assistant",
        toolCalls: [
          { ...call("c1", "tally", "{}"), callable: count },
          call("c2", "size", "{}"),
          call("c3", "ghost", "{}"),
        ],
      }),
      row({ role: "tool", content: "6", toolCallId: "c1", name: "tally" }),
      // A call row without the stamp takes the tool row's.
      row({
        role: "tool",
        content: "6",
        toolCallId: "c2",
        name: "size",
        callable: count,
      }),
      row({ role: "tool", content: "?", toolCallId: "c3", name: "ghost" }),
      // An orphan keeps its own.
      row({
        role: "tool",
        content: "6",
        toolCallId: "gone",
        name: "measure",
        callable: count,
      }),
    ])
    const [first, second, third] = turns[0].tools
    expect(first).toMatchObject({ name: "tally", callable: count })
    expect(second).toMatchObject({ name: "size", callable: count })
    // A name the agent carried no tool for names no callable.
    expect(third.callable).toBeUndefined()
    expect(turns[1].tools[0]).toMatchObject({
      name: "measure",
      callable: count,
    })
  })
})

describe("toolOK", () => {
  it("believes the declared ok property over the payload", () => {
    expect(
      toolOK(row({ role: "tool", ok: false, content: '{"fine":1}' }))
    ).toBe(false)
    expect(
      toolOK(row({ role: "tool", ok: true, content: '{"error":"x"}' }))
    ).toBe(true)
  })

  it("reads the loop's one-key error envelope as a failure", () => {
    expect(toolOK(row({ role: "tool", content: '{"error":"boom"}' }))).toBe(
      false
    )
  })

  it("does not mistake a result that merely carries an error key", () => {
    // A successful call whose payload reports a per-item error is not a
    // failed dispatch — the envelope has exactly one key, this has two.
    expect(
      toolOK(row({ role: "tool", content: '{"error":null,"items":[]}' }))
    ).toBe(true)
  })

  it("treats a non-JSON payload as a success", () => {
    expect(toolOK(row({ role: "tool", content: "plain text" }))).toBe(true)
  })
})

/** A settled propose names the row it landed, and only then: the card links to
 * a change request that exists, never to a call that failed or is still out. */
describe("proposedRequestId", () => {
  const settled = (over: Record<string, unknown> = {}) => ({
    id: "c1",
    name: "propose",
    arguments: "{}",
    output: '{"id":"cr7abc4def6k"}',
    ok: true,
    ...over,
  })

  it("names the request a successful propose landed", () => {
    expect(proposedRequestId(settled())).toBe("cr7abc4def6k")
  })

  it("says nothing about a call still running, or one that failed", () => {
    expect(proposedRequestId(settled({ ok: undefined }))).toBeUndefined()
    expect(
      proposedRequestId(settled({ ok: false, output: '{"error":"nope"}' }))
    ).toBeUndefined()
  })

  it("says nothing about another tool that happens to answer with an id", () => {
    expect(proposedRequestId(settled({ name: "query" }))).toBeUndefined()
  })

  it("reads the stamped callable over the alias", () => {
    const propose = "function:substrate.reamde.dev:core:propose"
    // An aliased propose is still the propose.
    expect(
      proposedRequestId(settled({ name: "file", callable: propose }))
    ).toBe("cr7abc4def6k")
    // Another function aliased to `propose` is not.
    expect(
      proposedRequestId(
        settled({ callable: "function:ada.localhost:notes:propose" })
      )
    ).toBeUndefined()
  })

  it("says nothing when the payload carries no id", () => {
    expect(proposedRequestId(settled({ output: "{}" }))).toBeUndefined()
    expect(
      proposedRequestId(settled({ output: '{"id":"  "}' }))
    ).toBeUndefined()
    expect(proposedRequestId(settled({ output: "landed" }))).toBeUndefined()
    expect(proposedRequestId(settled({ output: "{oops" }))).toBeUndefined()
  })
})

describe("system turns and engine-stamped changes", () => {
  const stamp = (seq: number, op: string, kind: string, id: string) => ({
    seq,
    op,
    kind,
    id,
  })

  it("gives a system row its own turn, carrying its changes", () => {
    const turns = transcriptOf([
      row({ role: "user", content: "hi", turn: 0 }),
      row({
        role: "system",
        content: '{"event":"proposalDecision","decision":"accepted"}',
        turn: 1,
        changes: [
          stamp(
            7,
            "patch",
            "substrate.reamde.dev/core/recordpatchrequest",
            "r1"
          ),
          stamp(8, "patch", "samples.substrate.reamde.dev/people/person", "p1"),
        ],
      }),
    ])
    expect(turns.map((t) => t.role)).toEqual(["user", "system"])
    expect(turns[1].changes).toHaveLength(2)
    expect(turns[1].changes?.[1]).toMatchObject({ seq: 8, id: "p1" })
  })

  it("attaches a tool row's changes to the call it settles", () => {
    const turns = transcriptOf([
      row({
        role: "assistant",
        toolCalls: [call("c1", "write", "{}")],
        turn: 0,
      }),
      row({
        role: "tool",
        content: "{}",
        toolCallId: "c1",
        name: "write",
        ok: true,
        turn: 1,
        changes: [stamp(3, "put", "crew.test.dev/widget", "w1")],
      }),
    ])
    expect(turns[0].tools[0].changes).toEqual([
      { seq: 3, op: "put", kind: "crew.test.dev/widget", id: "w1" },
    ])
  })

  it("drops malformed change entries rather than throwing", () => {
    const turns = transcriptOf([
      row({
        role: "system",
        content: "x",
        turn: 0,
        changes: [{ seq: "nope" }, "junk", stamp(1, "put", "a.dev/b", "c")],
      }),
    ])
    expect(turns[0].changes).toEqual([
      { seq: 1, op: "put", kind: "a.dev/b", id: "c" },
    ])
  })

  it("attaches a sub-agent row's write summary, the child thread by id", () => {
    const turns = transcriptOf([
      row({
        role: "assistant",
        toolCalls: [call("c1", "worker", '{"input":"go"}')],
        turn: 0,
      }),
      row({
        role: "tool",
        content: '{"reply":"done","thread":"th1","status":"ok"}',
        toolCallId: "c1",
        name: "worker",
        ok: true,
        turn: 1,
        subagentWrites: {
          thread: { ref: "substrate.reamde.dev/llm/thread/th1" },
          records: 3,
          kinds: ["crew.test.dev/crew/task", 7, "crew.test.dev/crew/note"],
        },
      }),
    ])
    expect(turns[0].tools[0].subagentWrites).toEqual({
      thread: "th1",
      records: 3,
      kinds: ["crew.test.dev/crew/task", "crew.test.dev/crew/note"],
      moreKinds: 0,
    })
  })

  it("names the conversation a background sub-agent works in, from its call to its job's end", () => {
    const made = row({
      role: "assistant",
      toolCalls: [call("c1", "worker", '{"input":"go"}')],
      turn: 0,
    })
    const answered = (job: Record<string, unknown>) =>
      row({
        role: "tool",
        content: '{"job":"c1","status":"working"}',
        toolCallId: "c1",
        ok: true,
        turn: 1,
        job,
        subagentWrites: {
          thread: { ref: "substrate.reamde.dev/llm/thread/th1" },
          records: 0,
        },
      })
    const child = (job: Record<string, unknown>) =>
      transcriptOf([made, answered(job)])[0].tools[0].child
    expect(child({ state: "working" })).toEqual({
      thread: "th1",
      from: made.createdAt,
    })
    expect(
      child({ state: "completed", finishedAt: "2026-07-15T09:00:00Z" })
    ).toEqual({
      thread: "th1",
      from: made.createdAt,
      to: "2026-07-15T09:00:00Z",
    })
  })

  it("drops a write summary that carries no count", () => {
    const turns = transcriptOf([
      row({
        role: "assistant",
        toolCalls: [call("c1", "worker", "{}")],
        turn: 0,
      }),
      row({
        role: "tool",
        content: "{}",
        toolCallId: "c1",
        ok: true,
        turn: 1,
        subagentWrites: { kinds: ["crew.test.dev/crew/task"] },
      }),
    ])
    expect(turns[0].tools[0].subagentWrites).toBeUndefined()
  })
})

describe("requestIdsOf", () => {
  const settled = (over: Partial<ToolCallView>): ToolCallView => ({
    id: "c1",
    name: "propose",
    arguments: "{}",
    output: '{"id":"abcdefghijkl"}',
    ok: true,
    ...over,
  })

  it("prefers the engine-stamped request entry over the payload sniff", () => {
    const found = requestIdsOf(
      settled({
        name: "file",
        output: "created it",
        changes: [
          {
            seq: 4,
            op: "put",
            kind: "substrate.reamde.dev/core/recordpatchrequest",
            id: "r-stamped",
          },
        ],
      })
    )
    expect(found).toEqual(["r-stamped"])
  })

  it("names every request a held call landed, once", () => {
    const put = (id: string, kind = "recordpatchrequest") => ({
      seq: 4,
      op: "put",
      kind: `substrate.reamde.dev/core/${kind}`,
      id,
    })
    expect(
      requestIdsOf(
        settled({
          name: "annotate",
          ok: false,
          output: '{"error":"held"}',
          changes: [put("r-1"), put("a-1", "contact"), put("r-2"), put("r-1")],
        })
      )
    ).toEqual(["r-1", "r-2"])
  })

  it("falls back to the payload sniff on rows without a stamp", () => {
    expect(requestIdsOf(settled({}))).toEqual(["abcdefghijkl"])
  })

  it("does not read another kind's stamp as a proposal", () => {
    const found = requestIdsOf(
      settled({
        name: "write",
        output: "{}",
        changes: [
          { seq: 4, op: "put", kind: "crew.test.dev/widget", id: "w1" },
        ],
      })
    )
    expect(found).toEqual([])
  })
})

describe("deliveryNoticeOf", () => {
  const user = (content: string): TurnView => ({
    key: "k",
    role: "user",
    content,
    tools: [],
  })

  const envelope = {
    change: {
      actor: "agent:stories.e2e.example:matcher",
      id: "tr-chitchat",
      kind: "samples.substrate.reamde.dev/calendar/transcript",
      op: "update",
      seq: 216,
    },
    record: {
      id: "tr-chitchat",
      kind: "samples.substrate.reamde.dev/calendar/transcript",
      properties: { title: "Billing migration sync" },
    },
    repository: { owner: "e2e" },
  }

  it("decodes a trigger's delivery envelope", () => {
    const notice = deliveryNoticeOf(user(JSON.stringify(envelope)))
    expect(notice).toEqual({
      change: {
        op: "update",
        kind: "samples.substrate.reamde.dev/calendar/transcript",
        id: "tr-chitchat",
        seq: 216,
        actor: "agent:stories.e2e.example:matcher",
      },
      record: {
        kind: "samples.substrate.reamde.dev/calendar/transcript",
        id: "tr-chitchat",
        title: "Billing migration sync",
      },
    })
  })

  it("falls back to the record's name, and to no title at all", () => {
    const named = {
      ...envelope,
      record: { ...envelope.record, properties: { name: "the sync" } },
    }
    expect(deliveryNoticeOf(user(JSON.stringify(named)))?.record.title).toBe(
      "the sync"
    )
    const bare = {
      ...envelope,
      record: { ...envelope.record, properties: {} },
    }
    expect(
      deliveryNoticeOf(user(JSON.stringify(bare)))?.record.title
    ).toBeUndefined()
  })

  it("says nothing about a plain chat message, JSON-shaped or not", () => {
    expect(deliveryNoticeOf(user("hello"))).toBeUndefined()
    expect(deliveryNoticeOf(user('{"change":"soon"}'))).toBeUndefined()
    expect(
      deliveryNoticeOf(user('{"record":{"id":"x","kind":"a.dev/b"}}'))
    ).toBeUndefined()
    expect(deliveryNoticeOf(user("{oops"))).toBeUndefined()
  })

  it("refuses an envelope missing what the header must say", () => {
    const noOp = {
      ...envelope,
      change: { ...envelope.change, op: undefined },
    }
    expect(deliveryNoticeOf(user(JSON.stringify(noOp)))).toBeUndefined()
    const noRecordId = {
      ...envelope,
      record: { ...envelope.record, id: "" },
    }
    expect(deliveryNoticeOf(user(JSON.stringify(noRecordId)))).toBeUndefined()
  })

  it("says nothing about a non-user turn carrying the same shape", () => {
    expect(
      deliveryNoticeOf({
        key: "k",
        role: "assistant",
        content: JSON.stringify(envelope),
        tools: [],
      })
    ).toBeUndefined()
  })
})

describe("decisionNoticeOf", () => {
  const system = (content: string): TurnView => ({
    key: "k",
    role: "system",
    content,
    tools: [],
  })

  it("decodes the engine's decision envelope", () => {
    const notice = decisionNoticeOf(
      system(
        JSON.stringify({
          event: "proposalDecision",
          request: "substrate.reamde.dev/core/recordpatchrequest/r1",
          decision: "accepted",
          op: "patch",
          target: "samples.substrate.reamde.dev/people/person/p1",
          version: 4,
        })
      )
    )
    expect(notice).toEqual({
      requestId: "r1",
      decision: "accepted",
      op: "patch",
      target: "samples.substrate.reamde.dev/people/person/p1",
      version: 4,
      deleted: undefined,
      adjusted: undefined,
    })
  })

  it("says the owner applied their own values when the envelope carries them", () => {
    const notice = decisionNoticeOf(
      system(
        JSON.stringify({
          event: "proposalDecision",
          request: "substrate.reamde.dev/core/recordpatchrequest/r1",
          decision: "accepted",
          adjustedDiff: { properties: { name: "best" } },
        })
      )
    )
    expect(notice?.adjusted).toBe(true)
  })

  it("says nothing about a system row that is not a decision", () => {
    expect(decisionNoticeOf(system("plain text"))).toBeUndefined()
    expect(decisionNoticeOf(system('{"event":"other"}'))).toBeUndefined()
  })
})

describe("nextRunNoticeOf", () => {
  const went = {
    event: "workContinued",
    reason: "turn_limit",
    next: "Do the open steps of the plan.",
    plan: "substrate.reamde.dev/llm/task/p1",
    planSteps: "5d41402abc4b",
    openSteps: 2,
    continuation: 1,
  }

  it("reads what ended the run and the steps left, never the model's words", () => {
    const [turn] = transcriptOf([
      row({ role: "system", content: JSON.stringify(went) }),
    ])
    expect(nextRunNoticeOf(turn)).toEqual({
      reason: "turn_limit",
      openSteps: 2,
    })
  })

  it("reads no other row as one", () => {
    const of = (role: "user" | "system", content: string) =>
      nextRunNoticeOf({ role, content })
    expect(of("user", JSON.stringify(went))).toBeUndefined()
    expect(of("system", '{"event":"proposalDecision"}')).toBeUndefined()
    expect(of("system", "{not json")).toBeUndefined()
    expect(of("system", "plain words")).toBeUndefined()
  })
})

describe("scheduleNoticeOf", () => {
  const followup = {
    event: "scheduledFollowup",
    scheduledAction: "substrate.reamde.dev/core/scheduledaction/s1",
    label: "dinner",
    prompt: "Is dinner decided?",
    run: 1,
  }
  const completed = {
    event: "scheduledActionCompleted",
    scheduledAction: "substrate.reamde.dev/core/scheduledaction/s1",
    label: "dinner",
    state: "failed",
    outcome: "chatDeleted",
    ok: false,
    runs: 1,
    error: "the chat has been deleted",
  }

  it("names a follow-up by its label and what it asked", () => {
    const [turn] = transcriptOf([
      row({ role: "system", content: JSON.stringify(followup) }),
    ])
    const notice = scheduleNoticeOf(turn)
    expect(notice).toEqual({
      event: "scheduledFollowup",
      label: "dinner",
      scheduleId: "s1",
      prompt: "Is dinner decided?",
    })
    expect(scheduleWords(notice!)).toBe(
      "“dinner” came back to this chat: Is dinner decided?"
    )
  })

  it("says how a scheduled run ended, and why when it did not work", () => {
    const failed = scheduleNoticeOf({
      role: "system",
      content: JSON.stringify(completed),
    })
    expect(scheduleWords(failed!)).toBe(
      "“dinner” didn’t finish: the chat has been deleted"
    )
    const worked = scheduleNoticeOf({
      role: "system",
      content: JSON.stringify({ ...completed, ok: true, error: undefined }),
    })
    expect(scheduleWords(worked!)).toBe("“dinner” finished")
  })

  it("reads no other row as one", () => {
    const of = (role: "user" | "system", content: string) =>
      scheduleNoticeOf({ role, content })
    expect(of("user", JSON.stringify(followup))).toBeUndefined()
    expect(of("system", '{"event":"workContinued"}')).toBeUndefined()
    expect(of("system", "{not json")).toBeUndefined()
  })
})

describe("interactions", () => {
  it("names the interaction a settled ask landed, from the stamp", () => {
    const call: ToolCallView = {
      id: "c1",
      name: "ask",
      arguments: "{}",
      output: '{"id":"iabcdefghijk"}',
      ok: true,
      changes: [
        {
          seq: 9,
          op: "put",
          kind: "substrate.reamde.dev/llm/interaction",
          id: "iabcdefghijk",
        },
      ],
    }
    expect(interactionIdOf(call)).toBe("iabcdefghijk")
    expect(requestIdsOf(call)).toEqual([])
  })

  it("decodes the answered envelope, answers and all", () => {
    const notice = interactionNoticeOf({
      key: "k",
      role: "system",
      tools: [],
      content: JSON.stringify({
        event: "interactionAnswered",
        interaction: "substrate.reamde.dev/llm/interaction/iabcdefghijk",
        answers: [{ question: "color", selected: ["red"] }],
      }),
    })
    expect(notice).toEqual({
      interactionId: "iabcdefghijk",
      event: "interactionAnswered",
      answers: [{ question: "color", selected: ["red"] }],
    })
  })

  it("decodes a dismissal, and ignores other system rows", () => {
    const dismissed = interactionNoticeOf({
      key: "k",
      role: "system",
      tools: [],
      content: JSON.stringify({
        event: "interactionDismissed",
        interaction: "substrate.reamde.dev/llm/interaction/iabcdefghijk",
      }),
    })
    expect(dismissed?.event).toBe("interactionDismissed")
    expect(
      interactionNoticeOf({
        key: "k",
        role: "system",
        tools: [],
        content: '{"event":"proposalDecision"}',
      })
    ).toBeUndefined()
  })
})

describe("the live overlay", () => {
  const started = { id: "c1", name: "query", arguments: "{}" }

  it("opens an assistant turn for a delta and appends to it", () => {
    let live = pushDelta(EMPTY_OVERLAY, "Hel", 1)
    live = pushDelta(live, "lo", 2)
    expect(live.turns).toHaveLength(1)
    expect(live.turns[0]).toMatchObject({ role: "assistant", content: "Hello" })
  })

  it("settles a call by id, and the next delta starts a new turn", () => {
    let live = pushToolStart(EMPTY_OVERLAY, started, 1)
    live = settleTool(live, started, '{"records":[]}', true, 2)
    expect(live.turns[0].tools[0]).toMatchObject({ ok: true })
    expect(live.closed).toBe(true)
    live = pushDelta(live, "Done.", 3)
    expect(live.turns).toHaveLength(2)
  })

  it("gives an unclaimed finish a card of its own", () => {
    const live = settleTool(EMPTY_OVERLAY, started, "refused", false, 1)
    expect(live.turns).toHaveLength(1)
    expect(live.turns[0].tools[0]).toMatchObject({
      ok: false,
      output: "refused",
    })
  })
})

describe("summary turns", () => {
  const summary = (over: Record<string, unknown> = {}) =>
    row({
      role: "summary",
      content: "## Goal\nShip the report.",
      covers: { from: "m-first", through: "m-last" },
      tokensBefore: 180000,
      model: "claude-opus-5",
      promptTokens: 2000,
      completionTokens: 400,
      turn: 4,
      ...over,
    })

  it("gives a summary row its own turn, carrying what it folded", () => {
    const turns = transcriptOf([
      row({ role: "user", content: "hi", turn: 0 }),
      row({ role: "assistant", content: "hello", turn: 1 }),
      summary(),
    ])
    expect(turns.map((t) => t.role)).toEqual(["user", "assistant", "summary"])
    expect(turns[2]).toMatchObject({
      content: "## Goal\nShip the report.",
      tools: [],
      compaction: {
        from: "m-first",
        through: "m-last",
        tokensBefore: 180000,
        model: "claude-opus-5",
        promptTokens: 2000,
        completionTokens: 400,
      },
    })
  })

  it("never lets a summary join the assistant turn around it", () => {
    const turns = transcriptOf([
      row({
        role: "assistant",
        toolCalls: [call("c1", "query", "{}")],
        turn: 1,
      }),
      summary(),
      row({
        role: "tool",
        content: "{}",
        toolCallId: "c1",
        name: "query",
        turn: 2,
      }),
    ])
    // The tool row still finds its call across the summary, and the summary
    // stays a turn of its own.
    expect(turns.map((t) => t.role)).toEqual(["assistant", "summary"])
    expect(turns[0].tools[0].ok).toBe(true)
    expect(turns[1].tools).toEqual([])
  })

  it("reads a partial or malformed summary row without throwing", () => {
    expect(
      compactionOf(summary({ covers: "m1..m9", tokensBefore: "many" }))
    ).toEqual({
      from: undefined,
      through: undefined,
      tokensBefore: undefined,
      model: "claude-opus-5",
      promptTokens: 2000,
      completionTokens: 400,
    })
  })

  it("marks a live compaction and opens a new assistant turn after it", () => {
    let live = pushDelta(EMPTY_OVERLAY, "Let me look", 1)
    live = pushCompacted(live, { tokensBefore: 900, covered: 6 }, 2)
    live = pushDelta(live, "Done.", 3)
    expect(live.turns.map((t) => [t.role, t.content])).toEqual([
      ["assistant", "Let me look"],
      ["summary", ""],
      ["assistant", "Done."],
    ])
    expect(live.turns[1].compaction).toEqual({ tokensBefore: 900, covered: 6 })
  })

  it("opens a new turn for a tool call that starts after a compaction", () => {
    let live = pushCompacted(EMPTY_OVERLAY, {}, 1)
    live = pushToolStart(live, call("c1", "query", "{}"), 2)
    expect(live.turns.map((t) => t.role)).toEqual(["summary", "assistant"])
  })
})

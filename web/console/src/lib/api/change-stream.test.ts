// @vitest-environment jsdom
/** The connection a page's watches share, against a feed that answers as the
 * server does: one connection for every watch filtered by kinds, each reader
 * told every row of its kinds once whatever position it joined from, and none
 * held by a page nobody is looking at. */

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { HIDDEN_GRACE_MS, watchChanges, type WatchStatus } from "./changes"
import { forgetRecoveries, nothingSaved } from "./compacted"
import { getToken, setToken, setUnauthorizedHandler } from "./session"

const TASK = "~/tasks/task"
const MAIL = "~/messaging/email"
const UNIT = "substrate.reamde.dev/core/unit"

interface Row {
  seq: number
  kind: string
}

/** A changelog behind `fetch`: `write` commits a row and tells the open
 * connections whose kinds it matches. */
function feed(head = 0) {
  const rows: Row[] = []
  const state = {
    head,
    horizon: 0,
    generation: "g1",
    down: false,
    auth: true,
    tries: 0,
  }
  const unknown = new Set<string>()
  const open = new Set<Connection>()
  const watches: URLSearchParams[] = []
  const pages: URLSearchParams[] = []

  class Connection {
    kinds: string[]
    ctrl!: ReadableStreamDefaultController<Uint8Array>
    constructor(kinds: string[]) {
      this.kinds = kinds
    }
    line(value: unknown) {
      this.ctrl.enqueue(new TextEncoder().encode(JSON.stringify(value) + "\n"))
    }
    row(row: Row) {
      if (this.kinds.length && !this.kinds.includes(row.kind)) return
      this.line({ ...row, ts: "2026-12-26T10:00:00Z", op: "put" })
    }
  }
  const refusal = (status: number, code: string) =>
    Response.json({ error: { code, message: code } }, { status })

  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>((input, init) => {
      const asked = new URL(String(input), "http://x").searchParams
      state.tries++
      if (state.down) return Promise.reject(new TypeError("network"))
      const kinds = asked.getAll("kinds")
      if (!asked.has("watch")) {
        pages.push(asked)
        const newest = rows.filter((r) => kinds.includes(r.kind)).at(-1)
        return Promise.resolve(
          Response.json({
            changes: newest ? [newest] : [],
            head: state.head,
            generation: state.generation,
          })
        )
      }
      watches.push(asked)
      if (!state.auth) return Promise.resolve(refusal(401, "auth"))
      const from = asked.get("from")
      if (
        from !== null &&
        (Number(from) < state.horizon ||
          asked.get("generation") !== state.generation)
      )
        return Promise.resolve(refusal(410, "compacted"))
      const conn = new Connection(kinds)
      const at = from === null ? state.head : Number(from)
      const body = new ReadableStream<Uint8Array>({
        start(ctrl) {
          conn.ctrl = ctrl
          conn.line({ bookmark: at, generation: state.generation })
          if (kinds.some((k) => unknown.has(k))) {
            conn.line({ error: { code: "validation", message: "unknown" } })
            ctrl.close()
            return
          }
          open.add(conn)
          for (const row of rows) if (row.seq > at) conn.row(row)
          init?.signal?.addEventListener("abort", () => {
            open.delete(conn)
            ctrl.error(new DOMException("stopped", "AbortError"))
          })
        },
      })
      return Promise.resolve(new Response(body))
    })
  )
  return {
    state,
    unknown,
    open,
    watches,
    pages,
    write(kind: string) {
      const row = { seq: ++state.head, kind }
      rows.push(row)
      for (const conn of open) conn.row(row)
      return row.seq
    },
    /** Ends every open connection: with a terminal frame, or cleanly. */
    end(error?: { code: string; message: string }) {
      for (const conn of [...open]) {
        open.delete(conn)
        if (error) conn.line({ error })
        conn.ctrl.close()
      }
    },
  }
}

let keys = 0

function watch(
  kinds: string[],
  opts: { from?: number; generation?: string; q?: string } = {}
) {
  const heard: number[] = []
  const statuses: WatchStatus[] = []
  const compacted = vi.fn()
  const fail = vi.fn()
  const { q, ...position } = opts
  const handle = watchChanges({
    ...position,
    filter: { kinds, ...(q && { q }) },
    reader: { key: `reader ${++keys}`, drop: nothingSaved, fail },
    onRow: (row) => heard.push(row.seq),
    onStatus: (status) => statuses.push(status),
    onCompacted: compacted,
  })
  return { heard, statuses, compacted, fail, stop: () => handle.stop() }
}

const settle = (ms = 0) => vi.advanceTimersByTimeAsync(ms)

function look(visible: boolean) {
  Object.defineProperty(document, "hidden", {
    configurable: true,
    get: () => !visible,
  })
  document.dispatchEvent(new Event("visibilitychange"))
}

describe("the connection a page's watches share", () => {
  let open: { stop: () => void }[] = []
  const watching = (...args: Parameters<typeof watch>) => {
    const w = watch(...args)
    open.push(w)
    return w
  }

  beforeEach(() => vi.useFakeTimers())
  afterEach(async () => {
    for (const w of open) w.stop()
    open = []
    await settle()
    look(true)
    vi.useRealTimers()
    vi.unstubAllGlobals()
    setUnauthorizedHandler(null)
    forgetRecoveries()
  })

  it("serves watches of several kinds from one connection, each its own rows", async () => {
    const server = feed(5)
    const tasks = watching([TASK])
    const mail = watching([MAIL])
    const both = watching([TASK, MAIL], { from: 5, generation: "g1" })
    await settle()
    expect(server.watches).toHaveLength(1)
    expect(server.watches[0].getAll("kinds")).toEqual([MAIL, TASK])
    server.write(TASK)
    server.write(MAIL)
    server.write(UNIT)
    await settle()
    expect([tasks.heard, mail.heard, both.heard]).toEqual([[6], [7], [6, 7]])
    expect(tasks.statuses).toEqual(["connecting", "live"])
    expect(server.open.size).toBe(1)
  })

  it("asks for nothing when a watch of kinds already followed joins or leaves", async () => {
    const server = feed()
    watching([TASK, MAIL])
    await settle()
    const late = watching([MAIL])
    await settle()
    expect(late.statuses).toEqual(["connecting", "live"])
    late.stop()
    server.write(MAIL)
    await settle()
    expect(late.heard).toEqual([])
    expect(server.watches).toHaveLength(1)
  })

  it("tells a watch joining from an older position the rows it missed, and no other watch twice", async () => {
    const server = feed()
    const first = watching([TASK])
    await settle()
    server.write(TASK)
    server.write(TASK)
    await settle()
    const older = watching([TASK], { from: 1, generation: "g1" })
    await settle()
    server.write(TASK)
    await settle()
    expect(first.heard).toEqual([1, 2, 3])
    expect(older.heard).toEqual([2, 3])
    expect(first.statuses).toEqual(["connecting", "live"])
    expect(server.open.size).toBe(1)
  })

  it("drops the rows a watch ahead of the connection is past", async () => {
    const server = feed()
    server.write(TASK)
    server.write(TASK)
    const behind = watching([TASK], { from: 0, generation: "g1" })
    const ahead = watching([TASK], { from: 1, generation: "g1" })
    await settle()
    expect(behind.heard).toEqual([1, 2])
    expect(ahead.heard).toEqual([2])
  })

  it("moves an idle connection up to the head before another kind joins, and replays nothing", async () => {
    const server = feed()
    const units = watching([UNIT])
    await settle(60_000)
    for (let i = 0; i < 40; i++) server.write(MAIL)
    const mail = watching([MAIL])
    await settle()
    expect(server.pages).toHaveLength(1)
    expect(server.pages[0].getAll("kinds")).toEqual([UNIT])
    expect(server.watches[1].get("from")).toBe("40")
    server.write(UNIT)
    server.write(MAIL)
    await settle()
    expect(mail.heard).toEqual([42])
    expect(units.heard).toEqual([41])
  })

  it("keeps the older position when a row of the followed kinds is still on its way", async () => {
    const server = feed()
    const units = watching([UNIT])
    await settle(60_000)
    // Committed, and not delivered yet when the other kind joins.
    const [conn] = server.open
    server.open.clear()
    server.write(UNIT)
    server.open.add(conn)
    watching([MAIL])
    await settle()
    expect(server.watches[1].get("from")).toBe("0")
    expect(units.heard).toEqual([1])
  })

  it("starts a watch no later for another that joins before the connection answers", async () => {
    const server = feed(3)
    const tasks = watching([TASK])
    await Promise.resolve()
    await Promise.resolve()
    expect(server.watches).toHaveLength(1)
    watching([MAIL])
    server.write(TASK)
    await settle()
    expect(server.watches[1].get("from")).toBe("3")
    expect(tasks.heard).toEqual([4])
  })

  it("refuses a watch of another history that joins before the connection answers", async () => {
    const server = feed(60)
    server.state.generation = "g2"
    const tasks = watching([TASK])
    await Promise.resolve()
    await Promise.resolve()
    expect(server.watches).toHaveLength(1)
    const mail = watching([MAIL], { from: 50, generation: "g1" })
    await settle()
    expect(mail.compacted).toHaveBeenCalledOnce()
    expect(tasks.compacted).not.toHaveBeenCalled()
    server.write(TASK)
    await settle()
    expect(tasks.heard).toEqual([61])
    expect(server.watches.map((w) => w.get("from"))).not.toContain("50")
  })

  it("gives a watch of another history its own connection when the watch that opened one has left", async () => {
    const server = feed(60)
    server.state.generation = "g2"
    const first = watching([TASK], { from: 40, generation: "g2" })
    const head = watching([TASK])
    await Promise.resolve()
    await Promise.resolve()
    expect(server.watches).toHaveLength(1)
    first.stop()
    const old = watching([TASK], { from: 50, generation: "g1" })
    await settle()
    expect(old.compacted).toHaveBeenCalledOnce()
    server.write(TASK)
    await settle()
    expect(old.heard).toEqual([])
    expect(head.heard).toEqual([61])
    expect(head.compacted).not.toHaveBeenCalled()
  })

  it("stops asking for the kind of a watch that left at that kind's next row", async () => {
    const server = feed()
    watching([UNIT])
    const mail = watching([MAIL])
    await settle()
    mail.stop()
    for (let i = 0; i < 10; i++) {
      server.write(MAIL)
      await settle()
    }
    expect(server.watches).toHaveLength(2)
    expect(server.watches[1].getAll("kinds")).toEqual([UNIT])
  })

  it("gives a watch with any other filter a connection of its own", async () => {
    const server = feed()
    watching([TASK])
    watching([TASK], { q: "milk" })
    await settle()
    expect(server.open.size).toBe(2)
    expect(server.watches.map((w) => w.get("q"))).toEqual([null, "milk"])
  })

  it("stops only the watch whose kind the server refuses", async () => {
    const server = feed()
    server.unknown.add("gone.example.com/a/b")
    const tasks = watching([TASK])
    const gone = watching(["gone.example.com/a/b"])
    await settle()
    server.write(TASK)
    await settle()
    expect(gone.statuses.at(-1)).toBe("stopped")
    expect(tasks.statuses.at(-1)).toBe("live")
    expect(tasks.heard).toEqual([1])
    await settle(60_000)
    expect(server.watches).toHaveLength(3)
  })

  it("stops every watch at a failure the server names, and asks for nothing more", async () => {
    const server = feed()
    const tasks = watching([TASK])
    const mail = watching([MAIL])
    await settle()
    server.end({ code: "internal", message: "the read failed" })
    await settle(60_000)
    expect([tasks.statuses.at(-1), mail.statuses.at(-1)]).toEqual([
      "stopped",
      "stopped",
    ])
    expect(server.watches).toHaveLength(1)
  })

  it("resumes every watch after a dropped connection with one request", async () => {
    const server = feed()
    const tasks = watching([TASK])
    const mail = watching([MAIL])
    await settle()
    server.write(TASK)
    await settle()
    server.end()
    server.write(TASK)
    server.write(MAIL)
    await settle(3_000)
    expect(tasks.heard).toEqual([1, 2])
    expect(mail.heard).toEqual([3])
    expect(server.watches).toHaveLength(2)
    expect(server.watches[1].get("from")).toBe("1")
    expect(tasks.statuses).toEqual(["connecting", "live", "retrying", "live"])
  })

  it("refuses the watch behind the horizon alone, and lets it start over at the head", async () => {
    const server = feed()
    for (let i = 0; i < 9; i++) server.write(TASK)
    server.state.horizon = 5
    const ahead = watching([TASK], { from: 8, generation: "g1" })
    const behind = watching([TASK], { from: 2, generation: "g1" })
    await settle()
    expect(behind.compacted).toHaveBeenCalledOnce()
    expect(ahead.compacted).not.toHaveBeenCalled()
    expect(ahead.heard).toEqual([9])
    expect(server.watches.map((w) => w.get("from"))).toEqual(["2", "8"])
  })

  describe("while the page is hidden", () => {
    it("closes after the grace, keeps its status, and resumes where it was with one request", async () => {
      const server = feed()
      const tasks = watching([TASK])
      const mail = watching([MAIL])
      await settle()
      server.write(TASK)
      await settle()
      look(false)
      await settle(HIDDEN_GRACE_MS - 1)
      expect(server.open.size).toBe(1)
      await settle(1)
      expect(server.open.size).toBe(0)
      for (let i = 0; i < 3; i++) server.write(TASK)
      server.write(MAIL)
      await settle(3_600_000)
      expect(server.watches).toHaveLength(1)
      expect(tasks.heard).toEqual([1])
      look(true)
      await settle()
      expect(tasks.heard).toEqual([1, 2, 3, 4])
      expect(mail.heard).toEqual([5])
      expect(server.watches).toHaveLength(2)
      expect(server.watches[1].get("from")).toBe("1")
      expect(tasks.statuses).toEqual(["connecting", "live"])
    })

    it("keeps the connection through a look at another tab", async () => {
      const server = feed()
      watching([TASK])
      await settle()
      look(false)
      await settle(HIDDEN_GRACE_MS - 1)
      look(true)
      await settle(60_000)
      expect(server.watches).toHaveLength(1)
      expect(server.open.size).toBe(1)
    })

    it("holds no connection in a page that opened hidden, and misses nothing written after it did", async () => {
      const server = feed(3)
      look(false)
      const tasks = watching([TASK])
      await settle()
      expect(tasks.statuses.at(-1)).toBe("live")
      expect(server.open.size).toBe(0)
      server.write(TASK)
      await settle(60_000)
      look(true)
      await settle()
      expect(tasks.heard).toEqual([4])
    })

    it("does not retry a dropped connection until the page is shown", async () => {
      const server = feed()
      const tasks = watching([TASK])
      await settle()
      look(false)
      server.state.down = true
      server.end()
      await settle(60_000)
      const { tries } = server.state
      await settle(3_600_000)
      expect(server.state.tries).toBe(tries)
      server.state.down = false
      server.write(TASK)
      look(true)
      await settle()
      expect(tasks.heard).toEqual([1])
      expect(tasks.statuses.at(-1)).toBe("live")
    })

    it("recovers when its position was forgotten meanwhile", async () => {
      const server = feed()
      const tasks = watching([TASK])
      const mail = watching([MAIL])
      await settle()
      look(false)
      await settle(HIDDEN_GRACE_MS)
      for (let i = 0; i < 9; i++) server.write(TASK)
      server.state.horizon = 5
      look(true)
      await settle()
      for (const w of [tasks, mail]) {
        expect(w.statuses.at(-1)).toBe("compacted")
        expect(w.compacted).toHaveBeenCalledOnce()
        expect(w.fail).not.toHaveBeenCalled()
      }
      expect(server.watches).toHaveLength(2)
    })

    it("ends the session when its token was revoked meanwhile", async () => {
      setToken("substrate_tok_x")
      const expired = vi.fn()
      setUnauthorizedHandler(expired)
      const server = feed()
      const tasks = watching([TASK])
      const mail = watching([MAIL])
      await settle()
      look(false)
      await settle(HIDDEN_GRACE_MS)
      server.state.auth = false
      look(true)
      await settle(60_000)
      expect(expired).toHaveBeenCalledOnce()
      expect(getToken()).toBeNull()
      expect([tasks.statuses.at(-1), mail.statuses.at(-1)]).toEqual([
        "off",
        "off",
      ])
      expect(server.watches).toHaveLength(2)
    })
  })
})

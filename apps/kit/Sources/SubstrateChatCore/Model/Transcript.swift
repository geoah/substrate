import Foundation
import SubstrateCore

// The transcript as a reader sees it, folded out of the `llm/message` rows the
// loop wrote: a `user` row, an `assistant` row carrying prose and/or its
// dispatched `toolCalls`, and one `tool` row per dispatch keyed back by
// `toolCallId`, folded INTO the call that asked for it. Ported from the
// console's web/console/src/lib/api/transcript.ts, which is the spec.
//
// Pairing is by ID, never by name: one turn may dispatch the same tool twice.
// The same id keys the live stream's tool events, so a streaming card and the
// same card replayed off the rows are the same card.

/// One changelog entry a dispatch wrote, as the engine stamps it.
struct ChangeStamp: Codable, Hashable, Sendable {
    var seq: Int
    var op: String
    var kind: String
    var id: String
}

/// What a sub-agent call's child chain wrote, as the engine stamps it.
struct SubagentWrites: Codable, Hashable, Sendable {
    var thread: String?
    var records: Int
    var kinds: [String]
    var moreKinds: Int
}

/// One dispatched tool call, with whatever has settled about it so far.
struct ToolCall: Codable, Hashable, Sendable {
    var id: String
    /// The name the model saw: the agent's alias for the callable.
    var name: String
    /// The callable behind the name, in the actor spelling
    /// (`function:<authority>:<package>:<name>`, `agent:…`).
    var callable: String?
    var arguments: String
    /// Absent while the call runs.
    var output: String?
    var ok: Bool?
    /// Persisted rows only: the live stream carries no stamps.
    var changes: [ChangeStamp]?
    var subagentWrites: SubagentWrites?
    /// A background call's job (decision 0200): `working` until it ends, then
    /// `completed`, `failed` or `canceled`; nil on a call that held the loop.
    var job: String?
    /// The `turn` ordinal of the call's own `tool` row, as its stream events
    /// carry it; nil on a call read off the rows, which need none.
    var ordinal: Int?
    /// When the call's own dispatch started and ended, by the server's
    /// clock: its tool row's `ran`, or its events' `startedAt` and
    /// `finishedAt`. From a server older than those, the rows' own times
    /// stand in: the start of the row that asked for the call, and the
    /// call's own row. Nil where nothing the server wrote says it.
    var startedAt: Date?
    var finishedAt: Date?
    /// A background call's job, which its handle's times are not: the tool
    /// row's `job.startedAt` and `job.finishedAt`, or the job's own end
    /// event.
    var jobStartedAt: Date?
    var jobFinishedAt: Date?

    var running: Bool { ok == nil }
}

/// What a compaction folded, as far as its row or its live event says.
struct Compaction: Codable, Hashable, Sendable {
    var from: String?
    var through: String?
    var tokensBefore: Int?
    var covered: Int?
    var model: String?
}

/// One record a reply links, as the engine read it when the run settled
/// (`substrate.AgentMention`).
struct Mention: Codable, Hashable, Sendable {
    var kind: String
    var id: String
    /// The link's label as the model wrote it.
    var text: String
    /// No live record has this kind and id: the label stands alone.
    var missing = false
    /// Nothing the model saw in the run carried this record.
    var unread = false

    var path: String { "\(kind)/\(id)" }
}

struct Turn: Codable, Hashable, Sendable, Identifiable {
    enum Role: String, Codable, Hashable, Sendable { case user, assistant, system, summary }

    /// What the turn is drawn by, from its first streamed piece to its
    /// stored row and after: a stored turn's is its row's id, unless the
    /// turn was first seen on a stream in this conversation, when it keeps
    /// the id it was given then (`TurnFold`).
    var id: String
    /// The stored row's id; nil while the turn is only what a stream said.
    var row: String?
    /// The row's `turn` ordinal, unique in its thread: a stored row's own,
    /// and on a turn being streamed the one its `delta` and `reasoning`
    /// events carry, which its row will. Nil where no event has said it (a
    /// message just sent, a reply that is only tool calls so far).
    var ordinal: Int?
    var role: Role
    var content: String
    var tools: [ToolCall] = []
    /// On a system turn: what the decision wrote.
    var changes: [ChangeStamp]?
    /// On a user turn: the records it is about, the row's `contextRecords`.
    var contextRecords: [RecordReference]?
    var compaction: Compaction?
    /// On an assistant turn: the model's thinking, as the row keeps it or as
    /// the live `reasoning` events carry it.
    var reasoning: String?
    /// How long the model thought, first piece to last.
    var reasoningMillis: Int?
    /// On a live turn: when the first reasoning piece arrived.
    var reasoningStartedAt: Date?
    /// On a run's final assistant turn: the records the reply links.
    var mentions: [Mention]?
    /// On a live turn: the latest event was reasoning.
    var thinking = false
    /// On a live user turn: not yet confirmed by the server.
    var pending = false
    /// When the row was written; nil on a live turn.
    var createdAt: Date?
    /// On a stored assistant turn the model did not finish: how it was cut
    /// short, the row's `cutBy`. Absent from a server older than it.
    var cutBy: String?
    var modality: String?
}

// MARK: Reading rows

private func changes(of record: Record) -> [ChangeStamp]? {
    guard let raw = record["changes"]?.array else { return nil }
    let out = raw.compactMap { item -> ChangeStamp? in
        guard let seq = item["seq"]?.int, let kind = item["kind"]?.text, let id = item["id"]?.text else { return nil }
        return ChangeStamp(seq: seq, op: item["op"]?.string ?? "", kind: kind, id: id)
    }
    return out.isEmpty ? nil : out
}

/// The records a reply links, as its row or its run's result lists them;
/// an entry without a kind and an id is no link.
func mentions(_ raw: [JSONValue]?) -> [Mention]? {
    guard let raw else { return nil }
    let out = raw.compactMap { item -> Mention? in
        guard let kind = item["kind"]?.text, let id = item["id"]?.text else { return nil }
        return Mention(
            kind: kind, id: id, text: item["text"]?.text ?? id,
            missing: item["missing"]?.bool ?? false, unread: item["unread"]?.bool ?? false)
    }
    return out.isEmpty ? nil : out
}

/// A user row's `contextRecords`: the records the turn is about. The
/// engine's rendered block is the model's and is never shown.
func contextRecords(of record: Record) -> [RecordReference]? {
    guard let raw = record["contextRecords"]?.array else { return nil }
    let out = raw.compactMap { item -> RecordReference? in
        guard let kind = item["kind"]?.text, let id = item["id"]?.text else { return nil }
        return RecordReference(kind: kind, id: id)
    }
    return out.isEmpty ? nil : out
}

private func subagentWrites(of record: Record) -> SubagentWrites? {
    guard let raw = record["subagentWrites"]?.object, let records = raw["records"]?.int else { return nil }
    return SubagentWrites(
        thread: raw["thread"]?.referenceID,
        records: records,
        kinds: raw["kinds"]?.array?.compactMap(\.text) ?? [],
        moreKinds: raw["moreKinds"]?.int ?? 0)
}

/// A background call's job state, as its tool row carries it.
private func jobState(of record: Record) -> String? {
    record["job"]?["state"]?.text
}

/// An instant a row carries, in RFC 3339.
private func instant(_ value: JSONValue?) -> Date? {
    value?.string.flatMap(Timestamp.parse)
}

/// When a call ran, as its tool row says, onto the call: the row's `ran`,
/// else the row's own `createdAt` as when it ended; and the job's times.
private func stampTimes(of record: Record, on call: inout ToolCall) {
    if let ran = record["ran"] {
        call.startedAt = instant(ran["startedAt"]) ?? call.startedAt
        call.finishedAt = instant(ran["finishedAt"])
    } else {
        call.finishedAt = Timestamp.parse(record.createdAt)
    }
    call.jobStartedAt = instant(record["job"]?["startedAt"])
    call.jobFinishedAt = instant(record["job"]?["finishedAt"])
}

private func compaction(of record: Record) -> Compaction {
    let covers = record["covers"]?.object ?? [:]
    return Compaction(
        from: covers["from"]?.text, through: covers["through"]?.text,
        tokensBefore: record["tokensBefore"]?.int, model: record["model"]?.text)
}

/// Whether a tool row reports a failure. The row's `ok` decides where it
/// carries one; an older row has only its payload, and `{"error": …}` with
/// exactly that one key is the evidence.
func toolOK(_ record: Record) -> Bool {
    if let ok = record["ok"]?.bool { return ok }
    let content = record["content"]?.string?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
    guard content.hasPrefix("{"), let object = JSONValue.parse(content)?.object else { return true }
    return !(object.count == 1 && object["error"] != nil)
}

private func calls(of record: Record) -> [ToolCall] {
    guard let raw = record["toolCalls"]?.array else { return [] }
    return raw.compactMap { item in
        let id = item["id"]?.string ?? ""
        let name = item["name"]?.string ?? ""
        guard !id.isEmpty || !name.isEmpty else { return nil }
        return ToolCall(id: id, name: name, callable: item["callable"]?.text, arguments: item["arguments"]?.string ?? "")
    }
}

/// Folds rows in loop order into turns. The order is preserved and never
/// sorted: `turn` is the loop's counter and two rows of one turn are ordered
/// by creation.
func transcript(of messages: [Record]) -> [Turn] {
    var turns: [Turn] = []
    // Every unsettled call so far, by id → (turn index, call index).
    var pending: [String: (Int, Int)] = [:]
    // Every call so far, settled or not: a background job's end names its
    // call after the call's own row settled it.
    var located: [String: (Int, Int)] = [:]

    for record in messages {
        let role = record["role"]?.string ?? ""
        switch role {
        case "user", "assistant":
            var tools = role == "assistant" ? calls(of: record) : []
            // Until its own row says when it ran, a call started about when
            // the row that asked for it was written.
            let asked = Timestamp.parse(record.createdAt)
            for index in tools.indices { tools[index].startedAt = asked }
            let reasoning = role == "assistant" ? record["reasoning"]?.text : nil
            turns.append(
                Turn(
                    id: record.id, row: record.id, ordinal: record["turn"]?.int, role: role == "user" ? .user : .assistant,
                    content: record["content"]?.string ?? "", tools: tools,
                    contextRecords: role == "user" ? contextRecords(of: record) : nil,
                    reasoning: reasoning,
                    reasoningMillis: reasoning == nil ? nil : record["reasoningMillis"]?.int,
                    mentions: role == "assistant" ? mentions(record["mentions"]?.array) : nil,
                    createdAt: record.createdDate, cutBy: role == "assistant" ? record["cutBy"]?.string : nil,
                    modality: record["modality"]?.string))
            for (i, call) in tools.enumerated() where !call.id.isEmpty {
                pending[call.id] = (turns.count - 1, i)
                located[call.id] = (turns.count - 1, i)
            }
        case "summary":
            // The engine's fold of older turns; no model said it to the reader.
            turns.append(
                Turn(
                    id: record.id, row: record.id, ordinal: record["turn"]?.int, role: .summary, content: record["content"]?.string ?? "",
                    compaction: compaction(of: record), createdAt: record.createdDate))
        case "system":
            // The substrate's own turn: a decision, an answer or a background
            // job's end. Nothing dispatched it.
            let turn = Turn(
                id: record.id, row: record.id, ordinal: record["turn"]?.int, role: .system, content: record["content"]?.string ?? "",
                changes: changes(of: record), createdAt: record.createdDate)
            turns.append(turn)
            // A job's end settles its call a second time: the call's own row
            // keeps the handle it answered with, and the result is here.
            if let ended = jobNotice(turn), let (t, c) = located[ended.callID] {
                if let output = ended.output { turns[t].tools[c].output = output }
                turns[t].tools[c].ok = ended.ok
            }
        case "tool":
            let callID = record["toolCallId"]?.string ?? ""
            let output = record["content"]?.string ?? ""
            let callable = record["callable"]?.text
            if let (t, c) = pending[callID] {
                turns[t].tools[c].output = output
                turns[t].tools[c].ok = toolOK(record)
                turns[t].tools[c].changes = changes(of: record)
                if let wrote = subagentWrites(of: record) { turns[t].tools[c].subagentWrites = wrote }
                if turns[t].tools[c].callable == nil { turns[t].tools[c].callable = callable }
                turns[t].tools[c].job = jobState(of: record)
                stampTimes(of: record, on: &turns[t].tools[c])
                pending[callID] = nil
            } else {
                // An orphan: its call is not in this window. Its own turn,
                // rather than attributed to whichever assistant turn is last.
                var orphan = ToolCall(
                    id: callID, name: record["name"]?.string ?? "", callable: callable,
                    arguments: "", output: output, ok: toolOK(record),
                    changes: changes(of: record), subagentWrites: subagentWrites(of: record),
                    job: jobState(of: record))
                stampTimes(of: record, on: &orphan)
                turns.append(
                    Turn(
                        id: record.id, row: record.id, ordinal: record["turn"]?.int, role: .assistant, content: "",
                        tools: [orphan], createdAt: record.createdDate))
                if !callID.isEmpty { located[callID] = (turns.count - 1, 0) }
            }
        default:
            continue
        }
    }
    return turns
}

/// The `turn` ordinals the stored rows carry: what an attach already holds.
func persistedTurns(_ messages: [Record]) -> Set<Int> {
    Set(messages.compactMap { $0["turn"]?.int })
}

/// The newest ordinal the rows hold, or -1.
func newestTurn(_ messages: [Record]) -> Int {
    messages.compactMap { $0["turn"]?.int }.max() ?? -1
}

/// Whether an attach's replayed event is already a stored row. Set
/// membership, never a highest-turn cutoff: a resolution written while a
/// reply streams takes a later ordinal than the reply, and would hide it.
func isReplayed(_ event: AgentEvent, held: Set<Int>) -> Bool {
    guard let turn = event.turn else { return false }
    return held.contains(turn)
}

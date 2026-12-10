import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateDevice

#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// One line of an assistant turn, as the root folds it.
public enum AssistantEvent: Codable, Equatable, Sendable {
    /// The thread the turn opened.
    case thread(String)
    /// More of the answer.
    case delta(String)
    /// The assistant began a step of work: what it said before it is a
    /// paragraph of its own.
    case step
    /// A tool call began (`toolStarted`): `id` pairs it with its finish, since a
    /// turn may call the same tool twice. Like `.step`, it ends the paragraph
    /// the assistant was writing.
    case toolStarted(id: String, tool: String, callable: String?, argsSummary: String?, startedAt: Date?)
    /// A tool call ended (`toolFinished`), with what it answered, shortened.
    case toolFinished(id: String, tool: String, ok: Bool, outputPreview: String?, finishedAt: Date?)
    /// The turn settled: the whole reply, where the server gives it.
    case done(String?)
    /// It could not be asked, or the turn failed: why, in the app's words.
    case failed(String)
}

/// The app's own small client for the assistant: one chat turn in the
/// thread of its conversation, with the records it is about as context
/// (at most eight), read as an ndjson stream. A failure is an event said
/// in place. Nothing here sends a turn that ran a second time: the one
/// POST it repeats is one the server refused before it wrote anything.
enum Assistant {
    static let agent = TodayKinds.assistant
    static let contextLimit = 8
    /// The stream is silent between heartbeats; past this it is dead.
    static let quiet: TimeInterval = 75

    /// How many times, and how far apart, the message asked before is
    /// looked for: its row is written a moment after it is sent.
    static let lookups = 3
    static let lookupGap: UInt64 = 400_000_000

    /// - Parameter thread: the thread the message continues; nil opens one.
    static func body(message: String, context: [String], timezone: String, messageID: String, thread: String? = nil) -> JSONValue {
        var body: JSONObject = [
            "thread": .string(thread ?? ""), "message": .string(message), "messageId": .string(messageID), "timezone": .string(timezone),
        ]
        if !context.isEmpty { body["context"] = .array(context.prefix(contextLimit).map(JSONValue.string)) }
        return .object(body)
    }

    static func request(
        _ client: SubstrateClient, message: String, context: [String], timezone: String, messageID: String, thread: String? = nil,
        agent: String = TodayKinds.assistant
    ) throws -> URLRequest {
        try client.request(
            "POST", "api/v1/substrate.reamde.dev/core/agent/\(segment(agent))/chat",
            body: .jsonValue(body(message: message, context: context, timezone: timezone, messageID: messageID, thread: thread)),
            accept: "application/x-ndjson", timeout: quiet)
    }

    /// The thread a message the app sent is in, read from the message's
    /// own row, which the server writes under the id the app chose. Nil
    /// where it never arrived, or cannot be read.
    static func thread(of messageID: String, _ client: SubstrateClient) async -> String? {
        for attempt in 0 ..< lookups {
            if attempt > 0 { try? await Task.sleep(nanoseconds: lookupGap) }
            guard !Task.isCancelled else { return nil }
            if let record = try? await client.record(TodayKinds.message, messageID) { return record["thread"]?.referenceID }
        }
        return nil
    }

    /// One stream line as an event; nil for a heartbeat, a tool's result or
    /// anything this build does not name.
    static func parse(_ line: String) -> AssistantEvent? {
        guard let data = line.data(using: .utf8), let value = try? JSONValue(data: data), let kind = value["kind"]?.text else { return nil }
        switch kind {
        case "thread": return value["thread"]?.text.map(AssistantEvent.thread)
        case "delta": return value["text"]?.string.map(AssistantEvent.delta)
        case "toolStarted":
            let tool = value["tool"]?.text ?? ""
            let id = value["id"]?.text ?? ""
            guard !tool.isEmpty || !id.isEmpty else { return .step }
            return .toolStarted(
                id: id.isEmpty ? tool : id, tool: tool, callable: value["callable"]?.text.flatMap { $0.isEmpty ? nil : $0 },
                argsSummary: summary(ofArguments: value["args"]), startedAt: value["startedAt"]?.text.flatMap(Timestamp.parse))
        case "toolFinished":
            let tool = value["tool"]?.text ?? ""
            let id = value["id"]?.text ?? ""
            guard !tool.isEmpty || !id.isEmpty else { return nil }
            return .toolFinished(
                id: id.isEmpty ? tool : id, tool: tool, ok: value["ok"]?.bool ?? true, outputPreview: preview(ofOutput: value["output"]),
                finishedAt: value["finishedAt"]?.text.flatMap(Timestamp.parse))
        case "done":
            if let result = value["result"] {
                let status = result["status"]?.text
                if let status, status != "completed", status != "done", status != "ok", let reason = result["reason"]?.text {
                    return .failed("Moss stopped before it finished: \(reason)")
                }
                return .done(result["reply"]?.string)
            }
            if let text = value["text"]?.text { return .failed(text) }
            return .done(nil)
        // The server says why in `error`; a line with its words elsewhere is read too.
        case "error": return .failed(value["error"]?.text ?? value["text"]?.text ?? value["message"]?.text ?? "Moss could not answer.")
        case "lagged": return .failed("The answer fell behind. It is in Chat, under Moss.")
        default: return nil
        }
    }

    /// How long a tool call's arguments and its output are said in a step.
    static let argumentsLimit = 140
    static let outputLimit = 220

    /// The words of a text cut to `limit` characters at a word where it can
    /// be, with an ellipsis.
    static func cut(_ text: String, to limit: Int) -> String {
        let flat = text.split(whereSeparator: \.isWhitespace).joined(separator: " ")
        guard flat.count > limit else { return flat }
        let head = String(flat.prefix(limit))
        if let space = head.lastIndex(of: " "), head.distance(from: head.startIndex, to: space) > limit * 2 / 3 {
            return String(head[..<space]) + "…"
        }
        return head + "…"
    }

    /// A value as one short phrase: a string as it is, a list by its count of
    /// items or its first few, an object by its keys.
    private static func phrase(_ value: JSONValue) -> String {
        if let text = value.text { return text }
        if let array = value.array { return array.count == 1 ? phrase(array[0]) : "\(array.count) items" }
        if let object = value.object { return object.keys.sorted().joined(separator: "/") }
        return value.jsonText
    }

    /// Arguments as `key: value` pairs, in the order of their keys, joined,
    /// and cut. The wire sends them as JSON text; a text that is not JSON
    /// is said as it is.
    static func summary(ofArguments value: JSONValue?) -> String? {
        guard let value else { return nil }
        var object = value.object
        if object == nil, let text = value.text, let data = text.data(using: .utf8), let parsed = try? JSONValue(data: data) {
            if let found = parsed.object {
                object = found
            } else {
                return text.isEmpty ? nil : cut(text, to: argumentsLimit)
            }
        }
        guard let object else { return value.text.flatMap { $0.isEmpty ? nil : cut($0, to: argumentsLimit) } }
        let pairs = object.keys.sorted().compactMap { key -> String? in
            guard let item = object[key], item != .null else { return nil }
            return "\(key): \(phrase(item))"
        }
        return pairs.isEmpty ? nil : cut(pairs.joined(separator: ", "), to: argumentsLimit)
    }

    /// What a tool answered, flattened to one line and cut.
    static func preview(ofOutput value: JSONValue?) -> String? {
        guard let value else { return nil }
        let text = value.text ?? value.jsonText
        let flat = cut(text, to: outputLimit)
        return flat.isEmpty ? nil : flat
    }

    /// Asks, and yields the turn's events until it settles. Every way it
    /// can fail ends in one `.failed`.
    /// - Parameters:
    ///   - thread: the conversation's thread, which the message continues.
    ///   - after: with no thread, the id of what was last asked in the
    ///     conversation: the thread that message is in is continued.
    ///   - opening: with no thread still, the id the conversation's opening
    ///     message goes under (`ChatDoor.opening`). Where a message was
    ///     sent under it, on this device or another, its thread is
    ///     continued; where none was, this message is the opening and goes
    ///     under that id.
    static func ask(
        _ client: SubstrateClient, message: String, context: [String], timezone: String, messageID: String, thread: String? = nil,
        after: String? = nil, opening: String? = nil, agent: String = TodayKinds.assistant, app: String
    ) -> AsyncStream<AssistantEvent> {
        AsyncStream { continuation in
            let task = Task {
                do {
                    var thread = thread
                    if thread == nil, let after { thread = await Self.thread(of: after, client) }
                    var id = messageID
                    if thread == nil, let opening {
                        switch await Self.opened(opening, client) {
                        case let .thread(found): thread = found
                        case .none: id = opening
                        // Not known: the message goes as it always did, under its own id.
                        case .unknown: break
                        }
                    }
                    func send(_ thread: String?, _ id: String) async throws -> LineStream {
                        try await client.transport.lines(
                            for: request(client, message: message, context: context, timezone: timezone, messageID: id, thread: thread, agent: agent))
                    }
                    var lines = try await send(thread, id)
                    // The opening's id was taken between the read and the send: another device opened the conversation, or
                    // it was opened once and deleted. The server wrote nothing, so the message goes once more under its
                    // own id, into the thread the opening names where it still does.
                    if lines.head.statusCode == 409, let opening, id == opening {
                        for try await _ in lines.lines {}
                        if case let .thread(found) = await Self.opened(opening, client) { thread = found }
                        id = messageID
                        lines = try await send(thread, id)
                    }
                    // The thread is gone: the conversation opens a new one. The server refuses a thread it does not
                    // hold before it writes the message, so nothing ran and the same send is made once more.
                    if lines.head.statusCode == 404, thread != nil {
                        for try await _ in lines.lines {}
                        lines = try await send(nil, messageID)
                    }
                    guard lines.head.statusCode == 200 else {
                        var body = Data()
                        for try await line in lines.lines { body.append(contentsOf: line.utf8) }
                        throw SubstrateClient.failure(SubstrateClient.Response(data: body, response: lines.head))
                    }
                    var settled = false
                    for try await line in lines.lines {
                        guard let event = parse(line) else { continue }
                        continuation.yield(event)
                        if case .done = event { settled = true }
                        if case .failed = event { settled = true }
                        if settled { break }
                    }
                    if !settled { continuation.yield(.failed("The answer stopped before it was finished. It may be in Chat, under Moss.")) }
                } catch is CancellationError {
                } catch {
                    continuation.yield(.failed("Moss could not be reached. " + explain(error, app: app, server: client.server)))
                }
                continuation.finish()
            }
            continuation.onTermination = { _ in task.cancel() }
        }
    }

    /// The records that go with a question, by what it is about.
    static func context(_ subject: MossSubject, day: Day) -> [String] {
        switch subject {
        case let .task(id):
            guard let task = day.task(id) else { return [] }
            let attachments = prioritizedAttachments(day.attachments(forTarget: task.path)).map { Optional($0.path) }
            return uniqueContextPaths([task.path] + attachments)
        case let .project(id):
            guard let list = day.list(id) else { return [] }
            let attachments = prioritizedAttachments(day.attachments(forTarget: list.path)).map { Optional($0.path) }
            return uniqueContextPaths([list.path] + attachments)
        case let .person(path):
            return day.person(path) == nil ? [] : [path]
        // Computed recurring meeting occurrences are resolved server-side via
        // `window.Occurrence`, so the meeting record, its dossier, and any
        // non-skipped prep attachments ride directly in `context`.
        case let .meeting(id):
            guard let meeting = day.meeting(id) else { return [] }
            let attachments = prioritizedAttachments(day.attachments(for: meeting)).map { Optional($0.path) }
            return uniqueContextPaths([meeting.path, day.dossier(meeting)?.path] + attachments)
        case .update, .day:
            return []
        }
    }

    private static func prioritizedAttachments(_ attachments: [ContextAttachment]) -> [ContextAttachment] {
        let statusOrder: [ContextAttachment.Status: Int] = [
            .ready: 0, .running: 1, .requested: 2, .waiting: 3, .queued: 4, .error: 5, .skipped: 6,
        ]
        return attachments.filter { $0.status != .skipped }.sorted { lhs, rhs in
            let lRank = (statusOrder[lhs.status] ?? 9, -(lhs.updatedAt?.timeIntervalSince1970 ?? 0), lhs.id)
            let rRank = (statusOrder[rhs.status] ?? 9, -(rhs.updatedAt?.timeIntervalSince1970 ?? 0), rhs.id)
            return lRank < rRank
        }
    }

    private static func uniqueContextPaths(_ candidates: [String?]) -> [String] {
        var out: [String] = []
        var seen: Set<String> = []
        for candidate in candidates {
            guard let path = candidate?.trimmingCharacters(in: .whitespacesAndNewlines), !path.isEmpty else { continue }
            guard seen.insert(path).inserted else { continue }
            out.append(path)
            if out.count >= contextLimit { break }
        }
        return out
    }

    /// The message as it is sent: the owner's words, and for a meeting without
    /// a resolved record path, its name and time in words.
    static func message(_ subject: MossSubject, _ text: String, day: Day) -> String {
        (lead(subject, day: day) ?? "") + text
    }

    /// What stands before the owner's words where no record says what they
    /// are about: a meeting's name and time.
    static func lead(_ subject: MossSubject, day: Day) -> String? {
        guard context(subject, day: day).isEmpty else { return nil }
        guard case let .meeting(id) = subject, let meeting = day.meeting(id) else { return nil }
        return
            "About the meeting \"\(meeting.title)\" at \(Words.clock(meeting.start, day.calendar)) \(Words.day(meeting.start, now: day.now, day.calendar)): "
    }

    /// Whether a conversation was opened, read from its opening message.
    enum Opened: Equatable, Sendable {
        case thread(String)
        /// No message was sent under the opening's id.
        case none
        /// The row could not be read.
        case unknown
    }

    /// The thread a conversation is in, read from the message that opened
    /// it (`ChatDoor.opening`): that message was sent under an id every
    /// device makes the same way, and its row names its thread.
    static func opened(_ opening: String, _ client: SubstrateClient) async -> Opened {
        do {
            guard let record = try await client.record(TodayKinds.message, opening), record.deletedAt == nil,
                let thread = record["thread"]?.referenceID
            else { return .none }
            return .thread(thread)
        } catch {
            return .unknown
        }
    }
}

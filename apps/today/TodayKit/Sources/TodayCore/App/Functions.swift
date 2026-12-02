import Foundation
import SubstrateAPI
import SubstrateCore

#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// The app's client for a function call, beside its record and chat
/// clients: one POST that runs a function as the owner, and its failures
/// told apart by what each lets the caller conclude. A call is never sent
/// a second time here: whoever calls decides, since a function may have
/// run and still not answered.
enum Functions {
    /// What a function answered.
    struct Called: Equatable, Sendable {
        /// Its output, as it returned it; null where it returned nothing
        /// the app can read.
        var output: JSONValue
        /// How many effects it applied.
        var effects: Int
    }

    /// Why a call did not answer, by what it means for what was asked.
    enum Failure: Error, Equatable, Sendable {
        /// The function is not there (`not_found`): nothing ran.
        case missing(String)
        /// The function ran and failed (`function_failed`), in its own
        /// words: what it did before it failed is in those words alone.
        case failed(String)
        /// An earlier attempt under the same key has not answered yet
        /// (`conflict`, `first_attempt_running`): this request did not run.
        case running(String)
        /// An earlier attempt under the same key ran to its end, and what
        /// it answered was not kept (`conflict`, `first_attempt_landed`).
        case landed(String)
        /// The server refused the call before the function ran: its code
        /// and its words.
        case refused(code: String, String)
        /// No connection was made, as the device tells it. A read takes
        /// that as nothing read; a post does not take it as nothing sent
        /// (`outcome`).
        case unsent(String)
        /// Not known whether it ran: the call timed out, the connection
        /// dropped, or the server answered an error of its own.
        case unknown(String)

        /// The words to show for it.
        var words: String {
            switch self {
            case let .missing(words), let .failed(words), let .running(words), let .landed(words), let .refused(_, words), let .unsent(words),
                let .unknown(words):
                words
            }
        }
    }

    /// How long a call may take: a function has thirty seconds of its own,
    /// and a read is given up on sooner than a post.
    static let postTimeout: TimeInterval = 45
    static let readTimeout: TimeInterval = 20

    static func path(_ function: String) -> String { "api/v1/substrate.reamde.dev/core/function/\(segment(function))/call" }

    static func request(_ client: SubstrateClient, _ function: String, input: JSONObject, key: String?, timeout: TimeInterval) throws -> URLRequest {
        var request = try client.request("POST", path(function), body: .jsonValue(["input": .object(input)]), timeout: timeout)
        if let key { request.setValue(key, forHTTPHeaderField: "Idempotency-Key") }
        return request
    }

    /// Runs a function once.
    /// - Parameter key: the `Idempotency-Key` the attempt goes under.
    static func call(
        _ client: SubstrateClient, _ function: String, input: JSONObject, key: String? = nil, timeout: TimeInterval, app: String
    ) async -> Result<Called, Failure> {
        do {
            // Never sent again by the client itself: a busy server's answer is the caller's to act on.
            let response = try await client.send(request(client, function, input: input, key: key, timeout: timeout), retries: 0)
            let value = (try? JSONValue(data: response.data)) ?? .null
            return .success(Called(output: value["output"] ?? .null, effects: value["effects"]?.int ?? 0))
        } catch {
            return .failure(failure(error, app: app, server: client.server))
        }
    }

    /// One thrown error as what it means for the call.
    static func failure(_ error: any Error, app: String, server: URL?) -> Failure {
        let words = explain(error, app: app, server: server)
        if let refusal = error as? ServerError {
            switch refusal.code {
            case "not_found": return .missing(refusal.text)
            case "function_failed": return .failed(refusal.text)
            case "conflict":
                if refusal.reason == "first_attempt_running" || (refusal.reason == nil && refusal.message.contains("still running")) {
                    return .running(refusal.text)
                }
                if refusal.reason == "first_attempt_landed" { return .landed(refusal.text) }
                return .refused(code: refusal.code, refusal.text)
            default:
                // A 5xx of the server's own says nothing of whether the function ran.
                return refusal.status >= 500 ? .unknown(words) : .refused(code: refusal.code, refusal.text)
            }
        }
        if error is SessionExpired { return .refused(code: "auth", words) }
        if error is InsufficientScope { return .refused(code: "forbidden", words) }
        if let network = error as? URLError, unsent.contains(network.code) { return .unsent(words) }
        return .unknown(words)
    }

    /// The network errors that say no connection was made. A timeout and
    /// a dropped connection are not among them: the request may have
    /// arrived.
    static let unsent: Set<URLError.Code> = [
        .notConnectedToInternet, .cannotFindHost, .dnsLookupFailed, .cannotConnectToHost, .dataNotAllowed, .internationalRoamingOff,
    ]

    /// A function's own failure as a person reads it: the server's lead-in
    /// is dropped and its lines are one sentence after another.
    static func said(_ words: String) -> String {
        var text = words
        for lead in ["substrate: function body failed: ", "function body failed: "] where text.hasPrefix(lead) { text.removeFirst(lead.count) }
        let lines = text.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
        return lines.joined(separator: " ")
    }
}

// MARK: The chat provider's two functions

/// What a live read of a thread answered.
public enum ThreadRead: Codable, Equatable, Sendable {
    /// The messages after what was asked for, the oldest first, and
    /// whether there were more than the read took.
    case read([ThreadMessage], more: Bool)
    /// The provider has no live read (its function is not there): the
    /// thread cannot be read now, by this provider at all.
    case unavailable
    /// The message the read was made under is no longer there: the asked
    /// message, or the first message of the thread (the provider's
    /// `thread_not_found`). No read by it will answer again.
    case gone
    /// The read failed: why, in the app's words.
    case failed(String)
}

/// How a send ended, as the provider's answer lets the app say.
public enum PostOutcome: Codable, Equatable, Sendable {
    /// The provider answered that it posted: the message's id in its
    /// conversation and its own page, where the answer holds them.
    case sent(ts: String?, url: String?)
    /// It answered that it did not, or the message never left: why.
    case refused(String)
    /// Nobody knows: the message may have gone.
    case unknown(String)
    /// The call was never made: the app took the send back first, and
    /// why. Nothing went.
    case withdrawn(String)
}

extension Functions {
    /// How many messages a read takes.
    static let readLimit = 50
    /// How many a look for a reply that may have gone takes: the most the
    /// provider gives. It answers the newest ones after a message and
    /// takes no upper end, so what a read leaves out cannot be asked for
    /// again: a look that left any out did not see the reply's place.
    static let settleLimit = 100

    /// Reads a thread from its provider now: one conversation, one thread
    /// of it where the target names one, the messages after `after`.
    /// - Parameters:
    ///   - after: a message's id, or nil for the newest messages.
    ///   - message: the asked message's id, where the conversation itself
    ///     is read: what was said in a thread under that message after
    ///     `after` is answered with the rest. Without it a reply the asker
    ///     wrote in a thread under their own question is not seen. A read
    ///     of a thread reads all of it and names none.
    static func readThread(
        _ client: SubstrateClient, _ target: ReplyTarget, after: String?, message asked: String? = nil, limit: Int = readLimit, app: String
    ) async -> ThreadRead {
        var input: JSONObject = ["channel": .string(target.channel), "limit": .number(Decimal(limit))]
        if let thread = target.thread { input["threadTs"] = .string(thread) } else if let asked { input["message"] = .string(asked) }
        if let after { input["after"] = .string(after) }
        // One function, under one name. A function named `readthread` is another provider's, with another
        // contract: nothing else is called in this one's place.
        switch await call(client, target.readFunction, input: input, timeout: readTimeout, app: app) {
        case let .success(called):
            guard let messages = called.output["messages"]?.array else { return .failed("The thread came back in a shape \(app) cannot read.") }
            return .read(ThreadMessage.ordered(messages.compactMap(message)), more: called.output["more"]?.bool ?? false)
        case let .failure(failure):
            // The provider's own word for a message that is not there, however the server reports the failure
            // that carries it: as the function's, or as not found.
            if failure.words.contains(threadNotFound) { return .gone }
            // Only the server's own not-found for the function itself says the provider has no live read.
            if case .missing = failure { return .unavailable }
            return .failed(said(failure.words))
        }
    }

    /// The provider's code for a read made under a message its conversation
    /// does not hold: the asked message, or a thread's first.
    static let threadNotFound = "thread_not_found"

    /// One message of a read, tolerantly: one with no id is left out.
    static func message(_ value: JSONValue) -> ThreadMessage? {
        guard let ts = value["ts"]?.text, !ts.isEmpty else { return nil }
        let at = value["at"]?.text.flatMap(Timestamp.parse) ?? Double(ts).map { Date(timeIntervalSince1970: $0) } ?? .distantPast
        let name = value["user"]?["name"]?.text.flatMap(Advice.kept) ?? value["user"]?.text.flatMap(Advice.kept) ?? "Someone"
        return ThreadMessage(ts: ts, at: at, name: name, mine: value["mine"]?.bool ?? false, text: value["text"]?.text ?? "", raw: value["raw"]?.text)
    }

    /// How long, and how many times, a post waits for an earlier attempt
    /// under its key that the server says is still running.
    static let runningWait: TimeInterval = 2
    static let runningTries = 15
    /// How long past the instant its call could last be made a post still
    /// asks after an earlier attempt. The server releases the key of an
    /// attempt that failed, so asking again can run the function afresh:
    /// it is a post, and is held to the post's own time.
    static let runningMargin: TimeInterval = 10

    /// Posts one message as the owner, under the receipt's id as the
    /// idempotency key. Only the server's answer that an earlier attempt
    /// under that key is still running is tried again, under the same key;
    /// every other failure is what it is, since a function that failed is
    /// run afresh by a second call and would post twice.
    /// - Parameters:
    ///   - deadline: the instant past which nothing is asked again. The
    ///     wait before asking again is where an app may be suspended, and
    ///     the next attempt would otherwise go out whenever it ran again:
    ///     past the deadline the post ends in doubt instead.
    ///   - now: the clock the deadline is read by.
    static func post(
        _ client: SubstrateClient, _ target: ReplyTarget, text: String, key: String, app: String, until deadline: Date = .distantFuture,
        now: @Sendable () -> Date = { Date() }, wait: @Sendable (TimeInterval) async -> Bool
    ) async -> PostOutcome {
        var input: JSONObject = ["channel": .string(target.channel), "text": .string(text)]
        if let thread = target.thread { input["threadTs"] = .string(thread) }
        var tries = 0
        while true {
            switch await call(client, target.postFunction, input: input, key: key, timeout: postTimeout, app: app) {
            case let .success(called):
                return .sent(ts: called.output["ts"]?.text, url: called.output["permalink"]?.text.flatMap(AgentSession.address))
            case let .failure(.running(words)):
                tries += 1
                // The clock is read on both sides of the wait: before it, so nothing waits that would not ask;
                // after it, since the wait may have lasted as long as the app was away.
                guard tries < runningTries, now() <= deadline, await wait(runningWait), now() <= deadline else { return .unknown(said(words)) }
            case let .failure(failure):
                return outcome(failure)
            }
        }
    }

    /// The server's refusals that are made before a function runs: the
    /// function is not there, the token may not call it or has ended, the
    /// request is no request, the caller is asked to slow down.
    static let beforeItRan: Set<String> = ["forbidden", "auth", "bad_request", "rate_limited"]

    /// A failed post as how the send ended. Two answers alone mean nothing
    /// went: the provider's own refusal, which names Slack's code after
    /// "refused:", and the server's refusal of the call before the
    /// function ran. Everything else is in doubt, since the message may
    /// have gone: a function that failed any other way may have posted
    /// first; a `validation` that is not of the input, and any refusal
    /// the server makes of what a function did, come after it ran; and no
    /// failure of the connection says the request stayed on the device,
    /// "not connected" included.
    static func outcome(_ failure: Failure) -> PostOutcome {
        switch failure {
        case let .failed(words): words.contains("refused:") ? .refused(said(words)) : .unknown(said(words))
        case let .missing(words): .refused(said(words))
        case let .refused(code, words):
            beforeItRan.contains(code) || (code == "validation" && words.contains("input:")) ? .refused(said(words)) : .unknown(said(words))
        case let .running(words), let .landed(words), let .unsent(words), let .unknown(words): .unknown(said(words))
        }
    }
}

import Foundation
import SubstrateCore
import SubstrateDevice

#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// The chat provider's two functions as the finished ones answer, over one
/// conversation a test fills. It stands where the server stands, so a test
/// sees what the app would be shown by the input the app really sent, and
/// not by an answer scripted to suit it.
///
/// The read (`slack/readmessages`): `channel`; `threadTs` reads one thread;
/// without it the conversation's own messages are read, and with `message`
/// the replies in that message's thread too; `after` leaves out what is not
/// later; `limit` (30, at most 100) keeps the newest and says `more`.
/// Messages come oldest first, each `{ts, at, user, mine, text, raw}`, with
/// `threadTs` on one in a thread. A reply also sent to the conversation is
/// answered by both of a read's parts, so twice. A `threadTs` or a
/// `message` the conversation does not hold fails with the provider's
/// `thread_not_found`.
final class FakeChat: HTTPTransport, @unchecked Sendable {
    static let readPath = "/api/v1/substrate.reamde.dev/core/function/providers.substrate.reamde.dev%2Fslack%2Freadmessages/call"
    static let postPath = "/api/v1/substrate.reamde.dev/core/function/providers.substrate.reamde.dev%2Fslack%2Fpostmessage/call"

    struct Said: Sendable {
        var ts: String
        var name: String
        /// As it reads: tags and links as names.
        var text: String
        /// As the provider holds it, where that is another text.
        var raw: String?
        var mine = false
        /// The first message of the thread it is in; nil at the top level.
        var thread: String?
        /// A reply in a thread that was also sent to the conversation.
        var broadcast = false
    }

    /// How a post ends, one for each post in turn; past them, it posts.
    enum Post: Sendable {
        case posts
        /// It posts, and the answer never reaches the device.
        case postsUnheard
        /// Nothing is posted, and nothing is heard.
        case lost
        /// An earlier attempt under the key is still running.
        case running
        /// The provider refused: its code.
        case refused(String)
    }

    private let lock = NSLock()
    private var held: [Said] = []
    private var gone: Set<String> = []
    private var readInputs: [JSONValue] = []
    private var postRequests: [URLRequest] = []
    private var script: [Post] = []
    private var serial = 0
    private var others: [String] = []
    /// Whether a message that is not there is said as the function's failure (500) or as the server's not-found (404).
    var missingIsNotFound = false
    /// How the provider keeps a posted text, and how it reads: nil keeps both as typed.
    var stores: (@Sendable (String) -> (text: String, raw: String))?
    /// Run while a post is with the provider, before it answers: where a test lets time pass.
    var whilePosting: (@Sendable () -> Void)?

    /// What the conversation holds, the oldest first.
    var messages: [Said] { lock.withLock { held } }
    /// The input of every read, in order.
    var reads: [JSONValue] { lock.withLock { readInputs } }
    /// Every post asked for, in order, whatever became of it.
    var posts: [URLRequest] { lock.withLock { postRequests } }
    /// The paths asked for that are neither of the two functions.
    var strays: [String] { lock.withLock { others } }

    func say(_ said: Said) { lock.withLock { held.append(said) } }

    /// The message is deleted: nothing answers it, and a read that names it fails.
    func delete(_ ts: String) {
        lock.withLock {
            held.removeAll { $0.ts == ts }
            gone.insert(ts)
        }
    }

    func next(_ posts: Post...) { lock.withLock { script += posts } }

    func data(for request: URLRequest) async throws -> (Data, HTTPURLResponse) {
        guard let url = request.url else { throw URLError(.badURL) }
        let path = URLComponents(url: url, resolvingAgainstBaseURL: false)?.percentEncodedPath ?? url.path
        let input = (try? JSONValue(data: request.httpBody ?? Data()))?["input"] ?? .null
        let (status, body): (Int, String)
        switch path {
        case Self.readPath: (status, body) = read(input)
        case Self.postPath: (status, body) = try post(input, request)
        default:
            lock.withLock { others.append(path) }
            (status, body) = (404, #"{"error":{"code":"not_found","message":"no route \#(path)"}}"#)
        }
        return (Data(body.utf8), HTTPURLResponse(url: url, statusCode: status, httpVersion: "HTTP/1.1", headerFields: [:])!)
    }

    private static func older(_ a: String, _ b: String) -> Bool { (Decimal(string: a) ?? 0) < (Decimal(string: b) ?? 0) }

    private func read(_ input: JSONValue) -> (Int, String) {
        lock.lock()
        defer { lock.unlock() }
        readInputs.append(input)
        var found: [Said]
        if let thread = input["threadTs"]?.text {
            guard held.contains(where: { $0.ts == thread }) else { return missing() }
            found = held.filter { $0.ts == thread || $0.thread == thread }
        } else {
            found = held.filter { $0.thread == nil || $0.thread == $0.ts || $0.broadcast }
            if let message = input["message"]?.text {
                guard held.contains(where: { $0.ts == message }) else { return missing() }
                // The second part of the read: a reply also sent to the conversation is in both.
                found += held.filter { $0.thread == message && $0.ts != message }
            }
        }
        if let after = input["after"]?.text { found = found.filter { Self.older(after, $0.ts) } }
        found.sort { Self.older($0.ts, $1.ts) }
        let limit = min(max(input["limit"]?.int ?? 30, 1), 100)
        let more = found.count > limit
        let said = found.suffix(limit).map { message -> String in
            let at = Timestamp.format(Date(timeIntervalSince1970: Double(message.ts) ?? 0), precision: .seconds)
            var value: JSONObject = [
                "ts": .string(message.ts), "at": .string(at), "user": ["id": .string(message.mine ? "U0OWNER" : "U0OTHER"), "name": .string(message.name)],
                "mine": .bool(message.mine), "text": .string(message.text), "raw": .string(message.raw ?? message.text),
            ]
            if let thread = message.thread { value["threadTs"] = .string(thread) }
            return JSONValue.object(value).jsonText
        }
        return (200, #"{"output":{"messages":[\#(said.joined(separator: ","))],"through":"2026-11-19T11:30:00Z","more":\#(more)},"effects":0}"#)
    }

    private func missing() -> (Int, String) {
        let words = #"Slack cannot find the message this was asked about.\nslack conversations.replies refused: thread_not_found"#
        if missingIsNotFound { return (404, #"{"error":{"code":"not_found","message":"\#(words)"}}"#) }
        return (500, #"{"error":{"code":"function_failed","message":"substrate: function body failed: \#(words)"}}"#)
    }

    private func post(_ input: JSONValue, _ request: URLRequest) throws -> (Int, String) {
        whilePosting?()
        lock.lock()
        defer { lock.unlock() }
        postRequests.append(request)
        let step = script.isEmpty ? Post.posts : script.removeFirst()
        switch step {
        case .lost:
            throw URLError(.timedOut)
        case .running:
            return (409, #"{"error":{"code":"conflict","reason":"first_attempt_running","message":"the first request is still running"}}"#)
        case let .refused(code):
            return (500, #"{"error":{"code":"function_failed","message":"substrate: function body failed: slack chat.postMessage refused: \#(code)"}}"#)
        case .posts, .postsUnheard:
            serial += 1
            let newest = held.map(\.ts).max(by: Self.older).flatMap { Double($0) } ?? 1_795_000_000
            let ts = "\(Int(newest) + 1).\(String(format: "%06d", serial))"
            let typed = input["text"]?.text ?? ""
            let kept: (text: String, raw: String) = stores?(typed) ?? (typed, typed)
            held.append(Said(ts: ts, name: "You", text: kept.text, raw: kept.raw, mine: true, thread: input["threadTs"]?.text))
            if case .postsUnheard = step { throw URLError(.timedOut) }
            let channel = input["channel"]?.text ?? ""
            let link = "https://example.slack.com/archives/\(channel)/p\(ts.replacingOccurrences(of: ".", with: ""))"
            return (200, #"{"output":{"channel":"\#(channel)","ts":"\#(ts)","permalink":"\#(link)"},"effects":0}"#)
        }
    }
}

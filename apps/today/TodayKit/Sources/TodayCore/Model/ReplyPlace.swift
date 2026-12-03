import Foundation
import SubstrateCore

/// Where the record a task was made from stands at its provider, as much
/// as a reply to it needs: read once from the record, the conversation it
/// names and the first message of its thread, and kept on the device as
/// the record's page is (`SourcePage`). Only a chat message has one.
public struct ReplyPlace: Codable, Equatable, Hashable, Sendable {
    public enum Kind: String, Codable, Hashable, Sendable {
        case channel
        /// A conversation of two.
        case direct
        /// A direct conversation of several.
        case group
    }

    /// The provider's package, which holds the functions that post and
    /// read: `providers.substrate.reamde.dev/slack`.
    public var provider: String
    /// The conversation's id at the provider: Slack's C…, G… or D….
    public var conversation: String
    /// The message's own id in its conversation.
    public var ts: String
    /// The first message of the thread the message is in, which is its
    /// own where it started one. Nil outside a thread.
    public var thread: String?
    public var kind: Kind
    /// A channel's name, "#launch". Nil for a direct conversation, and for
    /// a channel whose name is not known.
    public var name: String?

    public init(provider: String, conversation: String, ts: String, thread: String? = nil, kind: Kind, name: String? = nil) {
        self.provider = provider
        self.conversation = conversation
        self.ts = ts
        self.thread = thread
        self.kind = kind
        self.name = name
    }

    /// The thread a reply goes into. A reply to a message in a thread, and
    /// to any message in a channel, goes in its thread; a direct message
    /// outside a thread is answered in the conversation.
    public var replyThread: String? {
        switch kind {
        case .channel: thread ?? ts
        case .direct, .group: thread
        }
    }
}

/// Where a reply goes, composed in code from the record a task was made
/// from and never from a model's words: the provider, the conversation,
/// the thread, and the same in words, which the owner reads before Send.
public struct ReplyTarget: Codable, Equatable, Hashable, Sendable {
    public var provider: String
    public var channel: String
    /// Nil posts in the conversation itself.
    public var thread: String?
    /// The asked message's own id, where the reply goes into the
    /// conversation and not into a thread. A read of the conversation
    /// alone does not see a thread somebody opened under that message, so
    /// the read made as the row opens and the one at the moment of sending
    /// name it, and the provider answers what was said under it too. Nil
    /// where the reply goes into a thread, which is read whole, and on the
    /// target a reply that may have gone is looked for by: that reply went
    /// into the conversation, and a look that named an ask since deleted
    /// would fail for ever.
    public var message: String?
    /// "To Lena, direct message", "To Lena, as a reply under their
    /// message", "In the thread in #launch".
    public var words: String

    public init(provider: String, channel: String, thread: String? = nil, message: String? = nil, words: String) {
        self.provider = provider
        self.channel = channel
        self.thread = thread
        self.message = message
        self.words = words
    }

    /// - Parameter person: who the reply is to, as a sentence names them,
    ///   where that is known: the one who asked.
    public init(_ place: ReplyPlace, person: String? = nil) {
        self.init(
            provider: place.provider, channel: place.conversation, thread: place.replyThread, message: place.replyThread == nil ? place.ts : nil,
            words: ReplyTarget.words(place, person: person))
    }

    /// Where a reply to a message goes, as the owner reads it.
    public static func words(_ place: ReplyPlace, person: String? = nil) -> String {
        let threaded = place.replyThread != nil
        switch place.kind {
        case .channel:
            return "In the thread in \(place.name ?? "its channel")"
        case .direct:
            // A reply inside a conversation of two goes under the message it answers: said so, and not as a
            // thread of direct messages. Nobody's pronoun is known: "their message".
            if let person { return threaded ? "To \(person), as a reply under their message" : "To \(person), direct message" }
            return threaded ? "In the direct message, as a reply under the message" : "In the direct message"
        case .group:
            return threaded ? "In the group message, as a reply under the message" : "In the group message"
        }
    }

    /// The provider's function that posts a message, and the one that
    /// reads a thread live. The today package names neither: the app is
    /// what knows which function of which provider does it.
    public var postFunction: String { ReplyTarget.postFunction(provider) }
    public var readFunction: String { ReplyTarget.readFunction(provider) }
    /// The live read, as a list of the one name it has (`readFunction`).
    public var readFunctions: [String] { ReplyTarget.readFunctions(provider) }

    public static func postFunction(_ provider: String) -> String { "\(provider)/postmessage" }

    /// The live read: `readmessages`, and no other name. A function named
    /// `readthread`, the name the design first gave it, is another
    /// provider's with another contract: it is neither looked for nor
    /// called, whatever a repository holds.
    public static func readFunction(_ provider: String) -> String { "\(provider)/readmessages" }
    public static func readFunctions(_ provider: String) -> [String] { [readFunction(provider)] }

    /// What a receipt keeps of where it went (`today/receipt.target`).
    public var json: JSONValue { json(after: nil) }

    /// The same, with the message it went after: the newest one there the
    /// owner had been shown when they pressed Send, by its id.
    public func json(after: String?) -> JSONValue {
        var out: JSONObject = ["provider": .string(provider), "channel": .string(channel)]
        if let thread { out["thread"] = .string(thread) }
        if let after { out["after"] = .string(after) }
        return .object(out)
    }
}

/// How the place of a record at its provider is read, for a reply. Only a
/// Slack message has one today; a mail, an issue and a transcript take no
/// reply through a function.
public enum ReplyPlaces {
    /// The functions the app calls to answer, for every provider it knows
    /// how to answer through: what discovery looks for.
    public static let providers = ["providers.substrate.reamde.dev/slack"]
    public static var functions: [String] { providers.flatMap { [ReplyTarget.postFunction($0)] + ReplyTarget.readFunctions($0) } }

    /// Whether a record of this kind may have a place a reply goes to.
    public static func takesReply(kind: String) -> Bool { provider(ofKind: kind) != nil }

    public static func takesReply(_ path: String) -> Bool { RecordReference(path: path).map { takesReply(kind: $0.kind) } ?? false }

    /// The provider whose message a kind is: its package.
    static func provider(ofKind kind: String) -> String? {
        guard SourcePages.isSlackMessage(kind), let reference = KindReference(kind) else { return nil }
        let package = "\(reference.authority)/\(reference.package)"
        return providers.contains(package) ? package : nil
    }

    /// The records read beside a message for its place: its conversation,
    /// and the first message of its thread where that is another message.
    public static func related(_ record: Record) -> [String] {
        guard takesReply(kind: record.kind) else { return [] }
        var out = [record["channel"]?.referencePath].compactMap { $0 }
        if let parent = record["parent"]?.referencePath, parent != "\(record.kind)/\(record.id)" { out.append(parent) }
        return out
    }

    /// The place of a message, or nil where a reply cannot be addressed:
    /// the conversation's id is not known, what the conversation is cannot
    /// be told, or the message is in a thread whose first message is not
    /// known.
    public static func place(of record: Record, with related: [String: Record] = [:]) -> ReplyPlace? {
        guard let provider = provider(ofKind: record.kind), let ts = record["ts"]?.text, isTS(ts) else { return nil }
        let conversation = record["channel"]?.referencePath.flatMap { related[$0] }
        guard let id = conversation?["conversationId"]?.text, !id.isEmpty else { return nil }
        // What the conversation is decides whether a reply goes under the message or beside it. Taken for a
        // channel, a direct message would be answered in a thread nobody opened: one that cannot be told has
        // no place, and its words are copied.
        guard let kind = kind(of: record, in: conversation, id: id) else { return nil }
        var thread: String?
        if let parent = record["parent"]?.referencePath {
            if parent == "\(record.kind)/\(record.id)" {
                thread = ts
            } else if let first = related[parent]?["ts"]?.text, isTS(first) {
                thread = first
            } else if let named = threadInPermalink(record) {
                // The first message is not mirrored yet. The provider composes the message's address from the same
                // thread it names, so the address says it.
                thread = named
            } else {
                return nil
            }
        } else if let named = threadInPermalink(record) {
            // No parent on the record at all: the address is then the one thing that says the message is in a thread.
            thread = named
        }
        return ReplyPlace(
            provider: provider, conversation: id, ts: ts, thread: thread, kind: kind,
            name: kind == .channel ? SourcePages.slackGroup(record, with: related) : nil)
    }

    /// What a conversation is: by Slack's word for it on the message, else
    /// by what the conversation's own record says, else by its id, which
    /// starts with D for a conversation of two and G for one of several.
    /// Nil where none of them says: any other id is a channel's in most
    /// workspaces, which is no ground to answer under a message.
    static func kind(of record: Record, in conversation: Record?, id: String) -> ReplyPlace.Kind? {
        for type in [record["channelType"]?.text, conversation?["channelType"]?.text] {
            switch type?.lowercased() {
            case "im": return .direct
            case "mpim": return .group
            case "channel", "group": return .channel
            default: continue
            }
        }
        if conversation?["isIm"]?.bool == true { return .direct }
        if conversation?["isMpim"]?.bool == true { return .group }
        // A private channel of the old kind is `isGroup`, with a G id of its own.
        if conversation?["isChannel"]?.bool == true || conversation?["isGroup"]?.bool == true { return .channel }
        switch id.first {
        case "D": return .direct
        case "G": return .group
        default: return nil
        }
    }

    /// A message's id in its conversation, as Slack writes one: seconds, a dot, six digits.
    static func isTS(_ text: String) -> Bool {
        let parts = text.split(separator: ".", omittingEmptySubsequences: false)
        return parts.count == 2 && !parts[0].isEmpty && !parts[1].isEmpty && parts.allSatisfy { $0.allSatisfy(\.isNumber) }
    }

    /// The thread a message's own address names (`?thread_ts=`), where
    /// that is a message's id.
    static func threadInPermalink(_ record: Record) -> String? {
        guard let text = record["permalink"]?.text, let parts = URLComponents(string: text) else { return nil }
        return parts.queryItems?.first { $0.name == "thread_ts" }?.value.flatMap { isTS($0) ? $0 : nil }
    }
}

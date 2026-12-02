import Foundation
import SubstrateCore

/// What was sent from Today in the owner's name: a `today/receipt` (today
/// 8), written by the app alone under an id the device chose, which is
/// also the key its send goes out under. It is kept before the message
/// leaves and settled after, so a send is never without a record of it.
public struct Receipt: Equatable, Sendable, Identifiable {
    public enum State: String, Codable, Hashable, Sendable {
        /// Kept, and the message is on its way or was never heard of again.
        case sending
        /// The provider answered that it posted.
        case sent
        /// The provider answered that it did not, or the owner said so.
        case refused
        /// The call timed out, failed on the way or answered a server
        /// error: the message may have gone.
        case unknown

        /// How much a state says, which is the one way a receipt moves:
        /// from on its way, to in doubt, to known not to have gone, to
        /// sent. A write that would say less than the record does is not
        /// made, so `sent` is never changed again, and two devices that
        /// disagree end where the one that knows more says.
        var rank: Int {
            switch self {
            case .sending: 0
            case .unknown: 1
            case .refused: 2
            case .sent: 3
            }
        }
    }

    public var id: String
    /// The task's id; nil where the receipt has outlived it.
    public var task: String?
    public var act: String
    /// Where it went, in words, as the owner read it before Send.
    public var to: String?
    public var text: String
    /// Where it went, for a provider: its name, the conversation's id and
    /// the thread's first message.
    public var provider: String?
    public var channel: String?
    public var thread: String?
    /// The newest message where it went that the owner had been shown
    /// when they pressed Send, by its id at the provider: the read at the
    /// moment of sending found nothing later, so it is also where the
    /// thread ended before this went. The reply is looked for strictly
    /// after it (`target.after`).
    public var after: String?
    public var state: State
    /// The posted message's id in its conversation, once sent.
    public var ts: String?
    /// The posted message's own page.
    public var url: String?
    /// How it was approved: `send`.
    public var approved: String?
    /// Why it did not go, or why nobody knows.
    public var error: String?
    /// What its result says beside the message: "You said it went.",
    /// where it was settled as sent by the owner's own word and by no
    /// answer of the provider's (`result.note`).
    public var note: String?
    /// When Send was pressed.
    public var at: Date
    public var version: Int

    public var path: String { "\(TodayKinds.receipt)/\(id)" }

    /// How the `error` of a receipt starts where the app took its send
    /// back before the post was made: nothing went, by the app's own hand.
    public static let withdrew = "Withdrawn before anything was sent."

    /// The `result.note` of a receipt settled as sent by the owner's word.
    public static let saidWent = "You said it went."
    /// The `error` of a receipt settled as not sent by the owner's word.
    public static let saidNotGone = "You said it did not go."

    init?(_ record: Record) {
        guard record.kind == TodayKinds.receipt else { return nil }
        id = record.id
        task = record["task"]?.referenceID
        act = record["act"]?.text ?? "reply"
        to = record["to"]?.text.flatMap(Advice.kept)
        text = record["text"]?.text ?? ""
        let target = record["target"]
        provider = target?["provider"]?.text
        channel = target?["channel"]?.text
        thread = target?["thread"]?.text.flatMap(Advice.kept)
        after = target?["after"]?.text.flatMap(Advice.kept)
        // A state this build does not know is read as in doubt: that blocks a second send and closes nothing.
        state = record["state"]?.text.flatMap(State.init(rawValue:)) ?? .unknown
        ts = record["result"]?["ts"]?.text
        url = record["url"]?.text.flatMap(AgentSession.address) ?? record["result"]?["permalink"]?.text.flatMap(AgentSession.address)
        approved = record["approved"]?.text
        error = record["error"]?.text.flatMap(Advice.kept)
        note = record["result"]?["note"]?.text.flatMap(Advice.kept)
        at = record["at"]?.text.flatMap(Timestamp.parse) ?? (record.createdDate == .distantPast ? record.updatedDate : record.createdDate)
        version = record.version
    }

    /// Whether its thread can be looked in for it: the receipt says where
    /// it went and after which message.
    public var looks: Bool { provider != nil && channel != nil && after != nil }

    /// Whether a message read from the thread is this receipt's: the
    /// owner's own, strictly after the message the thread ended with
    /// before it went, with the same words. The words are the message's
    /// as it reads or as the provider holds it, whichever is the typed
    /// one: a link written with a label reads as the label alone, and an
    /// address the provider linked itself is held with more than was
    /// typed. The order is the provider's, by its own ids, and no clock is
    /// read: the receipt's time is the device's, which may be minutes off
    /// the provider's, and a message of the same words from before the
    /// send is not this one.
    func isMine(_ message: ThreadMessage) -> Bool {
        guard mayBeMine(message) else { return false }
        return Receipt.sameWords(message.text, text) || message.raw.map { Receipt.sameWords($0, text) } ?? false
    }

    /// Whether a message may be this receipt's whatever its words say: the
    /// owner's own, strictly after the message the thread ended with
    /// before it went. What a provider gives back is not always what was
    /// typed (a picture is stored by its name, a tag by an id), so one of
    /// these that is not the receipt's by its words is never proof that
    /// the reply did not go.
    func mayBeMine(_ message: ThreadMessage) -> Bool {
        guard message.mine, let after else { return false }
        return ReplyDraft.older(after, message.ts)
    }

    /// Whether two texts are the same words, one as typed and one as a
    /// provider gives it back. Words that come out empty are pictures
    /// alone, and every such text would then be the same as every other:
    /// those are compared as they stand.
    static func sameWords(_ one: String, _ other: String) -> Bool {
        let (a, b) = (comparable(one), comparable(other))
        if a.isEmpty || b.isEmpty { return spaced(one) == spaced(other) }
        return a == b
    }

    /// A text with one space between its parts and none around it.
    private static func spaced(_ text: String) -> String { text.split(whereSeparator: \.isWhitespace).joined(separator: " ") }

    /// A text as it is compared with what a provider gives back. A chat
    /// stores a message otherwise than it was typed: an address in angle
    /// brackets, "&" as an entity, a picture character as its name between
    /// colons. So both sides lose those before they are compared, and what
    /// is left is their words with one space between them.
    static func comparable(_ text: String) -> String {
        var out = ""
        var rest = Substring(text)
        // "<https://example.com|label>" and "<https://example.com>" are the address alone.
        while let open = rest.firstIndex(of: "<") {
            out += rest[..<open]
            guard let close = rest[open...].firstIndex(of: ">") else {
                rest = rest[open...]
                break
            }
            let inside = rest[rest.index(after: open) ..< close]
            if inside.hasPrefix("http") || inside.hasPrefix("mailto:") {
                out += inside.split(separator: "|", maxSplits: 1).first ?? inside
            } else {
                out += rest[open ... close]
            }
            rest = rest[rest.index(after: close)...]
        }
        out += rest
        for (entity, character) in [("&lt;", "<"), ("&gt;", ">"), ("&amp;", "&")] { out = out.replacingOccurrences(of: entity, with: character) }
        let words = out.split(whereSeparator: \.isWhitespace).compactMap { word -> String? in
            let kept = String(String.UnicodeScalarView(word.unicodeScalars.filter { !isPicture($0) }))
            return kept.isEmpty || isPictureName(kept) ? nil : kept
        }
        return words.joined(separator: " ")
    }

    /// A picture character, or what joins and colours one.
    private static func isPicture(_ scalar: Unicode.Scalar) -> Bool {
        scalar.properties.isEmojiPresentation || scalar.properties.isEmojiModifier || scalar.value == 0x200D || scalar.value == 0xFE0F
            || (scalar.properties.isEmoji && scalar.value > 0x238C)
    }

    /// A picture's name between colons, as a chat writes one: ":+1:", ":wave::skin-tone-2:".
    private static func isPictureName(_ word: String) -> Bool {
        guard word.count > 2, word.hasPrefix(":"), word.hasSuffix(":") else { return false }
        return word.allSatisfy { $0 == ":" || $0 == "_" || $0 == "-" || $0 == "+" || $0.isLetter || $0.isNumber }
    }
}

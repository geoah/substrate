import Foundation
import SubstrateCore

// What today 8 adds to an advice (proposal 111): the first step the checker
// judged, who it reads the owner as waiting on, and what the task was when
// it was checked. `advise` checks each in code before it writes them, so
// the app reads them as they are and repairs nothing.

public extension Advice {
    /// The first real step of a task, as the checker judged it.
    enum Step: String, Codable, Hashable, Sendable {
        /// The owner can answer in a line.
        case answer
        /// Something must be looked up or run first: a session is what
        /// starts it. What the session is started with is composed by the
        /// app from records (`DayEngine.sessionBrief`): no check writes it.
        case check
        /// It is done where it lives: a pull request, a document.
        case open
        case none
    }

    /// Who the check reads a task as being with.
    enum Holder: String, Codable, Hashable, Sendable {
        case owner
        /// The owner is waiting on a named person, by the last thing said
        /// in the thread.
        case person
    }

    /// Why the check reads the owner as waiting on that person.
    enum HolderWhy: String, Codable, Hashable, Sendable {
        /// The owner asked them, in the owner's own line.
        case asked
        /// They wrote that they are on it.
        case taken
    }

    /// What a task was when it was checked.
    enum CheckedAs: String, Codable, Hashable, Sendable {
        case proposed
        case open
    }

    /// A passage of a record in the checker's packet, word for word.
    struct Fact: Equatable, Hashable, Sendable {
        /// The path of the record the passage is from.
        public var record: String
        public var quote: String

        public init(record: String, quote: String) {
            self.record = record
            self.quote = quote
        }
    }

    /// The most facts an advice shows.
    static let factLimit = 3

    /// Reads what today 8 adds, each tolerantly: a value of another shape
    /// is absent.
    internal mutating func takeStart(_ record: Record) {
        step = record["step"]?.text.flatMap(Step.init(rawValue:))
        question = record["question"]?.text.flatMap(Advice.kept)
        facts = (record["facts"]?.array ?? []).compactMap { value in
            guard let path = value["record"]?.referencePath, RecordReference(path: path) != nil, let quote = value["quote"]?.text.flatMap(Advice.kept)
            else { return nil }
            return Fact(record: path, quote: quote)
        }
        if facts.count > Advice.factLimit { facts = Array(facts.prefix(Advice.factLimit)) }
        asker = record["asker"]?.text.flatMap(Advice.kept)
        askedAt = record["askedAt"]?.text.flatMap(Timestamp.parse)
        holder = record["holder"]?.text.flatMap(Holder.init(rawValue:))
        holderName = record["holderName"]?.text.flatMap(Advice.kept)
        holderSince = record["holderSince"]?.text.flatMap(Timestamp.parse)
        holderQuote = record["holderQuote"]?.text.flatMap(Advice.kept)
        holderFrom = record["holderFrom"]?.referencePath
        holderWhy = record["holderWhy"]?.text.flatMap(HolderWhy.init(rawValue:))
        checkedAs = record["checkedAs"]?.text.flatMap(CheckedAs.init(rawValue:))
    }
}

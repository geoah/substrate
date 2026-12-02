import Foundation
import SubstrateCore

// What today 8 adds to an advice (proposal 111): the first step the checker
// judged, and who has the task. `advise` checks each in code before it
// writes them, so the app reads them as they are and repairs nothing.

public extension Advice {
    /// The first real step of a task, as the checker judged it.
    enum Step: String, Codable, Hashable, Sendable {
        /// The owner can answer in a line.
        case answer
        /// Something must be looked up or run first.
        case check
        /// It is done where it lives: a pull request, a document.
        case open
        case none
    }

    /// Who has a task.
    enum Holder: String, Codable, Hashable, Sendable {
        case owner
        /// The owner asked a named person for something in the thread,
        /// who has not written there since.
        case person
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
    /// is absent, and a holder with no name or no time is nobody.
    internal mutating func takeStart(_ record: Record) {
        step = record["step"]?.text.flatMap(Step.init(rawValue:))
        question = record["question"]?.text.flatMap(Advice.kept)
        facts = (record["facts"]?.array ?? []).compactMap { value in
            guard let path = value["record"]?.referencePath, RecordReference(path: path) != nil, let quote = value["quote"]?.text.flatMap(Advice.kept)
            else { return nil }
            return Fact(record: path, quote: quote)
        }
        if facts.count > Advice.factLimit { facts = Array(facts.prefix(Advice.factLimit)) }
        brief = record["brief"]?.text.flatMap(Advice.kept)
        asker = record["asker"]?.text.flatMap(Advice.kept)
        askedAt = record["askedAt"]?.text.flatMap(Timestamp.parse)
        holder = record["holder"]?.text.flatMap(Holder.init(rawValue:))
        holderName = record["holderName"]?.text.flatMap(Advice.kept)
        holderSince = record["holderSince"]?.text.flatMap(Timestamp.parse)
        holderQuote = record["holderQuote"]?.text.flatMap(Advice.kept)
        holderFrom = record["holderFrom"]?.referencePath
    }
}

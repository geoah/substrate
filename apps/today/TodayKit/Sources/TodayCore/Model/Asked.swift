import Foundation
import SubstrateCore

/// Who asked for a task and when: what a `today/advice` holds of it since
/// version 8 of the today package (`asker`, `askedAt`), written by code
/// from the message the task was made from, and so safe to say as a fact.
/// Both are read tolerantly: an advice written before then holds neither,
/// and a row then says what its task's own record says.
public struct Asked: Equatable, Sendable {
    /// Who asked, as that message names them.
    public var who: String?
    /// When that message was said.
    public var at: Date?

    init(_ record: Record) {
        who = record["asker"]?.text.flatMap(Advice.kept)
        at = record["askedAt"]?.text.flatMap(Timestamp.parse)
    }
}

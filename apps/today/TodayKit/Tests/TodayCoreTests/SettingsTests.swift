import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateLocal
import SubstrateScreens
import Testing

@testable import TodayCore

// What Settings says of the device: the kit's storage section, with what
// waits to be sent said as what it is.

@Suite("Settings' own part", .timeLimit(.minutes(10)))
struct SettingsContentTests {
    @Test func whatWaitsToBeSentIsACountOfChangesAndNotAFilesSize() throws {
        let usage = [AreaUsage(area: .outbox, bytes: 12_480, files: 1), AreaUsage(area: .records, bytes: 2_400_000, files: 40)]
        func waiting(_ count: Int) -> String? {
            let row = TodaySettings.storage(usage, waiting: count).rows.first { $0.id == .storage(.area(.outbox)) }
            guard case let .value(words, _)? = row?.control else { return nil }
            return words
        }
        #expect(waiting(0) == "Nothing" && waiting(1) == "1 change" && waiting(3) == "3 changes")
        // The other areas still say their size, and the section is the kit's own.
        let section = TodaySettings.storage(usage, waiting: 3)
        #expect(section.id == .storage && section.rows.map(\.label) == ["Waiting to be sent", "Saved records", "Total", "Clear Saved Copies"])
        #expect(section.rows[1].control == .value("2.4 MB", verbatim: false))
        // It is counted from the queue the root holds.
        var state = TodayFixtures.state(at: "11:30")
        state.usage = usage
        state.linked.queue = (0 ..< 2).map { _ in OutboxEntry(id: UUID(), method: .patch, kind: TodayKinds.task, recordID: "t-lin") }
        let shown = TodayFixtures.present(state, at: "11:30")
        #expect(shown.storage.rows.first?.control == .value("2 changes", verbatim: false))
    }
}

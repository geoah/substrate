#if os(macOS)
import AppKit
import SubstrateUI
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// The grid of Today's list, read from what is drawn: one column of times
/// down the list (a meeting's start, a routine's time, the time of the
/// line that says now), and one leading edge of words (a time, or the
/// title of a line that has none).
@MainActor
@Suite struct TodayGridTests {
    struct Unreadable: Error {}

    /// Where a line's words begin, in points from its leading edge: the
    /// first column past the glyph's box that holds ink taller than a
    /// rule, so the hairline of a list and the rule of the line that says
    /// now are not taken for words.
    private func edge(_ view: some View, width: CGFloat = 393, height: CGFloat = 120) async throws -> CGFloat {
        let size = CGSize(width: width, height: height)
        let state = PaneViewState(showsDone: false, folded: [])
        let png = try await OffscreenDrawing.png(
            view.environment(state).frame(width: width, height: height, alignment: .top).background(Color.white), size: size, scheme: .light)
        guard let rep = NSBitmapImageRep(data: png) else { throw Unreadable() }
        let scale = CGFloat(rep.pixelsWide) / width
        func shade(_ x: Int, _ y: Int) -> [CGFloat] {
            guard let colour = rep.colorAt(x: x, y: y)?.usingColorSpace(.deviceRGB) else { return [1, 1, 1] }
            return [colour.redComponent, colour.greenComponent, colour.blueComponent]
        }
        // Past the glyph's box, which ends 46 points in; words are taller than three points.
        for x in Int(48 * scale) ..< Int(200 * scale) {
            let inked = (0 ..< rep.pixelsHigh).filter { y in shade(x, y).contains { $0 < 1 - 24.0 / 255 } }.count
            if CGFloat(inked) / scale >= 3 { return CGFloat(x) / scale }
        }
        throw Unreadable()
    }

    /// Where down a drawing the ink of its words begins and ends, in
    /// points: the first and the last row that hold ink in the band of the
    /// words' column given.
    private func rows(_ view: some View, across: Range<CGFloat>, width: CGFloat = 393, height: CGFloat = 160) async throws -> (top: CGFloat, bottom: CGFloat) {
        let size = CGSize(width: width, height: height)
        let state = PaneViewState(showsDone: false, folded: [])
        let png = try await OffscreenDrawing.png(
            view.environment(state).frame(width: width, height: height, alignment: .top).background(Color.white), size: size, scheme: .light)
        guard let rep = NSBitmapImageRep(data: png) else { throw Unreadable() }
        let scale = CGFloat(rep.pixelsWide) / width
        func inked(_ y: Int) -> Bool {
            (Int(across.lowerBound * scale) ..< Int(across.upperBound * scale)).contains { x in
                guard let colour = rep.colorAt(x: x, y: y)?.usingColorSpace(.deviceRGB) else { return false }
                return [colour.redComponent, colour.greenComponent, colour.blueComponent].contains { $0 < 1 - 24.0 / 255 }
            }
        }
        let lines = (0 ..< rep.pixelsHigh).filter(inked)
        guard let first = lines.first, let last = lines.last else { throw Unreadable() }
        return (CGFloat(first) / scale, CGFloat(last + 1) / scale)
    }

    private func routine(_ title: String, at time: String?, line: String? = nil) -> Row {
        Row(
            id: "r-walk", glyph: .routine, title: title, line: line, state: .next,
            trailing: .tick(ButtonPresentation("Done", glyph: .done, iconOnly: true, command: .log(row: "r-walk", done: true))),
            body: .routine(RoutineCard(items: [], done: nil, skip: nil)), time: time)
    }

    /// The times down Today's list are one column: a meeting's start, a
    /// routine's time and the time of the line that says now begin at one
    /// x, the words' edge of the day's grid (the row's leading, the
    /// glyph's box and what parts that from the words). The times drawn
    /// begin with a digit that fills its cell: a "1" stands in the middle
    /// of a cell as wide, and its ink begins four points in.
    @Test func theTimesOfTodaysListAreOneColumn() async throws {
        let sizes = PaneSizes()
        let meeting = try await edge(MeetingRowView(meeting: HandScenes.meeting("tomas", "08:00", "08:30", "Tomas", people: [], line: nil)))
        let row = try await edge(RowView(row: routine("Tomas", at: "08:00")))
        let now = try await edge(NowLineView(now: NowLine(time: "08:00", said: "Now, 08:00")))
        #expect(abs(meeting - row) <= 0.5 && abs(now - meeting) <= 0.5, "a meeting's start at \(meeting), a routine's time at \(row), now at \(now)")
        let column = sizes.row.leading + sizes.leadBox + sizes.lead
        #expect(abs(meeting - column) <= 2, "the times' column at \(meeting), the words' edge at \(column)")
        // Under a larger text the three still begin at one x.
        let large = try await (
            edge(
                MeetingRowView(meeting: HandScenes.meeting("tomas", "08:00", "08:30", "Tomas", people: [], line: nil)).environment(\.dynamicTypeSize, .xxLarge)),
            edge(RowView(row: routine("Tomas", at: "08:00")).environment(\.dynamicTypeSize, .xxLarge)),
            edge(NowLineView(now: NowLine(time: "08:00", said: "Now, 08:00")).environment(\.dynamicTypeSize, .xxLarge))
        )
        #expect(abs(large.0 - large.1) <= 0.5 && abs(large.2 - large.0) <= 0.5, "\(large)")
    }

    /// A routine's line of two (its time and name, and what it holds under
    /// them) and a meeting's line of two stand alike in one list: the
    /// first line of each begins as far under the line's top, and the
    /// second as far under the first, so a routine between two meetings
    /// does not sit higher or lower in its line than they do in theirs.
    @Test func aRoutinesLineOfTwoAndAMeetingsStandAlike() async throws {
        let meeting = MeetingRowView(
            meeting: HandScenes.meeting("tomas", "08:00", "08:30", "Tomas", people: [], line: "4 items"), joins: Joins(above: true, below: true))
        let row = RowView(row: routine("Tomas", at: "08:00", line: "4 items"), joins: Joins(above: true, below: true))
        // The times' column, where both lines' words begin.
        let words: Range<CGFloat> = 56 ..< 100
        let (a, b) = (try await rows(meeting, across: words), try await rows(row, across: words))
        #expect(
            abs(a.top - b.top) <= 0.5 && abs(a.bottom - b.bottom) <= 0.5,
            "a meeting's words from \(a.top) to \(a.bottom), a routine's from \(b.top) to \(b.bottom)")
        // A line of one row of words too: each stands in the middle of the least height.
        let one = try await (
            rows(MeetingRowView(meeting: HandScenes.meeting("tomas", "08:00", "08:30", "Tomas", people: [], line: nil)), across: words),
            rows(RowView(row: routine("Tomas", at: "08:00")), across: words)
        )
        #expect(abs(one.0.top - one.1.top) <= 0.5 && abs(one.0.bottom - one.1.bottom) <= 0.5, "\(one)")
    }

    /// A line of Today's list that has no time starts its words where the
    /// times start, and not where the names after them do: one leading
    /// edge of words down the list, a time or a title. What is done
    /// today, what yesterday left, what is said while the calendar is
    /// read, and the close of the day.
    @Test func aLineWithNoTimeStartsItsWordsAtTheTimesLeadingEdge() async throws {
        let sizes = PaneSizes()
        let time = try await edge(MeetingRowView(meeting: HandScenes.meeting("tomas", "08:00", "08:30", "Tomas", people: [], line: nil)))
        let earlier = try await edge(EarlierView(earlier: HandScenes.earlier, joins: Joins(below: true)))
        let yesterday = try await edge(
            RowView(
                row: Row(
                    id: "y", glyph: .routine, title: "Not logged yesterday", line: "Weekly medication", state: .next,
                    body: .routine(RoutineCard(items: [], done: nil, skip: nil)))))
        let wrap = try await edge(
            RowView(row: Row(id: "wrap", glyph: .night, title: "Close the day", line: "Two things carry over", state: .next, body: .wrap(HandScenes.wrap))))
        let note = try await edge(
            PaneSlotView(
                slot: PaneSlot(
                    item: .note(NoteLine(id: "calendar", text: "Reading the calendar\u{2026}")), joins: Joins(above: true, below: true), run: .list)))
        for (name, at) in [("Earlier today", earlier), ("Not logged yesterday", yesterday), ("Close the day", wrap), ("Reading the calendar", note)] {
            // A letter's own side bearing is all that parts its edge from a digit's.
            #expect(abs(at - time) <= 2, "\(name) begins at \(at), the times at \(time)")
            #expect(at < time + sizes.timeColumn / 2, "\(name) does not begin where the names after a time do")
        }
        // A routine with a time has its name after the time, and one with none has it at the times' edge.
        let named = try await edge(RowView(row: routine("Meditate", at: nil)))
        #expect(abs(named - time) <= 2, "a routine's name with no time at \(named)")
    }
}
#endif

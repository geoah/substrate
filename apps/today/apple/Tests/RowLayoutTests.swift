#if os(macOS)
import AppKit
import SubstrateUI
import SwiftUI
import Testing
import TodayCore

@testable import SubstrateTodayUI

/// One row for a task, everywhere: what the row's own layout holds to,
/// read from what is drawn, and what the screen keeps of a row.
@MainActor
@Suite struct RowLayoutTests {
    // MARK: Reading a drawing

    /// Where down a drawing its ink is: the first and the last row that
    /// holds anything but the ground it is drawn on, in points.
    struct Ink {
        var top: CGFloat
        var bottom: CGFloat
        var height: CGFloat { bottom - top }
    }

    struct Unreadable: Error {}

    /// The ink of a view drawn alone on a plain ground, `width` wide. It
    /// is drawn in a frame taller than anything it holds, so nothing of it
    /// is cut by the picture's edge. `across` reads only that part of its
    /// width, in points from its leading edge.
    private func ink(
        _ view: some View, width: CGFloat, height: CGFloat = 420, scheme: ColorScheme = .light, across: Range<CGFloat>? = nil
    ) async throws -> Ink {
        let size = CGSize(width: width, height: height)
        let ground = scheme == .dark ? Color.black : Color.white
        let png = try await OffscreenDrawing.png(
            view.frame(width: width, height: size.height, alignment: .top).background(ground), size: size, scheme: scheme)
        guard let rep = NSBitmapImageRep(data: png) else { throw Unreadable() }
        let scale = CGFloat(rep.pixelsHigh) / size.height
        func shade(_ x: Int, _ y: Int) -> [CGFloat] {
            guard let colour = rep.colorAt(x: x, y: y)?.usingColorSpace(.deviceRGB) else { return [0, 0, 0] }
            return [colour.redComponent, colour.greenComponent, colour.blueComponent]
        }
        let plain = shade(rep.pixelsWide - 2, rep.pixelsHigh - 2)
        let from = across.map { Int($0.lowerBound * scale) } ?? 0
        let to = across.map { min(Int($0.upperBound * scale), rep.pixelsWide) } ?? rep.pixelsWide
        var rows: [Int] = []
        for y in 0 ..< rep.pixelsHigh {
            // Every third pixel across: a letter's stroke is wider than that at two pixels a point.
            let inked = stride(from: from, to: to, by: 3).contains { x in zip(shade(x, y), plain).contains { abs($0 - $1) > 24.0 / 255 } }
            if inked { rows.append(y) }
        }
        guard let first = rows.first, let last = rows.last else { throw Unreadable() }
        return Ink(top: CGFloat(first) / scale, bottom: CGFloat(last + 1) / scale)
    }

    private let lantern = ProjectChip(id: "lantern", name: "Lantern", tile: Tile(initials: "LA", hue: 210))

    /// A row's head as a list draws it closed.
    /// - Parameter button: the word of a button the row's list gave it,
    ///   whose room the head keeps at the end of the first line under its
    ///   title. The head draws nothing there: the row lays the button over it.
    private func head(
        _ title: String = "Raise the build cache quota", line: String? = "Due today", project: ProjectChip? = nil, place: String? = nil,
        button: String? = nil
    ) -> RowHead {
        RowHead(
            icon: .glyph(.task), title: title, line: line, titleLimit: 2, lineLimit: 2, project: project, place: place,
            buttonRoom: button.map { AnyView(Text($0).font(.system(size: 15, weight: .semibold)).padding(.horizontal, 12)) })
    }

    // MARK: A title keeps its height

    /// The review's A2: in a sheet of several parts, the rows of what
    /// looks done drew their title and the line under it over each other.
    /// A stack offers each of its parts an equal share of its room before
    /// it hands out what is left, so a part taller than its share is
    /// offered less than it needs, also where the whole has room. A head
    /// offered less is drawn as one offered enough: its title is as tall
    /// as its words, whatever it is offered.
    @Test func aTitleNeverGivesWayToTheLineUnderItWhereTheRoomIsShort() async throws {
        let row = head(line: "Petra raised the quota on Tue 17 Nov and said so in the channel")
        for scheme in [ColorScheme.light, .dark] {
            let whole = try await ink(row, width: 330, scheme: scheme)
            // Offered ten points over something that gives none of its own up, as a column of fixed things offers.
            let short = try await ink(
                VStack(spacing: 0) {
                    row
                    Color.clear.frame(height: 200)
                }
                .frame(height: 210, alignment: .top), width: 330, scheme: scheme)
            #expect(whole.height > 50, "a title of one line over a reason of two, \(whole.height) points of it")
            #expect(abs(short.height - whole.height) <= 1, "\(scheme): \(short.height) points of ink where \(whole.height) are drawn with room")
        }
    }

    /// A whole row holds its height as its title does. What looks done,
    /// with one row opened in place, offered seventy points less than it
    /// takes is drawn as it is with room: what the opened row quotes stands
    /// under its reason and not over it, and no row is drawn over the next.
    @Test func aRowNeverGivesWayToWhatStandsUnderItWhereTheRoomIsShort() async throws {
        let list = PaneItemsView(items: [.line(HandScenes.looksDoneLine)])
            .environment(ComponentSheets.opened("line:looksdone", LooksDoneRowView.openID("d-quota")))
        for scheme in [ColorScheme.light, .dark] {
            let whole = try await ink(list, width: 393, height: 900, scheme: scheme)
            #expect(whole.height > 380, "three rows, one of them opened: \(whole.height) points")
            let short = try await ink(
                VStack(spacing: 0) {
                    list
                    Color.clear.frame(height: 900 - whole.bottom + 70)
                }
                .frame(height: 900, alignment: .top), width: 393, height: 900, scheme: scheme)
            #expect(abs(short.height - whole.height) <= 1, "\(scheme): \(short.height) points of ink where \(whole.height) are drawn with room")
        }
    }

    // MARK: Where it is, and why it is here

    /// The owner, 3 December, of Next's rows: "I have the task name, and
    /// underneath it I have the project name, which takes up way too much
    /// space. Then it says 'due today'." Where a row is and why it is here
    /// are one paragraph under its title, on a phone as on a wide row: a
    /// row on a project is as tall as one on none, and not a line taller.
    @Test func whereARowIsAndWhyItIsHereAreOneParagraphUnderItsTitle() async throws {
        let title = try await ink(head(line: nil), width: 330)
        let bare = try await ink(head(), width: 330)
        let narrow = try await ink(head(project: lantern), width: 330)
        let wide = try await ink(head(project: lantern), width: 520)
        // One line of words is some eighteen points of ink under the title's.
        #expect(bare.height - title.height > 15 && bare.height - title.height < 35, "a reason alone: \(bare.height) against \(title.height)")
        // On a project the row says both on that one line. A tile is a little taller than the words beside it.
        #expect(abs(narrow.height - bare.height) < 8, "narrow \(narrow.height), on no project \(bare.height)")
        #expect(abs(wide.height - narrow.height) <= 1, "wide \(wide.height), narrow \(narrow.height)")
        // A session's row says what runs it and where in the project's place, on the same line where both fit.
        let session = try await ink(head(line: "Finished Tue 17 Nov 23:08", place: "Claude Code on studio"), width: 520)
        #expect(abs(session.height - bare.height) < 6, "a session's \(session.height), a reason alone \(bare.height)")
        // A project alone, on a row that is here by its flag and says no reason, is that line too.
        let flagged = try await ink(head(line: nil, project: lantern), width: 330)
        #expect(abs(flagged.height - narrow.height) <= 1)
    }

    /// The paragraph runs to a second line where it must, and is cut after
    /// two. Its words wrap beside the project's tile: a second line starts
    /// where the first line's words do, and nothing stands under the tile.
    @Test func theParagraphRunsToASecondLineBesideItsTileAndIsCutAfterTwo() async throws {
        let long = "Marcus is waiting since Thu 22 Oct for the list of the projects that moved between the two teams"
        let one = try await ink(head(project: lantern), width: 330)
        let two = try await ink(head(line: long, project: lantern), width: 330)
        // A second line is some twenty points; a tile's ink ends a little under the words of its own line.
        #expect(two.height - one.height > 12 && two.height - one.height < 25, "two lines: \(two.height) against \(one.height)")
        let more = try await ink(head(line: long + ". " + long, project: lantern), width: 330)
        #expect(abs(more.height - two.height) <= 1, "cut after two: \(more.height) against \(two.height)")
        // A long name and a long reason are one paragraph still, of two lines.
        let named = ProjectChip(id: "long", name: "Customer onboarding and partner integrations programme", tile: Tile(initials: "CO", hue: 210))
        let both = try await ink(head(line: long, project: named), width: 330)
        #expect(abs(both.height - two.height) <= 1)
        // The glyph's box is 26 points and the words start 12 after it: the tile stands in the 20 points from
        // there, and the paragraph's words 6 further on. Under the tile, on the second line, nothing is drawn.
        let tile = try await ink(head(line: long, project: lantern), width: 330, across: 38 ..< 58)
        let words = try await ink(head(line: long, project: lantern), width: 330, across: 66 ..< 330)
        #expect(abs(words.bottom - two.bottom) <= 1 && words.bottom - tile.bottom > 12, "the tile ends at \(tile.bottom), the words at \(words.bottom)")
        // On no project the same words start where the title does.
        let plain = try await ink(head(line: long), width: 330, across: 38 ..< 58)
        #expect(abs(plain.bottom - two.bottom) <= 3, "a reason alone has its second line under its first: \(plain.bottom)")
    }

    /// Where the paragraph must run to a second line and its reason fits
    /// a line whole, it breaks between where the row is and why it is
    /// here: no moment is cut in two ("Priya asked Wed" over "18 Nov
    /// 15:20"), and no time stands alone under its sentence. It is the
    /// same two lines, so the row is no taller for it.
    @Test func theParagraphBreaksBetweenWhereARowIsAndWhyWhereTheReasonThenFitsItsLine() async throws {
        let reliability = ProjectChip(id: "extapi", name: "External API reliability", tile: Tile(initials: "EA", hue: 210))
        let asked = "Priya asked Wed 18 Nov 15:20"
        // A title short enough to draw nothing in the columns read below.
        func row(_ line: String) -> RowHead { head("Renew it", line: line, project: reliability) }
        let one = try await ink(head("Renew it", project: lantern), width: 330)
        let two = try await ink(row(asked), width: 330)
        #expect(two.height - one.height > 12 && two.height - one.height < 25, "two lines: \(two.height) against \(one.height)")
        // Past the end of the project's name, the first line is empty: the reason is the second line, whole.
        let after: Range<CGFloat> = 240 ..< 330
        let broken = try await ink(row(asked), width: 330, across: after)
        #expect(broken.height < 16 && two.bottom - broken.bottom < 6, "the reason alone, on the second line: \(broken.top) to \(broken.bottom)")
        // Words that fit one line stay on it.
        let fits = try await ink(row(asked), width: 520, across: 240 ..< 520)
        #expect(fits.height < 16 && broken.top - fits.top > 12, "one line where it fits: \(fits.top) to \(fits.bottom)")
        // A reason longer than a line runs on from the end of where the row is: both lines hold words there.
        let long = "Marcus is waiting since Thu 22 Oct for the list of the projects that moved between the two teams"
        let ran = try await ink(row(long), width: 330, across: after)
        #expect(ran.height > 28 && abs(ran.top - fits.top) < 6, "both lines: \(ran.top) to \(ran.bottom)")
        // A name longer than a line runs on in the same way, and the reason follows it on the second line: a step
        // says its project and its task there, and neither is cut for a reason that would have fit a line.
        let step = ProjectChip(id: "security", name: "Security hardening, in Triage the Vigil findings", tile: Tile(initials: "SH", hue: 210))
        let stepped = try await ink(head("Renew it", project: step), width: 330)
        let filled = try await ink(head("Renew it", project: step), width: 330, across: after)
        #expect(abs(stepped.height - two.height) < 6, "two lines: \(stepped.height) against \(two.height)")
        #expect(filled.height < 16 && abs(filled.top - fits.top) < 6, "the first line runs to the row's end: \(filled.top) to \(filled.bottom)")
    }

    /// The reason is the row's point: where the paragraph must be cut, it
    /// is not the reason that is cut while the reason fits a line. A name
    /// the two lines cannot hold with the reason (a long project, a step's
    /// project and its task) is cut at the end of the first line, and the
    /// reason is the second line, whole. Left to run on, the name took
    /// both lines and the row said no reason at all.
    @Test func whereTheParagraphMustBeCutTheReasonKeepsItsLine() async throws {
        let named = ProjectChip(id: "long", name: "Customer onboarding and partner integrations programme", tile: Tile(initials: "CO", hue: 210))
        let asked = "Lena asked Wed 18 Nov 13:05"
        // A title short enough to draw nothing in the columns read below.
        let row = head("Renew it", line: asked, project: named)
        let one = try await ink(head("Renew it", project: lantern), width: 330)
        let both = try await ink(row, width: 330)
        #expect(both.height - one.height > 12 && both.height - one.height < 25, "two lines: \(both.height) against \(one.height)")
        // Where the words start, both lines hold words. At the row's end only the first does: the name runs to
        // it and is cut there, and the reason, which is shorter than its line, ends before it.
        let start = try await ink(row, width: 330, across: 66 ..< 200)
        let end = try await ink(row, width: 330, across: 300 ..< 330)
        #expect(start.height > 28, "both lines: \(start.top) to \(start.bottom)")
        #expect(end.height < 16 && both.bottom - end.bottom > 12, "the name's line alone at the row's end: \(end.top) to \(end.bottom)")
        // A reason longer than its line too is cut at the end of the second line: the row still says why.
        let long = "Marcus is waiting since Thu 22 Oct for the list of the projects that moved between the two teams"
        let cut = try await ink(head("Renew it", line: long, project: named), width: 330)
        // The same two lines: its words reach a little lower under their line than a date's do.
        #expect(abs(cut.height - both.height) < 6, "two lines: \(cut.height) against \(both.height)")
        let tail = try await ink(head("Renew it", line: long, project: named), width: 330, across: 300 ..< 330)
        #expect(tail.height > 28, "both lines run to the row's end: \(tail.top) to \(tail.bottom)")
    }

    /// Where a list gives the row a button of its own ("Still open", "Give
    /// it to me"), the button ends the first line under the title. The
    /// paragraph is that one line where all of it fits uncut beside the
    /// button. Where it does not, the line says where the row is, cut at
    /// its end before it would wrap beside the button, and why it is here
    /// stands under it, whole.
    @Test func aButtonOfTheListsOwnEndsTheFirstLineUnderTheTitle() async throws {
        let reason = "Petra raised the quota on Tue 17 Nov and said so in the channel"
        let title = try await ink(head(line: nil), width: 330)
        // All of it beside the button: one line.
        let one = try await ink(head(project: lantern, button: "Still open"), width: 330)
        #expect(one.height - title.height > 20 && one.height - title.height < 45, "\(one.height) against \(title.height)")
        // Too long for that: the reason under the line the button ends, in its two lines.
        let stacked = try await ink(head(line: reason, project: lantern, button: "Still open"), width: 330)
        #expect(stacked.height - one.height > 30 && stacked.height - one.height < 50, "\(stacked.height) against \(one.height)")
        // A name too long for its line is cut on it: the row is no taller.
        let named = ProjectChip(id: "long", name: "Customer onboarding and partner integrations programme", tile: Tile(initials: "CO", hue: 210))
        let cut = try await ink(head(line: reason, project: named, button: "Still open"), width: 330)
        #expect(abs(cut.height - stacked.height) <= 1, "the name is cut on its one line: \(cut.height) against \(stacked.height)")
        // On no project the button has that line, and the reason stands under it as under a project's.
        let bare = try await ink(head(line: reason, button: "Still open"), width: 330)
        #expect(abs(bare.height - stacked.height) <= 1, "\(bare.height) against \(stacked.height)")
        // Wide, the same words and the button are one line.
        let wide = try await ink(head(line: reason, project: lantern, button: "Still open"), width: 760)
        #expect(abs(wide.height - one.height) <= 1, "\(wide.height) against \(one.height)")
    }

    /// The reason is the row's point: the paragraph runs to two lines in a
    /// list, and to all of its words at an accessibility text size.
    @Test func aReasonIsCutAtTwoLinesAndNotAtAllAtAnAccessibilityTextSize() async throws {
        let long = String(repeating: "The rota has shown Dmitri on Fri 20 Nov since Wed 18 Nov. ", count: 4)
        let two = try await ink(head(line: long, project: lantern), width: 330)
        let all = try await ink(head(line: long, project: lantern).environment(\.dynamicTypeSize, .accessibility2), width: 330)
        let one = try await ink(head(line: "Due today", project: lantern), width: 330)
        #expect(two.height - one.height > 12 && two.height - one.height < 25, "two lines, and no more: \(two.height) against \(one.height)")
        #expect(all.height - two.height > 30, "every line of it: \(all.height) against \(two.height)")
    }

    /// A closed row draws no button for its first step, and keeps no room
    /// for one: a row with a step is drawn as the same row with none,
    /// point for point.
    @Test func aClosedRowDrawsNoButtonForItsFirstStepAndKeepsNoRoomForIt() async throws {
        let stepped = HandScenes.nextRows[1].row
        #expect(stepped.step?.kind == .answer && stepped.project != nil)
        var plain = stepped
        plain.step = nil
        func drawn(_ row: Row, _ scheme: ColorScheme) async throws -> Data {
            let size = CGSize(width: 393, height: 160)
            return try await OffscreenDrawing.png(
                RowView(row: row).environment(PaneViewState(showsDone: false, folded: [])).frame(width: size.width, height: size.height, alignment: .top),
                size: size, scheme: scheme)
        }
        for scheme in [ColorScheme.light, .dark] {
            let (with, without) = (try await drawn(stepped, scheme), try await drawn(plain, scheme))
            #expect(with == without, "\(scheme): a row with a first step is drawn as one without")
        }
    }

    // MARK: A routine's time

    /// What is drawn in part of a view drawn alone on a plain ground:
    /// `across` its width and `down` its height, in points.
    private func drawn(_ view: some View, width: CGFloat, height: CGFloat, across: Range<CGFloat>, down: Range<CGFloat>) async throws -> [UInt8] {
        let size = CGSize(width: width, height: height)
        let png = try await OffscreenDrawing.png(view.frame(width: width, height: height, alignment: .top).background(Color.white), size: size, scheme: .light)
        guard let rep = NSBitmapImageRep(data: png), let data = rep.bitmapData else { throw Unreadable() }
        let scale = CGFloat(rep.pixelsHigh) / height
        var out: [UInt8] = []
        for y in Int(down.lowerBound * scale) ..< min(Int(down.upperBound * scale), rep.pixelsHigh) {
            for x in Int(across.lowerBound * scale) ..< min(Int(across.upperBound * scale), rep.pixelsWide) {
                let at = y * rep.bytesPerRow + x * rep.samplesPerPixel
                out += [data[at], data[at + 1], data[at + 2]]
            }
        }
        return out
    }

    /// A routine's row of the clock, as the engine makes it: when it is
    /// due as a field of its own.
    private func routine(_ title: String, at time: String?, line: String? = nil) -> Row {
        Row(
            id: "r-walk", glyph: .routine, title: title, line: line, state: .next,
            trailing: .tick(ButtonPresentation("Done", glyph: .done, iconOnly: true, command: .log(row: "r-walk", done: true))),
            body: .routine(RoutineCard(items: [], done: nil, skip: nil)), time: time)
    }

    /// The day has one column of times: a routine's line stands on a
    /// meeting's grid, glyph, time, name. Its time and its name are drawn
    /// where a meeting's start and title are, point for point: the same
    /// words as each are the same picture, from the time's leading edge
    /// past the name's end, down the whole line.
    @Test func aRoutinesTimeAndNameStandWhereAMeetingsDo() async throws {
        let state = PaneViewState(showsDone: false, folded: [])
        let meeting = MeetingRowView(meeting: HandScenes.meeting("tomas", "14:20", "14:40", "Tomas", people: [], line: nil)).environment(state)
        let row = RowView(row: routine("Tomas", at: "14:20")).environment(state)
        // The words start 20, 26 and 12 points in: the row's leading, its glyph's box and what parts that from the
        // words. The glyphs differ before that, and what ends each line (an arrow, a tick) after 300.
        let words: Range<CGFloat> = 52 ..< 300
        let line: Range<CGFloat> = 0 ..< 56
        let (a, b) = (
            try await drawn(meeting, width: 393, height: 80, across: words, down: line), try await drawn(row, width: 393, height: 80, across: words, down: line)
        )
        #expect(a == b, "a routine's time and name are drawn where a meeting's are")
        // And something is drawn there: the time, then the name after it.
        let time = try await ink(row, width: 393, height: 80, across: 56 ..< 104)
        let name = try await ink(row, width: 393, height: 80, across: 108 ..< 170)
        #expect(time.height > 6 && name.height > 6, "the time \(time.top) to \(time.bottom), the name \(name.top) to \(name.bottom)")
        // With no time the name starts where the time did: a row where there are no times is as it was.
        let bare = try await ink(RowView(row: routine("Tomas", at: nil)).environment(state), width: 393, height: 80, across: 56 ..< 104)
        #expect(bare.height > 9 && abs(bare.top - name.top) <= 1, "the name at the words' edge: \(bare.top) to \(bare.bottom)")
    }

    /// What a routine holds stays under its name's line, where a meeting's
    /// second line stands: at the words' edge, under the time, and not
    /// under the name.
    @Test func whatARoutineHoldsStandsUnderItsTimeWhereAMeetingsSecondLineDoes() async throws {
        let state = PaneViewState(showsDone: false, folded: [])
        let meeting = MeetingRowView(meeting: HandScenes.meeting("tomas", "14:20", "14:40", "Tomas", people: [], line: "5 items")).environment(state)
        let row = RowView(row: routine("Tomas", at: "14:20", line: "5 items")).environment(state)
        // The first ten points of the words' column: the time's first digit, and under it whatever starts there.
        let edge: Range<CGFloat> = 56 ..< 66
        let (a, b) = (try await ink(meeting, width: 393, height: 100, across: edge), try await ink(row, width: 393, height: 100, across: edge))
        #expect(a.height > 24 && b.height > 24, "two lines start at the words' edge: \(a.height), \(b.height)")
        // Nothing of either starts before that edge: past the glyph's box, the room before the words is bare.
        for line in [AnyView(meeting), AnyView(row)] {
            await #expect(throws: Unreadable.self) { try await ink(line, width: 393, height: 100, across: 48 ..< 56) }
        }
        // With no time, what the row holds is under its name, which then starts at that edge too.
        let bare = try await ink(RowView(row: routine("Tomas", at: nil, line: "5 items")).environment(state), width: 393, height: 100, across: edge)
        #expect(bare.height > 24, "two lines: \(bare.height)")
    }

    /// At an accessibility text size the time is a line of its own over
    /// the name, with the row's glyph on it, as a meeting's is; and the
    /// tick still ends the name's line, the second, and not the time's.
    @Test func atAnAccessibilityTextSizeARoutinesTimeStandsOverItsNameAndItsTickEndsTheNamesLine() async throws {
        let state = PaneViewState(showsDone: false, folded: [])
        let row = RowView(row: routine("Meditate", at: "07:30")).environment(state)
        let large = row.environment(\.dynamicTypeSize, .accessibility2)
        // The words, the tick's column (a target wide, 8 points in from the row's end) and the glyph's box.
        let words: Range<CGFloat> = 56 ..< 300
        let tick: Range<CGFloat> = 341 ..< 385
        let glyph: Range<CGFloat> = 20 ..< 46
        func middle(_ ink: Ink) -> CGFloat { (ink.top + ink.bottom) / 2 }
        // At a standard size: one line of words, and the tick and the glyph at its middle.
        let (one, ends, leads) = (
            try await ink(row, width: 393, height: 120, across: words), try await ink(row, width: 393, height: 120, across: tick),
            try await ink(row, width: 393, height: 120, across: glyph)
        )
        #expect(one.height < 20, "one line: \(one.top) to \(one.bottom)")
        #expect(
            abs(middle(ends) - middle(one)) < 4 && abs(middle(leads) - middle(one)) < 4,
            "the tick \(middle(ends)), the glyph \(middle(leads)), the words \(middle(one))")
        // Large: two lines, the time over the name. The glyph is on the first, the tick on the second.
        let (two, lower, upper) = (
            try await ink(large, width: 393, height: 160, across: words), try await ink(large, width: 393, height: 160, across: tick),
            try await ink(large, width: 393, height: 160, across: glyph)
        )
        #expect(two.height > 28, "the time over the name: \(two.top) to \(two.bottom)")
        #expect(middle(upper) < middle(two) - 4, "the glyph on the time's line: \(middle(upper)) against \(middle(two))")
        #expect(middle(lower) > middle(two) + 4, "the tick on the name's line: \(middle(lower)) against \(middle(two))")
        // The name starts where the time does, under it: nothing is drawn past the time's width on the first line
        // but the time, and the name's line starts at the same edge.
        let nameLine = try await ink(large, width: 393, height: 160, across: 110 ..< 300)
        #expect(nameLine.top - two.top > 12, "past the time, only the name's line holds words: from \(nameLine.top), the words from \(two.top)")
    }

    // MARK: A project's line

    /// A project inside another, as the list of projects draws it.
    private func project(_ name: String, counts: String?) -> some View {
        ProjectLineView(line: ProjectLine(id: "onboarding", tile: Tile(initials: "CO", hue: 210), name: name, line: counts, compact: true))
            .environment(PaneViewState(showsDone: false, folded: []))
    }

    /// A project's counts end its name's first line, whatever the name's
    /// length, so they are read down one edge of the list. Only where a
    /// word of the name has no room beside them do they stand under it:
    /// the name is then wrapped as it is with no counts, between its
    /// words, and no word is broken to keep a count beside it.
    @Test func aProjectsCountsEndItsNamesFirstLineAndNeverBreakAWord() async throws {
        let name = "Customer onboarding and partner integrations"
        // A phone's row: the name runs on to a second line, and the counts stand at the end of its first.
        let words = try await ink(project(name, counts: "1 open"), width: 300, across: 44 ..< 240)
        let counts = try await ink(project(name, counts: "1 open"), width: 300, across: 262 ..< 300)
        #expect(words.height > 30, "the name on more than one line, \(words.height) points of it")
        #expect(abs(counts.top - words.top) < 6 && counts.height < 16, "counts from \(counts.top) to \(counts.bottom), the name from \(words.top)")
        // Too narrow for its longest word beside the counts: the name as with no counts, and one line more for them.
        let narrow = try await ink(project(name, counts: "1 open"), width: 150)
        let alone = try await ink(project(name, counts: nil), width: 150)
        #expect(narrow.height - alone.height > 8 && narrow.height - alone.height < 24, "\(narrow.height) against \(alone.height)")
        let under = try await ink(project(name, counts: "1 open"), width: 150, across: 112 ..< 150)
        #expect(abs(under.bottom - narrow.bottom) <= 1, "the counts end the row, at its trailing edge")
    }

    // MARK: What the screen keeps of a row

    /// Whether a field has the keyboard, as a test says it.
    @Observable final class Typing {
        var on = false
    }

    /// A part of a card that is kept in view while its field has the keyboard.
    struct Part: View {
        var typing: Typing
        var body: some View {
            Text("What is wrong").frame(height: 120).keptInView(as: "start:words:t-1", typing: typing.on)
        }
    }

    /// While a choice of a row's menu waits to be taken back, the row's
    /// line says the choice: a row closed as "Won't do" is drawn crossed
    /// out with the way back in its tick's place, as one ticked done is,
    /// and nothing else says which it was.
    @Test func aMenusChoiceThatWaitsIsSaidInTheRowsLine() {
        let tick = ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .secondary, command: .done("t-1"))
        let menu = [
            ButtonPresentation("Done", role: .quiet, command: .done("t-1")),
            ButtonPresentation("Won't do", role: .quiet, command: .row(task: "t-1", .wontDo)),
            ButtonPresentation("Bad suggestion", role: .quiet, command: .row(task: "t-1", .bad)),
        ]
        let state = PaneViewState(showsDone: false, folded: [])
        #expect(state.choice(of: tick, menu: menu) == nil)
        // Its tick: the row says nothing more, since a tick is what it looks like.
        state.finish(.done("t-1")) { _ in }
        #expect(state.choice(of: tick, menu: menu) == nil)
        state.takeBack("task:t-1")
        // A choice of its menu: the row says which.
        state.finish(.row(task: "t-1", .wontDo)) { _ in }
        #expect(state.choice(of: tick, menu: menu) == "Won't do" && state.ticking(tick, menu: menu).command == .row(task: "t-1", .wontDo))
        state.takeBack("task:t-1")
        #expect(state.choice(of: tick, menu: menu) == nil)
        state.finish(.row(task: "t-1", .bad)) { _ in }
        #expect(state.choice(of: tick, menu: menu) == "Bad suggestion")
        // Another row's choice says nothing of this one, and a row with no tick has no choice to say.
        let other = ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .secondary, command: .done("t-2"))
        #expect(state.choice(of: other, menu: menu) == nil && state.choice(of: nil, menu: menu) == nil)
        state.takeBack("task:t-1")
    }

    /// What is typed under "Bad suggestion" stays in view with its Save
    /// over the keyboard: while its field has the keyboard, the part is
    /// the one its scroll view keeps in view, as a reply's is, and no
    /// longer once the field gives the keyboard up.
    @Test func whatIsTypedAboutASuggestionIsKeptInViewWhileItsFieldHasTheKeyboard() async throws {
        let place = ScrollPlace()
        let typing = Typing()
        let hosting = NSHostingView(rootView: Part(typing: typing).environment(\.scrollPlace, place).environment(PaneViewState(showsDone: false, folded: [])))
        hosting.frame = CGRect(x: 0, y: 0, width: 320, height: 400)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = hosting
        hosting.layoutSubtreeIfNeeded()
        func settle(_ done: () -> Bool) async throws {
            for _ in 0 ..< 100 where !done() {
                hosting.layoutSubtreeIfNeeded()
                try await Task.sleep(for: .milliseconds(20))
            }
        }
        #expect(place.kept == nil)
        typing.on = true
        try await settle { place.kept != nil }
        // All of the part, with the room under it: the field, what is said under it, and the Save.
        #expect(place.kept?.id == "start:words:t-1" && (place.kept?.height ?? 0) >= 120 && place.kept?.edge == .bottom)
        typing.on = false
        try await settle { place.kept == nil }
        #expect(place.kept == nil)
    }
}
#endif

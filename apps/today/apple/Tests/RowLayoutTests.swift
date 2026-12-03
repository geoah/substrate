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
    private func head(
        _ title: String = "Raise the build cache quota", line: String? = "Due today", project: ProjectChip? = nil, place: String? = nil,
        button: String? = nil
    ) -> RowHead {
        RowHead(
            icon: .glyph(.task), title: title, line: line, titleLimit: 2, lineLimit: 2, project: project, place: place,
            stepRoom: button.map { AnyView(Text($0).font(.system(size: 15, weight: .semibold)).padding(.horizontal, 12)) })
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

    /// On a row of a phone's width the project and the reason are always
    /// two lines, also where both would fit on one: a list's rows are one
    /// shape, not two, three or four lines by what happens to fit. On a
    /// wide row they share a line where they fit, and are the same two
    /// lines where they do not.
    @Test func onANarrowRowTheProjectAndTheReasonAreAlwaysTwoLines() async throws {
        let plain = try await ink(head(line: nil), width: 330)
        let narrow = try await ink(head(project: lantern), width: 330)
        let wide = try await ink(head(project: lantern), width: 520)
        // One line of words is some eighteen points: the narrow row is a line taller than the wide one.
        #expect(wide.height - plain.height > 20 && wide.height - plain.height < 40, "the wide row, one line under its title")
        #expect(narrow.height - wide.height > 15, "narrow \(narrow.height), wide \(wide.height)")
        // With its first step's button the narrow row is as tall: the button ends the project's line.
        let stepped = try await ink(head(project: lantern, button: "Answer"), width: 330)
        #expect(abs(stepped.height - narrow.height) <= 1)
        // A reason too long for the wide row's one line stands under the project there too.
        let long = "Marcus is waiting since Thu 22 Oct for the list of the projects that moved between the two teams"
        let wrapped = try await ink(head(line: long, project: lantern, button: "Answer"), width: 520)
        #expect(wrapped.height - wide.height > 15)
    }

    /// A project's name too long for its line is cut where a button ends
    /// that line, and never wrapped beside the button; where nothing ends
    /// the line it runs on to a second.
    @Test func aLongProjectNameIsCutBesideAButtonAndRunsOnWhereThereIsNone() async throws {
        let long = ProjectChip(id: "long", name: "Customer onboarding and partner integrations programme", tile: Tile(initials: "CO", hue: 210))
        let short = try await ink(head(project: lantern, button: "Start a session"), width: 330)
        let cut = try await ink(head(project: long, button: "Start a session"), width: 330)
        #expect(abs(cut.height - short.height) <= 1, "the name is cut on its one line: \(cut.height) against \(short.height)")
        let alone = try await ink(head(project: long), width: 330)
        #expect(alone.height - short.height > 15, "with no button the name has a second line")
    }

    /// A row on no project keeps the shape on a narrow row: its button has
    /// the first line under the title, and its reason stands under it with
    /// the row's whole width, whether or not it would have fit beside the
    /// button. A reason is never wrapped beside a button. On a wide row the
    /// two share the line where they fit.
    @Test func aRowOnNoProjectHasItsButtonsLineAndItsReasonUnderIt() async throws {
        let short = "Lena asked Tue 17 Nov 18:55"
        let long = "Asked in the storage standup, where the room took the step, since Wed 2 Dec"
        let plain = try await ink(head(line: short), width: 330)
        let stepped = try await ink(head(line: short, button: "Open"), width: 330)
        // One more line than with no button: the button's own, over the reason.
        #expect(stepped.height - plain.height > 20 && stepped.height - plain.height < 40, "\(stepped.height) against \(plain.height)")
        // The long reason has the row's whole width under the button's line: as many lines as with no button.
        let under = try await ink(head(line: long, button: "Start a session"), width: 330)
        let whole = try await ink(head(line: long), width: 330)
        #expect(abs((under.height - whole.height) - (stepped.height - plain.height)) <= 1)
        // Wide, the short reason and the button are one line.
        let wide = try await ink(head(line: short, button: "Open"), width: 520)
        #expect(stepped.height - wide.height > 15)
    }

    /// The reason is the row's point: it runs to two lines in a list, and
    /// to all of its words at an accessibility text size.
    @Test func aReasonIsCutAtTwoLinesAndNotAtAllAtAnAccessibilityTextSize() async throws {
        let long = String(repeating: "The rota has shown Dmitri on Fri 20 Nov since Wed 18 Nov. ", count: 4)
        let two = try await ink(head(line: long, project: lantern), width: 330)
        let all = try await ink(head(line: long, project: lantern).environment(\.dynamicTypeSize, .accessibility2), width: 330)
        let one = try await ink(head(line: "Due today", project: lantern), width: 330)
        #expect(two.height - one.height > 15 && two.height - one.height < 25, "two lines, and no more")
        #expect(all.height - two.height > 30, "every line of it")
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

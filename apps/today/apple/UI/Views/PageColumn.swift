import SwiftUI
import TodayCore

/// What stands in the page column of the arrangement that leads with Next
/// (`Arrangement.next`), from what was opened, what was selected and what
/// Next holds. In order: the page that was opened, whatever it is; else the
/// page of the row of Next that was selected; else the page of the first
/// thing to work on, in the order drawn (what is owed at a meeting about
/// to start stands above Next's own rows, and is the first then; while
/// today's plan is not saved, "Plan the day" leads Next, and the plan is
/// what stands there); else, where nothing to work on has a page, the list
/// of projects.
struct PageColumn: Equatable, Sendable {
    /// A row of Next that has a page: what a tap on it puts in the column.
    struct Entry: Equatable, Sendable {
        /// The row as the day names it: "row:task:t-vendor".
        var id: String
        var route: TodayRoute
    }

    /// The page. Nil is the list of projects.
    var route: TodayRoute?
    /// It was opened from somewhere (a line, a chip, a link) over what stood
    /// here, and has the way back to it.
    var back = false
    /// The row of Next whose page it is, as the day names it: that row is
    /// drawn as selected. Nil where the page is no row's.
    var row: String?

    /// The rows of the things to work on that have a page, in the order
    /// the day draws them: what is owed at a meeting that is on or about
    /// to start, which stands above that meeting, then Next's own, and
    /// then the ones the line under them opens to where Next holds more
    /// (`PanePresentation.nextRows`).
    static func entries(of pane: PanePresentation) -> [Entry] { entries(of: pane.nextRows) }

    /// Next's rows that have a page, in its order: the plan's first while
    /// it leads, which has the plan's page.
    static func entries(of next: NextPresentation) -> [Entry] { entries(of: next.listed) }

    /// A row whose records are not read yet has no page: it opens nothing.
    private static func entries(of rows: [Row]) -> [Entry] {
        rows.compactMap { row in
            guard row.trailing != .waits, let route = row.page else { return nil }
            return Entry(id: PaneItem.row(row).id, route: route)
        }
    }

    /// - Parameters:
    ///   - path: the pages opened, the last on top.
    ///   - selected: the row that was selected, as the day names it. One
    ///     that Next no longer holds counts as none.
    static func of(path: [TodayRoute], selected: String?, entries: [Entry]) -> PageColumn {
        if let opened = path.last {
            return PageColumn(route: opened, back: true, row: entries.first { $0.route == opened }?.id)
        }
        let entry = entries.first { $0.id == selected } ?? entries.first
        return PageColumn(route: entry?.route, row: entry?.id)
    }
}

extension Row {
    /// The page of the thing a row of the day is: a task's, a suggested
    /// task's, or the page its line opens. Nil for a row that is no thing
    /// with a page: a routine, what yesterday left, the wrap.
    var page: TodayRoute? {
        if case let .page(route) = trailing { return route }
        switch body {
        case let .task(card): return .task(card.id)
        case let .heard(item): return .task(item.id)
        case let .urgent(card): return .task(card.id)
        default: return nil
        }
    }
}

extension Row {
    /// The part of the row's thing that a first step is taken in: the
    /// reply for Answer, the brief for Start a session. Nil for a step
    /// that leaves the app (Open, Join), and where the thing holds no
    /// such part.
    func part(of step: FirstStep) -> StartPart? {
        let (reply, brief): (ReplyCard?, SessionBrief?) =
            switch body {
            case let .task(card): (card.reply, card.brief)
            case let .heard(item): (item.reply, item.session)
            default: (nil, nil)
            }
        switch step.kind {
        case .answer: return reply.map { .reply($0.id) }
        case .session: return brief.map { .brief($0.id) }
        case .open, .join: return nil
        }
    }
}

extension EnvironmentValues {
    /// The row of Next whose page stands in the page column beside the day,
    /// as the day names it ("row:task:t-vendor"): it is drawn as selected,
    /// and says so. Nil where a row opens in place.
    @Entry var selectedRow: String?
}

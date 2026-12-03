import Foundation

@testable import TodayCore

/// A pane as indented text: what a reader checks a moment's order by. Its
/// parts, each under its name, in the order drawn.
func outline(_ pane: PanePresentation) -> String {
    var out: [String] = ["ground: \(pane.ground.rawValue), lead: \(pane.lead ?? "-")", "bar: \(pane.bar.dateShort), \(pane.bar.projects.title)"]
    func item(_ item: PaneItem) -> String {
        switch item {
        case let .update(row):
            let end =
                switch row.end {
                case let .pill(pill)?: " [\(pill.word)]"
                case let .count(count)?: " \(count)"
                case nil: ""
                }
            return "update \(row.name)\(end): \(row.when) \(row.items.first?.text ?? "") {\(row.items.count)}"
        case let .priorities(priorities):
            func line(_ line: PriorityLine) -> String {
                "\(line.name)[\(line.stripe.flag?.rawValue ?? "-")\(line.stripe.suggested ? "?" : "")] \(line.suggestion ?? line.standing ?? "")"
            }
            // The lines drawn, then the ones behind the fold after its words.
            let folded = priorities.more.map { " || \($0): " + priorities.rest.map(line).joined(separator: " | ") } ?? ""
            return "priorities: " + (priorities.empty ?? priorities.lines.map(line).joined(separator: " | ") + folded)
        case let .earlier(earlier):
            return "earlier: \(earlier.count) - "
                + earlier.entries.map { entry in
                    switch entry {
                    case let .row(row): "\(row.title) (\(row.line ?? ""))"
                    case let .meeting(meeting): "\(meeting.start) \(meeting.title)"
                    case let .line(line): "\(line.time) \(line.text)"
                    }
                }.joined(separator: " / ")
        case let .row(row):
            let ends =
                switch row.trailing {
                case .tick: "tick"
                case .page: ">"
                case .opens: "v"
                case .waits: "-"
                }
            // Its first step is a button beside what ends it, on its reason's line; its project stands before that reason.
            let step = row.step.map { " [\($0.title)]" } ?? ""
            let project = row.project.map { "{\($0.name)} " } ?? ""
            return
                "row[\(row.state.rawValue)] \(row.id): \(row.title) | \(project)\(row.line ?? "") | \(row.stripe.flag?.rawValue ?? "-")\(row.stripe.suggested ? "?" : "") | pills=\(row.chips.pills.map(\.word)) | \(ends)\(step)"
        case let .meeting(m):
            let tie = m.tie.map { " tied\($0.second ? "+" : "")\($0.last ? "." : "")\($0.toChoose ? "?" : "")" } ?? ""
            return
                "meeting\(m.live ? "!" : "")\(m.off ? " off" : "")\(tie): \(m.start)-\(m.end) \(m.title) \(m.until ?? "") | \(m.line ?? "")\(m.step.map { " [\($0.title)]" } ?? "")"
        case let .unfinished(u): return "unfinished: \(u.line)"
        case let .line(line):
            switch line.opens {
            case let .page(route): return "line: \(line.title) > \(route)"
            case let .looksDone(rows): return "line: \(line.title) v [\(rows.map(\.title).joined(separator: " / "))]"
            }
        case let .note(n): return "note: \(n.text)"
        }
    }
    out.append("above:")
    out += pane.above.map { "  " + item($0) }
    out.append("updates: \(pane.updates?.door.title ?? "-")")
    out += (pane.updates?.items ?? []).map { "  " + item($0) }
    out.append("next: \(pane.next.empty ?? "")")
    for row in pane.next.rows { out.append("  (\(row.rule)) " + item(.row(row.row))) }
    out += pane.next.lines.map { "  " + item(.line($0)) }
    out.append("below:")
    out += pane.below.map { "  " + item($0) }
    out.append("clock:")
    out += pane.clock.map { "  " + item($0) }
    return out.joined(separator: "\n")
}

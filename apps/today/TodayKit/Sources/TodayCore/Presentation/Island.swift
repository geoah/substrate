import Foundation

// A quick prototype (proposal: the island): the day as three tabs, Timeline,
// Tasks and Updates, each a plain list of typed records. Built straight from
// the day's records, without the pane's rules, so the layout can be judged
// first and the rules put back after.

/// The three tabs' records.
public struct IslandPresentation: Codable, Equatable, Sendable {
    public var timeline: [IslandEntry] = []
    public var tasks: [IslandTask] = []
    public var updates: [IslandUpdate] = []
    /// Every project a task or an update names, by name.
    public var projects: [IslandProject] = []
    public init() {}
}

public struct IslandProject: Codable, Equatable, Hashable, Sendable, Identifiable {
    public var id: String
    public var name: String
    public var hue: Int
    public var tasks: Int
    public var updates: Int
}

public struct IslandPerson: Codable, Equatable, Hashable, Sendable {
    public var name: String
    public var initials: String
    public var hue: Int
}

/// Something that bears on an entry: what it made, what it was made from.
public struct IslandRelated: Codable, Equatable, Hashable, Sendable, Identifiable {
    public enum Kind: String, Codable, Sendable {
        /// A transcript or notes of the meeting.
        case transcript
        /// A task made from it.
        case task
        /// A task suggested from it, not yet taken.
        case suggestion
        /// A message, a mail, a document that bears on it.
        case context
    }

    public var id: String
    public var kind: Kind
    public var title: String
    public var detail: String?
    public var url: String?
    public var at: Date?
    public var done = false
}

/// One thing on the day's time line.
public struct IslandEntry: Codable, Equatable, Hashable, Sendable, Identifiable {
    public enum Kind: String, Codable, Sendable { case meeting, routine, task }

    public var id: String
    public var kind: Kind
    public var title: String
    public var start: Date
    public var end: Date?
    public var done = false
    public var people: [IslandPerson] = []
    public var place: String?
    public var join: String?
    public var page: String?
    /// What it is for, in a sentence.
    public var about: String?
    public var project: String?
    public var related: [IslandRelated] = []
}

/// One open task.
public struct IslandTask: Codable, Equatable, Hashable, Sendable, Identifiable {
    public var id: String
    public var title: String
    public var details: String?
    public var project: String?
    public var flag: Flag?
    public var urgent: Bool
    public var suggested: Bool
    public var due: Date?
    public var dueDay: String?
    public var reason: String?
    public var people: [IslandPerson] = []
    public var source: IslandRelated?
    public var created: Date
}

/// One item of a project's updates.
public struct IslandUpdate: Codable, Equatable, Hashable, Sendable, Identifiable {
    public var id: String
    public var project: String
    public var at: Date
    public var text: String
    public var fresh: Bool
    public var people: [IslandPerson] = []
    public var sources: [IslandRelated] = []
}

extension DayEngine {
    /// The three tabs, from the day's records.
    public var island: IslandPresentation {
        var out = IslandPresentation()
        let start = day.startOfToday, end = day.startOfTomorrow

        // Timeline: the routines' slots, the meetings, the tasks due at a time today, and what was done today.
        for occurrence in day.occurrences where occurrence.slot >= start && occurrence.slot < end {
            let name = day.series[occurrence.series]?.name ?? "Routine"
            out.timeline.append(IslandEntry(
                id: occurrence.id, kind: .routine, title: name, start: occurrence.slot, done: day.logs[occurrence.id] != nil))
        }
        for meeting in day.meetings where meeting.start < end && meeting.end > start {
            out.timeline.append(entry(meeting))
        }
        for task in day.tasks where task.isOpen {
            if let due = task.dueAt, due >= start, due < end {
                out.timeline.append(IslandEntry(id: task.path, kind: .task, title: task.name, start: due, project: projectID(task.list)))
            }
        }
        for task in day.tasks where task.status == .done {
            if let at = task.completedAt, at >= start, at < end {
                out.timeline.append(IslandEntry(id: task.path, kind: .task, title: task.name, start: at, done: true, project: projectID(task.list)))
            }
        }
        out.timeline.sort { ($0.start, $0.id) < ($1.start, $1.id) }

        // Tasks: every open or suggested one, the urgent and flagged first.
        out.tasks = day.tasks.filter { $0.isOpen || $0.isProposed }.map { task in
            IslandTask(
                id: task.path, title: task.name, details: task.details, project: projectID(task.list), flag: task.shownFlag,
                urgent: task.urgent, suggested: task.isProposed, due: task.dueAt, dueDay: task.dueDay.map { "\($0)" },
                reason: task.reason, people: task.people.compactMap(person), source: task.origin.map { source($0, at: task.originAt) },
                created: task.createdAt)
        }.sorted { a, b in
            let ra = a.urgent ? 0 : a.flag == .high ? 1 : a.flag == .medium ? 2 : 3
            let rb = b.urgent ? 0 : b.flag == .high ? 1 : b.flag == .medium ? 2 : 3
            return (ra, b.created) < (rb, a.created)
        }

        // Updates: every digest's items, the newest first.
        for digest in day.digests {
            let mark = day.marks[digest.key]
            for (index, item) in digest.items.enumerated() {
                out.updates.append(IslandUpdate(
                    id: "\(digest.key)#\(index)", project: digest.key, at: item.at, text: item.text,
                    fresh: mark.map { item.at > $0 } ?? true, people: item.people.compactMap(person),
                    sources: item.sources.map { source($0, at: nil) }))
            }
        }
        out.updates.sort { $0.at > $1.at }

        // Projects: the ones named, by name.
        var keys = Set(out.tasks.compactMap(\.project))
        keys.formUnion(out.updates.map(\.project))
        out.projects = keys.map { key in
            IslandProject(
                id: key, name: projectName(key), hue: Words.hue(key),
                tasks: out.tasks.filter { $0.project == key }.count, updates: out.updates.filter { $0.project == key }.count)
        }.sorted { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }
        return out
    }

    private func entry(_ meeting: Meeting) -> IslandEntry {
        var entry = IslandEntry(
            id: meeting.path, kind: .meeting, title: meeting.title, start: meeting.start, end: meeting.end,
            done: meeting.end <= day.now, place: meeting.place, join: meeting.join, page: meeting.page)
        entry.people = meeting.people.map { p in
            let name = p.contact.flatMap { day.person($0)?.name } ?? p.name
            return IslandPerson(name: name, initials: Words.initials(name, last: true), hue: Words.hue(p.contact ?? name.lowercased()))
        }
        let dossier = day.dossier(meeting)
        entry.about = purpose(of: dossier)
        var related: [IslandRelated] = []
        var seen: Set<String> = []
        // What the meeting made: tasks whose origin is a record written during it or soon after.
        let window = (meeting.start.addingTimeInterval(-300), meeting.end.addingTimeInterval(3 * 3600))
        for task in day.tasks {
            guard let at = task.originAt, at >= window.0, at <= window.1, let origin = task.origin else { continue }
            if isTranscript(origin), seen.insert(origin).inserted {
                related.append(source(origin, at: at, kind: .transcript))
            }
            if seen.insert(task.path).inserted {
                related.append(IslandRelated(
                    id: task.path, kind: task.isProposed ? .suggestion : .task, title: task.name, detail: task.reason, at: task.createdAt,
                    done: task.status == .done))
            }
        }
        // What the dossier ties to it.
        for task in tasks(of: meeting) where seen.insert(task.path).inserted {
            related.append(IslandRelated(
                id: task.path, kind: task.isProposed ? .suggestion : .task, title: task.name, detail: task.reason, at: task.createdAt))
        }
        for link in dossier?.links ?? [] where link.task == nil {
            let key = link.record ?? link.id
            guard seen.insert(key).inserted else { continue }
            let kind: IslandRelated.Kind = link.record.map(isTranscript) == true ? .transcript : .context
            related.append(IslandRelated(
                id: link.id, kind: kind, title: link.title ?? link.label, detail: link.why ?? link.quote, url: link.url, at: link.at))
        }
        entry.related = related
        return entry
    }

    private func isTranscript(_ path: String) -> Bool {
        let p = path.lowercased()
        return p.contains("transcript") || p.contains("debrief") || p.contains("meeting/") || p.contains("recording")
    }

    private func source(_ path: String, at: Date?, kind: IslandRelated.Kind = .context) -> IslandRelated {
        let page = day.sources[path]
        let kindName = path.split(separator: "/").dropLast().last.map(String.init) ?? "record"
        let title = [page?.name, page?.group].compactMap(\.self).joined(separator: ", ")
        return IslandRelated(
            id: path, kind: isTranscript(path) ? .transcript : kind, title: title.isEmpty ? kindName.capitalized : title,
            detail: page?.author, url: page?.url, at: at)
    }

    private func person(_ path: String) -> IslandPerson? {
        guard let p = day.person(path) else { return nil }
        return IslandPerson(name: p.name, initials: Words.initials(p.name, last: true), hue: Words.hue(path))
    }

    private func projectID(_ list: String?) -> String? { list ?? TodayKinds.unfiled }

    private func projectName(_ key: String) -> String {
        key == TodayKinds.unfiled ? "No project" : day.list(key)?.name ?? key
    }
}

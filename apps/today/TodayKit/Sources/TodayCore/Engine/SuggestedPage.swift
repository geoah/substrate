import Foundation
import SubstrateCore

// The suggested tasks' page: one row a suggestion, in groups by what the
// assistant's check found, under a filter by project, with one Save for
// the page. Nothing is chosen for the owner: a row is answered by
// choosing, a group's head takes the assistant's answer for every row of
// it, and the Save writes exactly what was chosen.

extension DayEngine {
    /// The groups of the page, in the order they are answered in.
    enum SuggestedGroup: String, CaseIterable {
        /// Its check says someone is waiting on the owner.
        case waiting
        /// The assistant would make it a task.
        case task
        /// The check could not tell whose it is or whether it was done.
        case unsure
        /// No check has looked at it yet.
        case unchecked
        /// The assistant would close it: a task already, done, or not the
        /// owner's. Closed until it is opened.
        case dropped

        var title: String {
            switch self {
            case .waiting: "Someone is waiting"
            case .task: "Moss would make a task"
            case .unsure: "Moss is not sure"
            case .unchecked: "Not checked yet"
            case .dropped: "Moss would drop"
            }
        }

        /// What the view keeps the group open or closed under.
        var id: String { "suggested:" + rawValue }
    }

    /// The group a suggestion stands in.
    func suggestedGroup(_ task: TaskItem) -> SuggestedGroup {
        guard let advice = advice(task) else { return .unchecked }
        if advice.drops { return .dropped }
        if advice.waiting != nil { return .waiting }
        return advice.unsure ? .unsure : .task
    }

    // MARK: Who asked

    /// What a suggestion's row says of who asked and when.
    struct AskedLine: Equatable {
        var line: String
        /// The contact the line names, by path: the chips under it leave
        /// that one out, so nobody is named twice.
        var person: String?
        /// The line says who is waiting: the opened row does not say it again.
        var waits: Bool
    }

    /// Who asked, as the task's advice names them (`asker`, today 8, which
    /// code wrote from the message the task was made from), and nobody
    /// where it does not say: a row never guesses who asked.
    func askedBy(_ task: TaskItem) -> String? { advice(task)?.asker }

    /// When a task was asked for: when its advice says the message it was
    /// made from was said (`askedAt`, today 8), else when its own record
    /// says its words were.
    func askedAt(_ task: TaskItem) -> Date? { advice(task)?.askedAt ?? task.originAt }

    /// Who asked for a task and when, as every line that says so reads it:
    /// a suggestion's row ("Lena, Tue 1 Dec 18:55"), the reason of a row of
    /// Next ("Lena asked Tue 1 Dec 18:55"), who waits on a project ("Lena
    /// is waiting: …"), the line under a reply's quoted ask, and where a
    /// reply goes ("To Lena, direct message").
    struct Asking: Equatable {
        /// The person as a sentence names them: "Lena".
        var who: String
        /// The contact, where the task names the one who asked.
        var person: Person?
        var at: Date?
    }

    /// Nil where the task's advice names nobody.
    func asking(_ task: TaskItem) -> Asking? {
        guard let name = askedBy(task) else { return nil }
        let (who, person) = askerName(name, among: task.people.compactMap(day.person))
        return Asking(who: who, person: person, at: askedAt(task))
    }

    /// Who asked, as a row names them: the contact's name inside a
    /// sentence where the task names that contact, else the first word of
    /// the name as it was written, so every row says a person the same way
    /// ("Lena", "Andrei").
    func askerName(_ name: String, among people: [Person]) -> (short: String, person: Person?) {
        if let person = people.first(where: { names(name, $0) }) { return (person.short, person) }
        let written = Words.written(name)
        return (written.split(separator: " ").first.map(String.init) ?? written, nil)
    }

    /// Whether a name written in a record is a contact's: its name or the
    /// name it has inside a sentence, without case.
    func names(_ written: String, _ person: Person) -> Bool {
        let key = Words.written(written).lowercased()
        return key == person.name.lowercased() || key == person.short.lowercased()
    }

    /// The people a check's words name where it says who waits: "Ana Lima
    /// and Ben Ortiz" is two.
    static func names(in text: String) -> [String] {
        text.replacingOccurrences(of: " & ", with: " and ").components(separatedBy: " and ")
            .flatMap { $0.components(separatedBy: ", ") }
            .map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
    }

    /// Whether words are written as a person's name is: one to four words,
    /// each starting with a capital. "Marcus Bell" is; "The pilot group"
    /// and "two people in #launch" are not.
    static func isPersonName(_ text: String) -> Bool {
        let words = text.split(separator: " ")
        return (1 ... 4).contains(words.count) && words.allSatisfy { $0.first?.isUppercase == true }
    }

    /// A person as every row names them, so nobody is "Marcus Bell" on one
    /// row and "Marcus" on the next: the contact's own name inside a
    /// sentence where the task names that contact, else the first word of
    /// the name as it was written (`askerName`). Words that are not
    /// written as a person's name is are left as they are: a check's free
    /// words may name a group.
    func rowName(_ written: String, among people: [Person]) -> String {
        if let person = people.first(where: { names(written, $0) }) { return person.short }
        let name = Words.written(written)
        return DayEngine.isPersonName(name) ? DayEngine.short(name) : written
    }

    /// Who a task's check says is waiting, each as a row names them: who
    /// its sentence names ("Ana Lima, since Monday 23 November"). Empty
    /// where it says nobody waits.
    func checkedWaiters(_ task: TaskItem) -> [String] {
        guard let waiting = advice(task)?.waiting else { return [] }
        let people = task.people.compactMap(day.person)
        if let parts = DayEngine.waitingParts(waiting) { return DayEngine.names(in: parts.name).map { rowName($0, among: people) } }
        // Words in another shape: what stands before their first comma, where that is short enough to be a name.
        let name = waiting.prefix { $0 != "," }.trimmingCharacters(in: .whitespaces)
        return [name.isEmpty || name.count > 40 ? "Someone" : rowName(name, among: people)]
    }

    /// Who waits for a task, each as a row names them: who asked, as its
    /// advice names them, else who its check's sentence says. Empty where
    /// nobody is said to wait.
    func waiters(_ task: TaskItem) -> [String] {
        guard advice(task)?.waiting != nil else { return [] }
        if let asking = asking(task) { return [asking.who] }
        return checkedWaiters(task)
    }

    /// The same in a word or two, "Lena", "Ana and Ben": nil where nobody
    /// is said to wait.
    func waiter(_ task: TaskItem) -> String? {
        let names = waiters(task)
        return names.isEmpty ? nil : Words.list(names)
    }

    /// The line of a suggestion's row: who asked and when, where its advice
    /// says who ("Lena, Tue 1 Dec 18:55"); else who is waiting and since
    /// when, in the check's own words in the frame every row says them in
    /// ("Wei is waiting since Thu 19 Nov", as its row of Next says it);
    /// else when its words were said and who it is with ("Heard Wed 18 Nov
    /// 21:37, with Kenji"), or when the suggestion was written where its
    /// record says no more.
    func askedLine(_ task: TaskItem) -> AskedLine {
        let people = task.people.compactMap(day.person)
        let waiting = advice(task)?.waiting
        if let asking = asking(task) {
            let who = asking.who
            // The check's sentence says the same person waits: said once, by the line.
            let same = waiting.map { $0.lowercased().hasPrefix((who.split(separator: " ").first.map(String.init) ?? who).lowercased()) } ?? true
            return AskedLine(line: asking.at.map { "\(who), \(dateTime($0))" } ?? who, person: asking.person?.path, waits: same)
        }
        if let waiting {
            let person = people.first { waiting.lowercased().hasPrefix($0.name.lowercased()) || waiting.lowercased().hasPrefix($0.short.lowercased() + ",") }
            // The check's words as a row of Next says them: one line, and the same on both.
            return AskedLine(line: waits(waiting, among: people), person: person?.path, waits: true)
        }
        var line = task.originAt.map { "Heard \(dateTime($0))" } ?? "Suggested \(dateTime(task.createdAt))"
        if let person = people.first { line += ", with \(person.short)" }
        return AskedLine(line: line, person: people.first?.path, waits: false)
    }

    // MARK: A row

    /// A suggestion as a row of the page, which is a task's row as its row
    /// of Next is: the assistant's mark, its project while the page lists
    /// every project, its line of who asked, what the assistant would do,
    /// its tick and its menu, and under them what it opens to. One the
    /// owner answered in words is drawn with what was said, while that
    /// exchange is here, and has neither tick nor menu: it is answered.
    /// Nil for one that is with the assistant and has no more to show.
    /// - Parameter named: the page lists every project, so the row says
    ///   which it is on. Narrowed to one, the filter's line says it.
    func rowItem(_ task: TaskItem, named: Bool = true) -> SuggestedItem? {
        var item: SuggestedItem
        if correction(of: task) != nil {
            guard let told = toldItem(task) else { return nil }
            item = told
        } else {
            item = suggestedItem(task, own: false, named: true)
            item.tick = suggestedTick(task)
            item.menu = rowMenu(task)
        }
        if named { item.project = rowProject(task) }
        // What is with the assistant says so, in its hue, where an open one says what it would do.
        if item.told != nil { (item.advised, item.chosen) = ("With Moss", nil) }
        let asked = askedLine(task)
        item.asked = asked.line
        // The line has said who: nothing the opened row holds says it again.
        if let person = asked.person { item.chips.people.removeAll { $0.id == person } }
        if asked.waits { item.waiting = nil }
        return item
    }

    /// A suggestion's place in its group: a flagged project's first, in
    /// flag order, then the newest first. A pick moves nothing, so a row
    /// never jumps under a tap.
    func suggestedOrder(_ a: TaskItem, _ b: TaskItem) -> Bool {
        (priorityOrder(a.list), heard(b), b.id) < (priorityOrder(b.list), heard(a), a.id)
    }

    // MARK: The filter by project

    /// What a suggestion on no project is filed under.
    static let noProject = "none"

    /// The project the page is narrowed to, as the device holds it: a
    /// list's id, `none`, or nil for every project.
    var suggestedFilter: String? { day.drafts.filters.suggested }

    func suggestedKey(_ task: TaskItem) -> String { day.list(task.list)?.id ?? DayEngine.noProject }

    /// "Show": every project that has a suggestion, the flagged ones
    /// first in flag order, then the rest by name, then what is on no
    /// project, each with how many it has. The one chosen stays listed
    /// when its last suggestion is answered.
    func suggestedFilterDoor(_ tasks: [TaskItem]) -> Door {
        let chosen = suggestedFilter
        var counts: [String: Int] = [:]
        for task in tasks { counts[suggestedKey(task), default: 0] += 1 }
        let flagged = priorities.filter { counts[$0.id] != nil || chosen == $0.id }
        let others = day.lists.filter { list in (counts[list.id] != nil || chosen == list.id) && !flagged.contains { $0.id == list.id } }
        var rows = [
            OptionRow(
                id: "all", name: "All projects", selected: chosen == nil, count: String(tasks.count), command: .filter(.suggested(project: nil)))
        ]
        rows += (flagged + others).map { list in
            OptionRow(
                id: list.id, name: pathName(list), selected: chosen == list.id, icon: .tile(tile(list)), count: String(counts[list.id] ?? 0),
                command: .filter(.suggested(project: list.id)))
        }
        if counts[DayEngine.noProject] != nil || chosen == DayEngine.noProject {
            rows.append(
                OptionRow(
                    id: DayEngine.noProject, name: "On no project", selected: chosen == DayEngine.noProject,
                    count: String(counts[DayEngine.noProject] ?? 0), command: .filter(.suggested(project: DayEngine.noProject))))
        }
        // A project that is gone, or one the filter never named, reads as every project.
        if !rows.contains(where: \.selected) { rows[0].selected = true }
        let selected = rows.first(where: \.selected)
        return Door(id: "project", label: "Show", value: selected?.name ?? "All projects", icon: selected?.icon, options: OptionList(.round, rows))
    }

    // MARK: The page

    var suggestedPage: SuggestedPage {
        // Every suggestion the page can draw: the ones to answer, and the ones answered in words while their exchange is here.
        let told = day.tasks.filter { $0.isProposed && correction(of: $0) != nil && toldItem($0) != nil }
        let all = proposed + told
        let door = suggestedFilterDoor(all)
        let chosen = door.options.selected.flatMap { $0.id == "all" ? nil : $0.id }
        let listed = all.filter { chosen == nil || suggestedKey($0) == chosen }.sorted(by: suggestedOrder)
        let groups = SuggestedGroup.allCases.compactMap { group -> SuggestedPage.Group? in
            let tasks = listed.filter { suggestedGroup($0) == group }
            guard !tasks.isEmpty else { return nil }
            let open = tasks.filter { correction(of: $0) == nil }
            var items = tasks.compactMap { rowItem($0, named: chosen == nil) }
            // Where the head of the group says what Moss would do, a row does not say it again.
            if group == .task || group == .unsure { for index in items.indices where items[index].told == nil { items[index].advised = nil } }
            // Moss's answer for every row that has one and no pick yet.
            let taking = open.filter { pick($0) == nil && advised($0) != nil }
            let take: ButtonPresentation? =
                taking.isEmpty
                ? nil
                : ButtonPresentation(
                    DayEngine.takeWords(taking: taking.count, of: open.count),
                    role: .secondary, command: .suggestAdvised(taking.map(\.id)))
            return SuggestedPage.Group(
                id: group.id, title: group.title, count: open.isEmpty ? nil : String(open.count), closed: group == .dropped, take: take, items: items)
        }
        // The page's one Save: exactly the rows it lists that an answer was chosen for.
        let answered = listed.filter { correction(of: $0) == nil && pick($0) != nil }
        return SuggestedPage(
            // How the page is answered, said once, in the page: the bar at its bottom says only what its Save will do.
            filter: all.isEmpty ? nil : door, hint: groups.isEmpty ? nil : DayEngine.answeringHint, groups: groups,
            save: SaveBar(
                line: savingLine(answered),
                // With nothing chosen it is "Save" alone, and cannot be pressed: the page says how to choose.
                save: ButtonPresentation(
                    answered.isEmpty ? "Save" : "Save \(answered.count) \(answered.count == 1 ? "answer" : "answers")", role: .primary, wide: true,
                    enabled: !answered.isEmpty, command: .saveSuggested(answered.map(\.id), words: [:]))),
            empty: groups.isEmpty ? (chosen == nil ? "Nothing suggested is waiting for an answer." : "Nothing suggested here is waiting for an answer.") : nil)
    }

    /// A group's button that takes the assistant's answer for its rows:
    /// alone for one row, "for both" for two, "for all 8" from three, and
    /// "for 3 of 8" where some of them have an answer already.
    static func takeWords(taking: Int, of open: Int) -> String {
        if open == 1 { return "Take Moss's answer" }
        guard taking == open else { return "Take Moss's answer for \(taking) of \(open)" }
        return open == 2 ? "Take Moss's answer for both" : "Take Moss's answer for all \(open)"
    }

    /// How the suggested tasks' page is answered: said once, in the page.
    static let answeringHint = "Choose an answer on any row. Nothing is written until you save."

    /// What the Save will do, in one sentence, its numbers in digits as
    /// the button under it has them ("Save 15 answers"): "12 are kept as
    /// tasks, 1 is closed as done and 2 are closed as not done." Nil while
    /// nothing is chosen: the bar is then its Save alone, and the page
    /// says how to choose (`answeringHint`).
    func savingLine(_ answered: [TaskItem]) -> String? {
        var counts = [0, 0, 0, 0]
        for task in answered { if let pick = pick(task) { counts[pick.counted] += 1 } }
        func part(_ count: Int, _ one: String, _ many: String) -> String? {
            count == 0 ? nil : "\(count) \(count == 1 ? one : many)"
        }
        let parts = [
            part(counts[0], "is kept as a task", "are kept as tasks"), part(counts[1], "is closed as done", "are closed as done"),
            part(counts[2], "is closed as not done", "are closed as not done"),
            part(counts[3], "is marked a bad suggestion", "are marked bad suggestions"),
        ].compactMap { $0 }
        return parts.isEmpty ? nil : Words.list(parts) + "."
    }
}

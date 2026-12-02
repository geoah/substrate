import Foundation
import SubstrateCore

// Suggested tasks: a `tasks/task` in `proposed`. Its options, always: make
// it a task, already done, dismiss, and the owner's own words ("Other",
// where the repository keeps them). Drawn alone, above a Save of its own,
// the assistant's answer is selected where it is to make the task; an
// answer that would close the suggestion carries the Suggested pill and is
// never selected for the owner, and where the assistant is not sure no
// option is marked at all. Nothing takes effect until Save. They are
// answered on a page of their own (SuggestedPage.swift), one row each,
// where nothing is selected until the owner chooses.

extension DayEngine {
    static let fadeRule = "Not answered, a suggestion is gone after a week with nothing new said about it. What was said stays in memory."

    /// When a suggestion was heard: when what it was made from was said,
    /// else when its record was written, which is all an older record says.
    func heard(_ task: TaskItem) -> Date { task.originAt ?? task.createdAt }

    /// Since when nothing new was said about a suggestion, as the `fade`
    /// function counts it (today 7): the latest of when it was heard, the
    /// newest message of the thread it was made in where a check read one,
    /// and the end of the day it is for.
    func quietSince(_ task: TaskItem) -> Date {
        var at = heard(task)
        if let last = day.advice[task.id]?.quietSince, last > at, last <= now { at = last }
        if let due = task.dueDay {
            let end = due.adding(days: 1, in: calendar).start(in: calendar)
            if end > at { at = end }
        }
        return at
    }

    /// How far a suggestion has faded, by the days nothing new was said
    /// about it. A thread still answered in keeps it, and so does a day it
    /// is for that has not passed. Its age is said from when it was heard,
    /// so one written late is as old as its words.
    func fade(_ task: TaskItem) -> SuggestedItem.Fade {
        func days(since at: Date) -> Int {
            max(0, calendar.dateComponents([.day], from: calendar.startOfDay(for: at), to: day.startOfToday).day ?? 0)
        }
        let quiet = days(since: quietSince(task))
        if quiet >= 7 {
            return .init(
                level: 3, label: (quiet == 7 ? "A week with nothing new." : "Over a week with nothing new.") + " It is gone tonight unless you answer.")
        }
        if quiet >= 5 {
            let gone = calendar.date(byAdding: .day, value: 7 - quiet, to: day.startOfToday) ?? now
            return .init(level: 2, label: "Fading. Gone on \(Words.weekday(gone, calendar)).")
        }
        if quiet == 4 { return .init(level: 1, label: "Starts to fade tomorrow.") }
        let age = days(since: heard(task))
        return .init(
            level: 0, label: age == 0 ? "New today." : age == 1 ? "Since yesterday." : "\(Words.num(age)) days old. It is gone after a week with nothing new.")
    }

    /// Where a suggestion came from, in one phrase. "Heard" only where the
    /// record says when it was said: the time a suggestion was written is
    /// not when anyone said anything.
    func origin(_ task: TaskItem) -> String {
        var text = task.originAt.map { "Heard \(Words.when($0, now: now, calendar))" } ?? "Suggested \(Words.when(task.createdAt, now: now, calendar))"
        if let origin = task.origin, let reference = RecordReference(path: origin) {
            text += ", from \(article(kindDisplayName(reference.kind).lowercased()))"
        }
        if let person = task.people.first.flatMap(day.person) { text += ", with \(person.short)" }
        return text + "."
    }

    func article(_ noun: String) -> String {
        guard let first = noun.first else { return noun }
        return ("aeiou".contains(first) ? "an " : "a ") + noun
    }

    /// The line under "Make it a task".
    func taskEffect(_ task: TaskItem) -> String {
        var text = "A task"
        if let due = task.dueDay { text += " for \(Words.day(due.start(in: calendar, hour: 12), now: now, calendar))" }
        if let flag = task.flag { text += ", flagged \(flag.word)" }
        return text + "."
    }

    // MARK: Other: the owner's own words

    /// Whether the repository keeps what the owner says about a suggestion.
    var keepsCorrections: Bool { day.discovery.holds(TodayKinds.correction) }

    /// The owner's words about a suggested task, where they are newer than
    /// its last change: it is with the assistant and is not asked again.
    /// Once the task is changed (rewritten, say) it is a suggestion again.
    func correction(of task: TaskItem) -> Correction? {
        guard task.isProposed, let correction = day.corrections[task.path], correction.isAfter(task.updatedAt) else { return nil }
        return correction
    }

    /// A suggestion answered in words, drawn while its exchange is here:
    /// what was said and what the assistant answered, and no options.
    /// - Parameters:
    ///   - alone: on the task's own page, where it is drawn with or
    ///     without an exchange: the words were said either way.
    ///   - grouped: under its project's header, which names the project.
    func toldItem(_ task: TaskItem, alone: Bool = false, grouped: Bool = false) -> SuggestedItem? {
        guard let correction = correction(of: task) else { return nil }
        let exchange = day.exchanges.last { $0.subject == .task(task.id) }
        guard alone || exchange != nil else { return nil }
        var item = SuggestedItem(
            id: task.id, title: task.name, origin: origin(task), fade: fade(task),
            chips: Chips(project: grouped ? nil : chip(task.list), people: people(task)), stripe: stripe(task), options: .empty, pending: false,
            told: SuggestedItem.Told(words: correction.text, answer: exchange.map(answerCard)))
        item.links = day.links(for: task.origin)
        return item
    }

    /// The owner's pick for a suggestion, as the draft has it. "Other" is
    /// no pick where the repository does not keep such words, and "Not
    /// mine" none where its corrections cannot say why.
    func pick(_ task: TaskItem) -> SuggestedAnswer? {
        switch day.drafts.suggested[task.id] {
        case .other? where !keepsCorrections: nil
        case .notMine? where !keepsReasons: nil
        case let pick: pick
        }
    }

    /// The answers a suggestion is given, in the order they are drawn: the
    /// three the assistant may advise, "Not mine" where a correction can
    /// say so, and "Other" where the owner's words are kept.
    var suggestedAnswers: [SuggestedAnswer] {
        SuggestedAnswer.allCases.filter { answer in
            switch answer {
            case .other: keepsCorrections
            case .notMine: keepsReasons
            default: true
            }
        }
    }

    /// What the assistant's advice to drop a suggestion rests on: the task
    /// it is the same as, or the record that shows what the reason says.
    func evidence(_ advice: Advice) -> SuggestedItem.Evidence? {
        if advice.verdict == .merge, let same = advice.mergeInto.flatMap(day.task) {
            return SuggestedItem.Evidence(label: "You already have this as a task", task: taskLine(same))
        }
        guard advice.drops, let path = advice.evidence else { return nil }
        let label = advice.verdict == .settled || advice.answer == .done ? "What shows it is done" : "What Moss read"
        // A task that settles it is opened as a task; anything else where it came from.
        if let reference = RecordReference(path: path), reference.kind == TodayKinds.task, let task = day.task(reference.recordID) {
            return SuggestedItem.Evidence(label: label, task: taskLine(task))
        }
        let links = day.links(for: path)
        return links.isEmpty ? nil : SuggestedItem.Evidence(label: label, links: links)
    }

    /// The sentence the assistant's check quotes, where the suggestion's
    /// own words do not hold it already: said twice, it would only repeat.
    func proof(_ advice: Advice?, of task: TaskItem) -> String? {
        guard let quote = advice?.quote else { return nil }
        func flat(_ text: String) -> String {
            text.lowercased().split(whereSeparator: { !$0.isLetter && !$0.isNumber }).joined(separator: " ")
        }
        if let details = task.details, flat(details).contains(flat(quote)) { return nil }
        return quote
    }

    /// The answer that starts selected for a suggestion: the assistant's,
    /// where it would make the task (`Advice.preselects`). What it would
    /// drop, and what it is not sure of, start with none.
    func preselected(_ task: TaskItem) -> SuggestedAnswer? {
        day.advice[task.id].flatMap { $0.preselects ? $0.answer : nil }
    }

    /// What Save would apply to one suggestion: the owner's pick, else the
    /// answer that started selected; nil leaves it as it is.
    func pending(_ task: TaskItem) -> SuggestedAnswer? { pick(task) ?? preselected(task) }

    /// The answer the assistant's advice marks for a suggestion. Where it
    /// is not sure, and where it has not looked, it advises nothing.
    func advised(_ task: TaskItem) -> SuggestedAnswer? {
        day.advice[task.id].flatMap { $0.unsure ? nil : $0.answer }
    }

    static let answerNames: [SuggestedAnswer: String] = [
        .task: "Make it a task", .done: "Already done", .dismiss: "Dismiss", .notMine: DayEngine.notMineWords, .other: "Other",
    ]

    /// What the assistant would do with a suggestion, in words: "Moss:
    /// make it a task". Nil where it has not looked.
    func advisedWords(_ task: TaskItem) -> String? {
        guard let advice = day.advice[task.id] else { return nil }
        if advice.unsure { return "Moss is not sure" }
        return DayEngine.answerNames[advice.answer].map { "Moss: \(Words.low($0))" }
    }

    /// The assistant's doubt about a suggestion, as one quiet line: its
    /// check could not tell whose it is or whether it was done.
    func doubt(_ advice: Advice?) -> String? {
        guard let advice, advice.unsure else { return nil }
        return advice.reason.flatMap(Advice.kept).map { "Moss is not sure: \(Words.dot($0))" } ?? "Moss is not sure about this one."
    }

    /// - Parameters:
    ///   - own: drawn alone, with its own Save. Else it is a row of the
    ///     suggested tasks' page, whose one Save is the page's.
    ///   - whole: on the task's own page, which shows all of what was said
    ///     at once. Anywhere else a long text is its opening words until
    ///     all of it is asked for.
    ///   - named: its project is said in its chips, where nothing over it
    ///     names the project.
    func suggestedItem(_ task: TaskItem, own: Bool, whole: Bool = false, named: Bool? = nil) -> SuggestedItem {
        let advice = day.advice[task.id]
        let pick = pick(task)
        // Above its own Save the assistant's answer starts selected. As a row of the page, under one Save
        // for every row, nothing is selected until the owner chooses.
        let selected = own ? pick ?? preselected(task) : pick
        // The option the assistant's advice marks. Where it is not sure it advises nothing.
        let marked = advised(task)
        let lines: [SuggestedAnswer: String] = [
            .task: taskEffect(task), .done: "Closed. Nothing more is asked.", .dismiss: "Not a task. What was said stays in memory.",
            .notMine: "Dismissed, and kept for whoever suggests tasks: this was never yours to do.",
            .other: "Say what is wrong, or what to do instead.",
        ]
        let names = DayEngine.answerNames
        let options = OptionList(
            .round,
            suggestedAnswers.map { answer in
                OptionRow(
                    id: answer.rawValue, name: names[answer] ?? answer.rawValue, line: lines[answer], selected: selected == answer,
                    suggested: marked == answer, reason: marked == answer ? advice?.reason : nil,
                    command: .suggest(task.id, answer))
            })
        // The assistant objects once, in place, when the owner picks Dismiss
        // on something it thinks matters.
        var objection: SuggestedItem.Objection?
        if pick == .dismiss, let advice, advice.answer != .dismiss, let line = advice.objection {
            objection = SuggestedItem.Objection(line: line, note: "It is said once. Dismiss stands if you save it.")
        }
        let todo = selected != nil
        var item = SuggestedItem(
            id: task.id, title: task.name, origin: origin(task), quote: details(task),
            brief: whole ? nil : task.details.flatMap { Words.letters($0) > Words.excerptWholeLimit ? Brief(text: Words.excerpt($0)) : nil },
            fade: fade(task), chips: Chips(project: named ?? own ? chip(task.list) : nil, people: people(task)), stripe: stripe(task),
            options: options,
            other: selected == .other
                ? SuggestedItem.Other(
                    placeholder: "What is wrong, or what to do instead", note: "Kept for whoever suggests tasks, and sent to Moss with this one.")
                : nil,
            objection: objection,
            save: own
                ? SaveRow(
                    button: ButtonPresentation("Save", glyph: .done, role: .primary, enabled: todo, command: .saveSuggested([task.id], words: [:])))
                : nil,
            pending: todo)
        item.links = day.links(for: task.origin)
        item.proof = proof(advice, of: task)
        item.waiting = advice?.waiting.map { "Waiting on you: \(Words.dot($0))" }
        item.doubt = doubt(advice)
        item.evidence = advice.flatMap(evidence)
        item.advised = advisedWords(task)
        item.chosen = pick.flatMap { names[$0] }.map { "Your answer: \(Words.low($0))" }
        return item
    }

    /// A suggestion as a page's list draws it: as it was answered in words
    /// while that exchange is here, else with its options. Nil for one
    /// that is with the assistant and has nothing more to show.
    func listedSuggestion(_ task: TaskItem) -> SuggestedItem? {
        if correction(of: task) != nil { return toldItem(task) }
        return suggestedItem(task, own: true)
    }

    /// "Twelve made tasks, one already done, one dismissed and one told to Moss."
    func savedLine(_ counts: [Int]) -> String {
        func count(_ index: Int) -> Int { counts.indices.contains(index) ? counts[index] : 0 }
        let (made, done, dismissed, told) = (count(0), count(1), count(2), count(3))
        var parts: [String] = []
        if made > 0 { parts.append("\(Words.low(Words.num(made))) made \(made == 1 ? "a task" : "tasks")") }
        if done > 0 { parts.append("\(Words.low(Words.num(done))) already done") }
        if dismissed > 0 { parts.append("\(Words.low(Words.num(dismissed))) dismissed") }
        if told > 0 { parts.append("\(Words.low(Words.num(told))) told to Moss") }
        return parts.isEmpty ? "Nothing was changed." : Words.cap(Words.list(parts)) + "."
    }

    /// What matters about the ones to answer, in one line: how many are on
    /// the owner's priorities, how many the assistant would make tasks,
    /// and how many it would drop, which are not among them.
    func suggestedLine(_ waiting: [TaskItem], dropping: Int = 0) -> String {
        let flagged = Set(priorities.map(\.id))
        let onPriorities = waiting.filter { $0.list.map(flagged.contains) ?? false }.count
        let tasks = waiting.filter { preselected($0) == .task }.count
        var line =
            flagged.isEmpty
            ? "Grouped by project." : onPriorities == 0 ? "None is on your priorities." : "\(Words.num(onPriorities)) on your priorities."
        let make = "make \(Words.low(Words.num(tasks))) \(tasks == 1 ? "a task" : "tasks")"
        let drop = "drop \(Words.low(Words.num(dropping)))"
        if tasks > 0, dropping > 0 {
            line += " Moss would \(make) and \(drop)."
        } else if tasks > 0 {
            line += " Moss would \(make)."
        } else if dropping > 0 {
            line += " Moss would \(drop)."
        }
        return line
    }

    /// How many suggestions wait, as the plan and the wrap say it: the
    /// ones to answer, and the ones the assistant would drop apart.
    /// - Parameter verb: what the ones to answer do: "wait for an answer,
    ///   on a page of their own", "are still not answered".
    func suggestedCount(_ verb: (Int) -> String) -> String? {
        let (waiting, dropping) = (toAnswer.count, wouldDrop.count)
        if waiting == 0 {
            return dropping == 0 ? nil : "Moss would drop \(Words.low(Words.things(dropping, "suggestion"))), and nothing else waits for an answer."
        }
        let line = "\(Words.things(waiting, "suggested task")) \(verb(waiting))."
        return dropping == 0 ? line : line + " Moss would drop \(Words.low(Words.num(dropping))) more."
    }

    // MARK: In the day

    /// The suggested tasks, in the day: one row that opens their page.
    func suggestedRow(state: Row.State) -> Row? {
        // What Moss would drop is not counted, and never brings the row into the day by itself.
        let waiting = morningSuggested
        guard !waiting.isEmpty else { return nil }
        return Row(
            id: "suggested", glyph: .moss, title: "\(Words.things(waiting.count, "suggested task")) to answer",
            line: suggestedLine(waiting, dropping: wouldDrop.count), state: state,
            trailing: .page(.suggested),
            body: .suggested(
                PageRowCard(
                    line: "They open as a page, one row each. Nothing changes until you save.",
                    open: ButtonPresentation("Open the suggested tasks", role: .primary, wide: true, opens: .suggested))))
    }

    func heardRow(_ task: TaskItem, state: Row.State) -> Row {
        let item = toldItem(task) ?? suggestedItem(task, own: true)
        return Row(
            id: "heard:" + task.id, glyph: .task, title: task.name, line: item.origin, stripe: item.stripe, state: state, chips: item.chips,
            body: .heard(item))
    }
}

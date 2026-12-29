import Foundation
import SubstrateCore

// Suggested tasks: a `tasks/task` in `proposed`. One is a task as it
// stands: it can be done, put off and changed like any other, and changing
// what it says (its flag, its project, putting it on today) makes it the
// owner's. Nothing asks them to keep it first. What closes it is by one set
// of names (`answerNames`): done, won't do, not mine, and the owner's own
// words ("Bad suggestion", where the repository keeps them). An answer the
// assistant advises carries the Suggested pill and is never selected for
// the owner, and where it is not sure no option is marked at all. Nothing
// of the list takes effect until Save. Many are answered in one go on a
// page of their own (SuggestedPage.swift), one row each, and only there is
// "Keep as a task" an answer: it says that the suggestion was right.

extension DayEngine {

    /// When a suggestion was heard: when what it was made from was said,
    /// else when its record was written, which is all an older record says.
    func heard(_ task: TaskItem) -> Date { task.originAt ?? task.createdAt }

    /// Since when nothing new was said about a suggestion, as the `fade`
    /// function counts it (today 7): the latest of when it was heard, the
    /// newest message of the thread it was made in where a check read one,
    /// the end of the day it is for, when it comes back where the owner
    /// put it off (today 18), and when it was put back where it had been
    /// closed (today 22).
    func quietSince(_ task: TaskItem) -> Date {
        var at = heard(task)
        if let last = advice(task)?.quietSince, last > at, last <= now { at = last }
        if let due = task.dueDay {
            let end = due.adding(days: 1, in: calendar).start(in: calendar)
            if end > at { at = end }
        }
        for back in [task.notBefore, task.putBackAt] { if let back, back > at { at = back } }
        return at
    }

    /// Whether age ends a suggestion nobody answers, as the `fade` function
    /// decides it (today 22): never a pressing one, one its check says
    /// still stands or could not judge, or one it ended before, and none
    /// where the owner set no quiet days.
    func fades(_ task: TaskItem) -> Bool {
        day.preference.quietDays > 0 && !task.urgent && task.flag != .high && advice(task)?.staysHoweverOld != true
    }

    /// How far a suggestion has faded, by the days nothing new was said
    /// about it. A thread still answered in keeps it, and so does a day it
    /// is for that has not passed. Its age is said from when it was heard,
    /// so one written late is as old as its words, and one that age never
    /// ends says that alone.
    func fade(_ task: TaskItem) -> SuggestedItem.Fade {
        func days(since at: Date) -> Int {
            max(0, calendar.dateComponents([.day], from: calendar.startOfDay(for: at), to: day.startOfToday).day ?? 0)
        }
        let age = days(since: heard(task))
        let old = age == 0 ? "New today." : age == 1 ? "Since yesterday." : "\(Words.num(age)) days old."
        guard fades(task) else { return .init(level: 0, label: old) }
        let last = day.preference.quietDays
        let span = last == 7 ? "a week" : last == 1 ? "a day" : "\(Words.num(last).lowercased()) days"
        let quiet = days(since: quietSince(task))
        if quiet >= last {
            let passed = quiet == last ? span.prefix(1).uppercased() + span.dropFirst() : "Over \(span)"
            return .init(level: 3, label: "\(passed) with nothing new. It is gone tonight unless you answer.")
        }
        if quiet >= last - 2 {
            let gone = calendar.date(byAdding: .day, value: last - quiet, to: day.startOfToday) ?? now
            return .init(level: 2, label: "Fading. Gone \(dated(gone)).")
        }
        if quiet == last - 3 { return .init(level: 1, label: "Starts to fade tomorrow.") }
        return .init(level: 0, label: age < 2 ? old : "\(old) It is gone after \(span) with nothing new.")
    }

    /// Where a suggestion came from, in one phrase. "Heard" only where the
    /// record says when it was said: the time a suggestion was written is
    /// not when anyone said anything.
    func origin(_ task: TaskItem) -> String {
        var text = task.originAt.map { "Heard \(dateTime($0))" } ?? "Suggested \(dateTime(task.createdAt))"
        if let origin = task.origin, let reference = RecordReference(path: origin) {
            text += ", from \(article(kindDisplayName(reference.kind).lowercased()))"
        }
        if let person = task.people.first.flatMap(day.person) { text += ", with \(person.short)" }
        // The line under a suggestion's name: a fragment, as every such line is.
        return text
    }

    func article(_ noun: String) -> String {
        guard let first = noun.first else { return noun }
        return ("aeiou".contains(first) ? "an " : "a ") + noun
    }

    /// The line under "Keep as a task": what the task it becomes has that
    /// the option's own name does not say, the day it is for and its flag
    /// ("For Fri 20 Nov, flagged High."). Nil where it has neither: a line
    /// that only said "A task." would repeat its option.
    func taskEffect(_ task: TaskItem) -> String? {
        var parts: [String] = []
        if let due = task.dueDay { parts.append("for \(due == day.today ? "today" : dated(due.start(in: calendar, hour: 12)))") }
        if let flag = task.flag { parts.append("flagged \(flag.word)") }
        return parts.isEmpty ? nil : Words.cap(parts.joined(separator: ", ")) + "."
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

    /// The owner's pick for a suggestion, as the draft has it. "Bad suggestion" is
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
    /// say so, and "Bad suggestion" where the owner's words are kept.
    /// - Parameter own: drawn alone, where nothing has to keep it: "Keep as
    ///   a task" is an answer only on the page that answers many.
    func suggestedAnswers(own: Bool) -> [SuggestedAnswer] {
        SuggestedAnswer.allCases.filter { answer in
            switch answer {
            case .task: !own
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
        if let details = task.details, Words.flat(details).contains(Words.flat(quote)) { return nil }
        return Words.unmarked(quote)
    }

    /// The answer the assistant's advice marks for a suggestion. Where it
    /// is not sure, and where it has not looked, it advises nothing.
    func advised(_ task: TaskItem) -> SuggestedAnswer? {
        advice(task).flatMap { $0.unsure ? nil : $0.answer }
    }

    /// What can be done with a suggested task, by one set of names
    /// wherever it is offered or said: the row's menu behind a long press
    /// (`rowMenu`), the opened row's list, the page's lines of what Moss
    /// would do and what the owner chose, and a tick's name. "Bad
    /// suggestion" is the one with the field: the owner's own words.
    static let answerNames: [SuggestedAnswer: String] = [
        .task: DayEngine.keepWords, .done: DayEngine.doneWords, .dismiss: DayEngine.wontDoWords, .notMine: DayEngine.notMineWords,
        .other: DayEngine.badSuggestionWords,
    ]

    /// Said under what the owner writes about a suggestion, and where an
    /// answer says it was never theirs: the words are kept as a correction.
    static let keptWords = "Kept, so Moss suggests better."

    /// The line under "Not mine", on a suggested task and on an open one.
    static let notMineLine = "\(DayEngine.wontDoWords). \(DayEngine.keptWords)"

    /// What the assistant would do with a suggestion, in words: "Moss:
    /// keep as a task", "Moss: done", "Moss: won't do". Nil where it has
    /// not looked.
    func advisedWords(_ task: TaskItem) -> String? {
        guard let advice = advice(task) else { return nil }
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
        let advice = advice(task)
        let answers = suggestedAnswers(own: own)
        // Nothing is selected until the owner chooses. "Keep as a task", chosen on the page, is no answer here.
        let pick = pick(task).flatMap { answers.contains($0) ? $0 : nil }
        // The option the assistant's advice marks. Where it is not sure it advises nothing.
        let marked = advised(task)
        // What choosing each means, where its name does not say it all. "Bad suggestion" has none: the field it
        // opens says what to write.
        var lines: [SuggestedAnswer: String] = [
            .done: "Closed. Nothing more is asked.", .dismiss: "Closed as not done.", .notMine: DayEngine.notMineLine,
        ]
        lines[.task] = taskEffect(task)
        let names = DayEngine.answerNames
        let options = OptionList(
            .round,
            answers.map { answer in
                OptionRow(
                    id: answer.rawValue, name: names[answer] ?? answer.rawValue, line: lines[answer], selected: pick == answer,
                    suggested: marked == answer, reason: marked == answer ? advice?.reason : nil,
                    command: .suggest(task.id, answer))
            })
        // The assistant objects once, in place, when the owner picks "Won't do"
        // on something it thinks matters.
        var objection: SuggestedItem.Objection?
        if pick == .dismiss, let advice, advice.answer != .dismiss, let line = advice.objection {
            objection = SuggestedItem.Objection(line: line, note: "It is said once. \(DayEngine.wontDoWords) stands if you save it.")
        }
        let todo = pick != nil
        var item = SuggestedItem(
            // Its description is drawn as Markdown, whose marks a view draws: a chat's id in it is said as a name.
            id: task.id, title: task.name, origin: origin(task), quote: details(task),
            brief: whole ? nil : task.details.flatMap { Words.letters($0) > Words.excerptWholeLimit ? Brief(text: Words.named(Words.excerpt($0))) : nil },
            fade: fade(task), chips: Chips(project: named ?? own ? chip(task.list) : nil, people: people(task)), stripe: stripe(task),
            options: options,
            other: pick == .other
                ? SuggestedItem.Other(placeholder: "What is wrong, or what to do instead", note: DayEngine.keptWords)
                : nil,
            objection: objection,
            save: own
                ? SaveRow(
                    button: ButtonPresentation("Save", role: .primary, enabled: todo, command: .saveSuggested([task.id], words: [:])))
                : nil,
            pending: todo)
        item.links = day.links(for: task.origin)
        item.proof = proof(advice, of: task)
        // Who the check says is waiting, in the frame a row says it in: "Wei is waiting since Thu 19 Nov".
        item.waiting = advice?.waiting.map { waits($0, among: task.people.compactMap(day.person)) }
        if marked == .task, !answers.contains(.task) { item.reason = advice?.reason }
        item.doubt = doubt(advice)
        item.evidence = advice.flatMap(evidence)
        item.advised = advisedWords(task)
        // The answer as its option names it.
        item.chosen = pick.flatMap { names[$0] }.map { "Your answer: \($0)" }
        return item
    }

    /// A suggestion as a page's list draws it: as it was answered in words
    /// while that exchange is here, else with its options. Nil for one
    /// that is with the assistant and has nothing more to show.
    func listedSuggestion(_ task: TaskItem) -> SuggestedItem? {
        if correction(of: task) != nil { return toldItem(task) }
        return suggestedItem(task, own: true)
    }

    /// "Twelve kept as tasks, one done, one won't do and one told to Moss.":
    /// how a save answered them, each by its answer's own name.
    func savedLine(_ counts: [Int]) -> String {
        func count(_ index: Int) -> Int { counts.indices.contains(index) ? counts[index] : 0 }
        let (made, done, dismissed, told) = (count(0), count(1), count(2), count(3))
        var parts: [String] = []
        if made > 0 { parts.append("\(Words.low(Words.num(made))) kept as \(made == 1 ? "a task" : "tasks")") }
        if done > 0 { parts.append("\(Words.low(Words.num(done))) \(Words.low(DayEngine.doneWords))") }
        if dismissed > 0 { parts.append("\(Words.low(Words.num(dismissed))) \(Words.low(DayEngine.wontDoWords))") }
        if told > 0 { parts.append("\(Words.low(Words.num(told))) told to Moss") }
        return parts.isEmpty ? "Nothing was changed." : Words.cap(Words.list(parts)) + "."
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

    /// Where a suggestion starts, laid into its item where it is drawn
    /// alone, in the day or on its own page: the reply to what it was made
    /// from, and the brief for a session. The reply's other answers are
    /// the suggestion's own options, so it carries none; the quoted ask
    /// is what makes it the owner's and carries the way to where it was
    /// said, so neither is drawn a second time.
    func start(_ item: SuggestedItem, _ task: TaskItem) -> SuggestedItem {
        var item = item
        guard item.told == nil else { return item }
        if var reply = reply(task) {
            reply.answers = nil
            item.reply = reply
            item.links = []
            if let quote = reply.ask.quote {
                item.proof = nil
                // The ask is not said twice: what the suggestion says is not drawn where it says only the quotation,
                // its words or the sentence the task was made with around them.
                if let details = task.details, DayEngine.saysOnlyTheAsk(details, quote) { (item.quote, item.brief) = (nil, nil) }
                // The quotation's own line names who said it: where that is who the check says is waiting, it is
                // said once, by that line.
                if reply.ask.line != nil, let who = saidBy(task) {
                    let waiting = checkedWaiters(task)
                    if !waiting.isEmpty, waiting.allSatisfy({ DayEngine.sameName($0, who) }) { item.waiting = nil }
                }
            }
            // With no quotation, who asked and when stands over nothing: the suggestion's own line says them, where it
            // came from on its page and who waits on its row, and the reply does not say them a second time.
            if reply.ask.quote == nil { item.reply?.ask.line = nil }
            // One filled button: the reply's. The suggestion's own Save stands under its options, tinted.
            if reply.leads { item.save?.button?.role = .secondary }
        }
        item.session = sessionBrief(task)
        // A brief drawn in full has the links to the suggestion's source and its record among its own.
        if item.session?.first == true { item.links = [] }
        if item.session?.first == true, item.session?.start != nil { item.save?.button?.role = .secondary }
        if item.reply?.leads == true, item.session?.start?.role == .primary { item.session?.start?.role = .secondary }
        return item
    }

    func heardRow(_ task: TaskItem, state: Row.State) -> Row {
        let item = toldItem(task) ?? start(suggestedItem(task, own: true), task)
        return Row(
            id: "heard:" + task.id, glyph: .task, title: task.name, line: item.origin, stripe: item.stripe, state: state, chips: item.chips,
            body: .heard(item))
    }
}

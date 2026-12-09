import Foundation
import SubstrateCore

// Where each thing starts (proposal 111), as pure functions of the day: a
// task's first step, where a reply to it goes, the reply as it stands, the
// brief for an agent session, and what was sent in the owner's name.

public extension ReplyDraft {
    /// How long Send counts down before anything goes out.
    static let countdown: TimeInterval = 10
    /// How late the countdown's end may come and still send. Later than
    /// this the app was not running when the ten seconds ended, and a
    /// message does not go out on the owner's return to it.
    static let late: TimeInterval = 5
    /// What ends the row's words for a send that was taken back.
    static let notSent = " Not sent."
}

public extension DayEngine {
    // MARK: Times, as this part says them

    /// A moment, as every line says one (`Words.stamp`): "Tue 1 Dec
    /// 18:55", and "today 18:55" for one of today.
    func dateTime(_ date: Date) -> String { Words.stamp(date, now: now, calendar) }

    // MARK: Where a reply goes

    /// Where the record a task was made from stands at its provider, once
    /// that is read. A task made from anything but a chat message has none.
    func replyPlace(_ task: TaskItem) -> ReplyPlace? { task.origin.flatMap { day.starts.places[$0] } }

    /// Who said the words a task was made from, as far as the records say.
    /// Every line that names a person over a quotation reads this and
    /// nothing else: the line over a reply's quoted ask, the label of a
    /// brief's quotation, and whether a suggestion's waiting line would
    /// repeat it. A person a task only names is never one of them: a task
    /// about Kenji is not Kenji's words.
    enum Speaker: Equatable {
        /// The owner's own words (`ownSaying`): the task's record says so,
        /// the check read the line as the owner's, or the owner wrote the
        /// message quoted.
        case owner
        /// A person a record names: who the task's advice says asked
        /// (`asking`), else who wrote the message quoted, where its record
        /// names them and they are not the owner.
        case person(who: String, contact: Person?)
        /// No record says who.
        case nobody
    }

    /// The words a task's check quoted, where they are what was said: the
    /// sentence that makes the task the owner's. A quote that settles a
    /// task is a later message, and is not the ask.
    func askQuote(_ advice: Advice?) -> String? { advice?.verdict == .show || advice?.verdict == nil ? advice?.quote : nil }

    /// The record a task's quotation is from: where its check says it
    /// quoted its ask from, else what the task was made from.
    func quotedPath(_ task: TaskItem) -> String? {
        let advice = advice(task)
        return (askQuote(advice) != nil ? advice?.quoteFrom : nil) ?? task.origin
    }

    /// Its page, which says who wrote that record, once it is read
    /// (`SourcePage.author`, `mine`).
    func quotedPage(_ task: TaskItem) -> SourcePage? { quotedPath(task).flatMap { day.sources[$0] } }

    /// The person who wrote a record, as a line names them, where its page
    /// says who and that is not the owner. A person of a chat's workspace
    /// is named as every row names a person (`askerName`). A mail's header
    /// may name a company, which has no first name: its sender is named
    /// whole, as the header has it, unless it is a contact the task names.
    func writer(of path: String?, for task: TaskItem) -> (who: String, contact: Person?)? {
        guard let path, let page = day.sources[path], page.mine != true, let name = page.author.flatMap(Advice.kept) else { return nil }
        let people = task.people.compactMap(day.person)
        if SourcePages.isChatMessage(path) {
            let named = askerName(name, among: people)
            return (named.short, named.person)
        }
        if let person = people.first(where: { names(name, $0) }) { return (person.short, person) }
        return (Words.written(name), nil)
    }

    func speaker(_ task: TaskItem) -> Speaker {
        // The owner's own first: their words are never under another person's name, whoever asked in the same thread.
        if ownSaying(task, quoted: askQuote(advice(task))) != nil { return .owner }
        if let asking = asking(task) { return .person(who: asking.who, contact: asking.person) }
        // Nobody is said to have asked: who wrote the message, by its own record.
        if quotedPage(task)?.mine == true { return .owner }
        if let writer = writer(of: quotedPath(task), for: task) { return .person(who: writer.who, contact: writer.contact) }
        return .nobody
    }

    /// The person who said the words a task was made from, as a sentence
    /// names them: "Lena". Nil for the owner's own words, and where no
    /// record says who.
    func saidBy(_ task: TaskItem) -> String? {
        if case let .person(who, _) = speaker(task) { who } else { nil }
    }

    /// A person as a sentence names them: the first word of their name.
    internal static func short(_ name: String) -> String { name.split(separator: " ").first.map(String.init) ?? name }

    /// Who a reply to what a task was made from is to, as far as the
    /// records say: who its advice says asked, else who wrote the message
    /// it goes under, where that message's record names a person who is
    /// not the owner. Nil where neither says: never a person the task only
    /// names, who may not be in the conversation at all.
    func repliedTo(_ task: TaskItem) -> String? { asking(task)?.who ?? writer(of: task.origin, for: task)?.who }

    /// Where a reply to what a task was made from goes, in code and in
    /// words. Nil for a task made from anything a reply cannot be
    /// addressed to. It names who it is to where a record says who
    /// (`repliedTo`): a reply under the owner's own message, or under one
    /// nobody is recorded as writing, names its conversation and no person.
    func replyTarget(_ task: TaskItem) -> ReplyTarget? {
        replyPlace(task).map { ReplyTarget($0, person: repliedTo(task)) }
    }

    /// Whether the repository keeps receipts: without one nothing is sent.
    var keepsReceipts: Bool { day.discovery.holds(TodayKinds.receipt) }

    /// Whether a provider can post and read a thread now: the repository
    /// holds its post function and its live read, and no call has found
    /// the read missing.
    func answers(through provider: String) -> Bool {
        let held = day.discovery.functions ?? []
        return held.contains(ReplyTarget.postFunction(provider)) && held.contains(ReplyTarget.readFunction(provider))
            && !day.starts.noLiveRead.contains(provider)
    }

    /// Where a reply to a task can be sent from here: its reply target,
    /// where its provider posts and reads live and a receipt can be kept.
    /// Nil is "Copy and open".
    func sendTarget(_ task: TaskItem) -> ReplyTarget? {
        guard keepsReceipts, let target = replyTarget(task), answers(through: target.provider) else { return nil }
        return target
    }

    // MARK: A task's place

    /// The addresses in a text that are a pull request's, in the order
    /// they stand: GitHub's, GitLab's and Bitbucket's shapes.
    static func pullRequests(in text: String) -> [String] {
        guard text.contains("http") else { return [] }
        var out: [String] = []
        for word in text.split(whereSeparator: { $0.isWhitespace || "()[]<>\"'".contains($0) }) {
            var address = String(word)
            while let last = address.last, ".,;:!?".contains(last) { address.removeLast() }
            guard address.hasPrefix("http"), let key = placeKey(address), key.hasSuffix("#pull"), !out.contains(address) else { continue }
            out.append(address)
        }
        return out
    }

    /// An address as two places are compared: its host and path, without
    /// case in the host, a trailing slash or a fragment. A pull request's
    /// is cut after its number and ends "#pull", so its page of files and
    /// one of its comments are the same place; any other keeps its query,
    /// which in a chat names the thread.
    static func placeKey(_ address: String) -> String? {
        guard let parts = URLComponents(string: address.trimmingCharacters(in: .whitespacesAndNewlines)), let host = parts.host?.lowercased(),
            let scheme = parts.scheme?.lowercased(), scheme == "https" || scheme == "http"
        else { return nil }
        var segments = parts.path.split(separator: "/").map(String.init)
        if let at = segments.firstIndex(where: { ["pull", "merge_requests", "pull-requests"].contains($0) }), at + 1 < segments.count,
            segments[at + 1].allSatisfy(\.isNumber), !segments[at + 1].isEmpty
        {
            segments = Array(segments[...(at + 1)])
            return host + "/" + segments.joined(separator: "/") + "#pull"
        }
        return host + "/" + segments.joined(separator: "/") + (parts.query.map { "?" + $0 } ?? "")
    }

    /// Where a task is done, outside the app: the page of what it was made
    /// from, else the first hydrated artifact, else `task.url`, else the
    /// first pull request its description names.
    func place(of task: TaskItem) -> TaskPlace? {
        if let page = task.origin.flatMap({ day.sources[$0] }) { return TaskPlace(name: page.name, url: page.url) }
        if let page = task.artifacts.lazy.compactMap({ day.sources[$0] }).first {
            return TaskPlace(name: page.name, url: page.url)
        }
        if let rawURL = task.url?.trimmingCharacters(in: .whitespacesAndNewlines), !rawURL.isEmpty, let url = URL(string: rawURL) {
            return TaskPlace(name: SourcePages.name(of: url), url: rawURL)
        }
        guard let address = task.details.map(DayEngine.pullRequests)?.first, let url = URL(string: address) else { return nil }
        return TaskPlace(name: SourcePages.name(of: url), url: address)
    }

    /// Every place a task stands at, as `placeKey` writes one: what a
    /// session's links are held against.
    static func placeKeys(of task: TaskItem, in day: Day) -> Set<String> {
        var out: Set<String> = []
        if let page = task.origin.flatMap({ day.sources[$0] }), let key = DayEngine.placeKey(page.url) { out.insert(key) }
        for path in task.artifacts {
            if let page = day.sources[path], let key = DayEngine.placeKey(page.url) { out.insert(key) }
        }
        if let rawURL = task.url, let key = DayEngine.placeKey(rawURL) { out.insert(key) }
        for address in task.details.map(DayEngine.pullRequests) ?? [] {
            if let key = DayEngine.placeKey(address) { out.insert(key) }
        }
        return out
    }

    internal func placeKeys(_ task: TaskItem) -> Set<String> {
        taskPlaceKeysByID[task.id] ?? Self.placeKeys(of: task, in: day)
    }

    // MARK: The first step

    /// Whether a task was made from a chat message: its opened row then
    /// has the reply's field, whatever its first step.
    func madeFromChat(_ task: TaskItem) -> Bool { task.origin.map { ReplyPlaces.takesReply($0) } ?? false }

    /// A task's first real step, by the design's table, from its advice
    /// and where a reply to it goes. A closed row draws no button for it:
    /// the opened row holds it and the row's menu offers it first
    /// (`stepEntry`):
    /// - **Answer** where it was made from a chat message whose provider
    ///   posts and reads live, unless the checker judged otherwise; and
    ///   where the checker judged it an answer and it has a place to copy
    ///   the words to;
    /// - **Start a session** where the checker judged that something must
    ///   be looked up or run first;
    /// - **Open** for anything else with a place, which opens it and
    ///   remembers the owner went;
    /// - none otherwise, and where the checker judged there is none: the
    ///   row then ends with its tick.
    ///
    /// The button's word is the same on every row. What a screen reader
    /// is told says whose it is as well (`FirstStep.label`): "Answer Lena:
    /// Tell Lena which build goes to the pilot".
    func firstStep(_ task: TaskItem) -> FirstStep? {
        guard task.isOpen || task.isProposed else { return nil }
        let advice = advice(task)
        let sends = sendTarget(task) != nil
        let open = place(of: task).map { FirstStep.open($0, task: task.id) }
        let step: FirstStep? =
            switch advice?.step {
            case .check?: .session
            case Advice.Step.none?: nil
            case .open?: open
            case .answer?: sends || open != nil ? .answer : nil
            // Not judged.
            case nil: sends ? .answer : open
            }
        guard var step else { return nil }
        // Answer says who is answered where a record says who the reply is to (`repliedTo`); every step says which
        // task it is of.
        let words = step.kind == .answer ? repliedTo(task).map { "\(step.title) \($0)" } ?? step.label : step.label
        step.label = DayEngine.said(words, of: task.name)
        return step
    }

    // MARK: Receipts

    /// Whether a receipt may stand for a message that went: its send was
    /// not heard of again, or it is still `sending` and this run knows
    /// nothing of it (no send of this run goes out under it, and this run
    /// did not take its send back).
    func inDoubt(_ receipt: Receipt) -> Bool {
        switch receipt.state {
        case .unknown: true
        case .sending: !day.starts.inFlight.contains(receipt.id)
        case .sent, .refused: false
        }
    }

    /// The reply of a task that may have gone: it blocks a second send
    /// until a read of the thread settles it.
    func doubt(_ task: TaskItem) -> Receipt? { day.starts.receipts(of: task.id).last(where: inDoubt) }

    /// "Sent from Today in your name": every receipt of the day, the
    /// earliest first, each with its words, where it went, how it was
    /// approved and how it stands. Nil on a day with none. The sends the
    /// plan offers through the assistant are not receipts and are not here.
    var sentToday: SentSection? {
        let receipts = day.starts.receipts.filter { isToday($0.at) }.sorted { ($0.at, $0.id) < ($1.at, $1.id) }
        guard !receipts.isEmpty else { return nil }
        let lines = receipts.map(receiptLine)
        let went = lines.filter { $0.state != .notSent }.count
        return SentSection(title: went == 0 ? "Nothing was sent from Today in your name" : Words.counted("Sent from Today in your name", went), lines: lines)
    }

    /// That a reply did not go, and why: its receipt's own words, else who
    /// refused it by their own name ("Slack refused it."), never "the
    /// provider". "Not sent." alone where the receipt says neither.
    static func notSent(_ receipt: Receipt) -> String {
        let why = receipt.error ?? SourcePages.place(ofProvider: receipt.provider).map { "\($0) refused it" }
        return why.map { "Not sent. " + Words.dot($0) } ?? "Not sent."
    }

    func receiptLine(_ receipt: Receipt) -> ReceiptLine {
        let task = receipt.task.flatMap(day.task)
        let thread = task.flatMap { day.links(for: $0.origin).first { $0.id == "source" } }
        let state: ReceiptLine.State
        let status: String
        var link: SourceLink?
        switch receipt.state {
        case .sent:
            // One settled by the owner's word says so: no answer of the provider's stands behind it.
            (state, status) = (.sent, receipt.note.map { "Sent. " + Words.dot($0) } ?? "Sent.")
            // The message itself, named for where it is, as the way to its thread is.
            let place = receipt.url.flatMap(URL.init(string:)).map(SourcePages.name(of:)) ?? thread?.title ?? "Message"
            link = receipt.url.map { SourceLink(id: "message", title: place, label: "Open the message in \(place)", url: $0) } ?? thread
        case .refused:
            (state, status) = (.notSent, DayEngine.notSent(receipt))
        case .sending where !inDoubt(receipt):
            (state, status) = (.sending, "Sending…")
        case .unknown, .sending:
            (state, status) = (.doubt, "This may have gone.")
            link = thread
        }
        return ReceiptLine(
            id: receipt.id, text: receipt.text, goes: receipt.to, approved: "You pressed Send at \(clock(receipt.at))", state: state, status: status,
            link: link,
            page: task.map { .task($0.id) })
    }

    // MARK: The reply, opened

    /// The reply to what a task was made from, as its opened row draws it.
    /// Every task made from a chat message has one while it is open, and
    /// so has one the checker judged an answer that has a place to copy
    /// the words to. A finished task has one where it was answered from
    /// here, which says so.
    func reply(_ task: TaskItem) -> ReplyCard? {
        let advice = advice(task)
        let receipts = day.starts.receipts(of: task.id)
        let ask = replyAsk(task, advice)
        guard task.isOpen || task.isProposed else {
            guard let sent = receipts.last(where: { $0.state == .sent }) else { return nil }
            return ReplyCard(
                id: task.id, state: .sent, ask: ask, goes: sent.to, sent: "Sent at \(clock(sent.at))." + (sent.note.map { " " + Words.dot($0) } ?? ""),
                sentLink: receiptLine(sent).link)
        }
        guard madeFromChat(task) || (advice?.step == .answer && place(of: task) != nil) else { return nil }
        let draft = day.starts.replies[task.id] ?? ReplyDraft()
        let target = sendTarget(task)
        var card = ReplyCard(id: task.id, ask: ask, question: advice?.question, facts: replyFacts(advice))
        // Where the reply goes into the conversation itself the read is of all that was said there since.
        if target != nil || !draft.shown.isEmpty { card.since = replySince(draft, conversation: (draft.target ?? target).map { $0.thread == nil } ?? false) }
        // A passage the thread already shows under "Since then" is not said again as something found.
        let shown = draft.shown.map(\.text) + [ask.quote].compactMap { $0 }
        card.facts.removeAll { fact in shown.contains { DayEngine.holds($0, fact.quote) } }

        if let doubt = receipts.last(where: inDoubt) {
            card.state = .doubt
            card.goes = doubt.to
            card.doubt = replyDoubt(task, doubt, draft, reads: looks(for: doubt))
            return card
        }
        switch draft.phase {
        case .writing:
            // A reply that was refused gives its words back to the field.
            let refused = receipts.last.flatMap { $0.state == .refused ? $0 : nil }
            card.field = ReplyCard.Field(text: draft.text.isEmpty ? refused?.text ?? "" : draft.text)
            card.notice = draft.notice ?? refused.flatMap { isToday($0.at) ? DayEngine.notSent($0) : nil }
            if let target {
                card.goes = target.words
                card.send = ButtonPresentation("Send", glyph: .send, role: .primary, command: .start(.send(task: task.id)))
            } else {
                card.copy = replyCopy(task, text: card.field?.text ?? "")
            }
            card.answers = replyAnswers(task, picked: draft.answer)
        case let .counting(sending):
            card.state = .counting
            card.field = ReplyCard.Field(text: sending.text, locked: true)
            card.goes = sending.target.words
            card.countdown = countdown(sending, task: task.id)
        case let .reading(sending), let .keeping(sending, _), let .posting(sending):
            card.state = .sending
            card.field = ReplyCard.Field(text: sending.text, locked: true)
            card.goes = sending.target.words
            card.sending = DayEngine.sendingWords
        }
        return card
    }

    /// What a send says past zero, on its card and on its line.
    static let sendingWords = "Sending\u{2026}"

    /// The ten seconds of a send, with the button that stops it: one
    /// value for the reply's card and for its line (`SendLine`). Two
    /// replies may count at once, and the word "Stop" names neither: a
    /// screen reader is told whose reply each one stops (`stopSaid`).
    internal func countdown(_ sending: ReplyDraft.Sending, task: String) -> ReplyCard.Countdown {
        ReplyCard.Countdown(
            began: sending.since, ends: sending.since.addingTimeInterval(ReplyDraft.countdown),
            line: "Sending in \(Int(ReplyDraft.countdown)) seconds",
            stop: ButtonPresentation("Stop", role: .quiet, command: .start(.stop(task: task)), said: stopSaid(task)))
    }

    /// What a send's Stop is called to a screen reader: "Stop sending
    /// your reply to Lena", by who the reply is to where a record says
    /// (`repliedTo`); where none does, by the task itself ("Stop sending
    /// your reply: Renew the vendor contract").
    internal func stopSaid(_ id: String) -> String {
        let words = "Stop sending your reply"
        guard let task = day.task(id) else { return words }
        if let who = repliedTo(task) { return "\(words) to \(who)" }
        return DayEngine.said(words, of: task.name)
    }

    // MARK: The replies on their way

    /// The replies on their way and the ones whose last send did not go,
    /// each as a line a view draws wherever the owner is (`SendLine`), in
    /// the order the sends began:
    /// - one for every reply whose send is past its Send and not yet
    ///   answered: its ten seconds with their Stop, then "Sending…";
    /// - one for every reply whose last send did not go and whose card
    ///   says why (`ReplyDraft.notice`): the notice, where it was to go,
    ///   and the way to its task's page. Not while a reply of the task may
    ///   have gone: its card then says that, and draws no notice.
    /// A reply that went has none: its draft is gone with it.
    var sendLines: [SendLine] {
        var lines: [(began: Date, line: SendLine)] = []
        for (id, draft) in day.starts.replies {
            let task = day.task(id)
            var line = SendLine(id: id, title: task?.name ?? "", state: .notSent)
            switch draft.phase {
            case let .counting(sending):
                line.state = .counting
                line.goes = sending.target.words
                line.countdown = countdown(sending, task: id)
            case let .keeping(sending, _), let .reading(sending), let .posting(sending):
                line.state = .sending
                line.goes = sending.target.words
                line.sending = DayEngine.sendingWords
            case .writing:
                guard let notice = draft.notice, task.flatMap(doubt) == nil else { continue }
                line.notice = notice
                line.goes = task.flatMap(sendTarget)?.words ?? draft.target?.words
                if let task {
                    // The page holds the reply while the task still takes one; a task closed since has its page.
                    line.open = ButtonPresentation(reply(task)?.field == nil ? "Open the task" : "Open the reply", role: .secondary, opens: .task(id))
                }
                line.close = ButtonPresentation("Close", role: .quiet)
            }
            line.said = [line.goes.map { "Your reply. \($0)" } ?? "Your reply", task?.name].compactMap { $0 }.joined(separator: ". ")
            lines.append((draft.phase.sending?.since ?? draft.began ?? .distantPast, line))
        }
        return lines.sorted { ($0.began, $0.line.id) < ($1.began, $1.line.id) }.map(\.line)
    }

    internal func replyAsk(_ task: TaskItem, _ advice: Advice?) -> ReplyCard.Ask {
        // The sentence that makes it the owner's is the ask; a quote that settles it is a later message. Only what a
        // check quoted word for word is drawn as what was said: the task's description is whoever made the task's.
        let quoted = askQuote(advice)
        let when = askedAt(task).map(dateTime)
        // Who said it and when, by the records alone (`speaker`): "Lena, Tue 1 Dec 18:55" for a person a record
        // names, "You said Wed 18 Nov 21:37" for the owner's own words, and the time alone where no record says
        // who: "Today 08:05". Never a person the task only names.
        let line: String
        // It stands over the quotation. Where a check quoted nothing, the task's description is what says the ask,
        // and where that names who said it, the line is not drawn under it to say so a second time.
        var described = false
        switch speaker(task) {
        case .owner:
            // When is said only where nobody else is named as asking: the time kept is then when these words were
            // said. With no time to say, the line still says whose the quotation is.
            line = (asking(task) == nil ? when : nil).map { "You said \($0)" } ?? (quoted != nil ? "You said this" : "")
            described = DayEngine.ownWords(in: task.details) != nil
        case let .person(who, _):
            line = [who, when].compactMap { $0 }.joined(separator: ", ")
            described = task.details.map { DayEngine.holds($0, who) } ?? false
        case .nobody:
            line = when ?? ""
        }
        let drawn = !line.isEmpty && (quoted != nil || !described)
        return ReplyCard.Ask(quote: quoted.map(Words.unmarked), line: drawn ? Words.cap(line) : nil, links: day.links(for: task.origin))
    }

    internal func replyFacts(_ advice: Advice?) -> [ReplyCard.Fact] {
        (advice?.facts ?? []).enumerated().map { index, fact in
            ReplyCard.Fact(
                id: "fact\(index)", quote: Words.unmarked(fact.quote), source: day.source(of: fact.record), links: day.links(for: fact.record))
        }
    }

    /// One message of a thread as a line of the row.
    internal func replyLine(_ message: ThreadMessage) -> ReplyCard.Line {
        // What was written in the thread, with no id of the chat's in it.
        ReplyCard.Line(
            id: message.ts, who: message.mine ? "You" : message.name, time: dateTime(message.at), text: Words.unmarked(message.text),
            mine: message.mine)
    }

    /// What was said since the ask, as the reply's card draws it.
    ///
    /// A person is written by their whole name once and by their first
    /// name from then on: a conversation of thirty messages does not say
    /// "Lena Fischer" thirty times.
    ///
    /// Where the ask has no thread of its own (`conversation`), what the
    /// read shows is everything said in the conversation since, and most
    /// of it is about something else. What bears on the ask is what was
    /// said up to the owner's own first reply: that much is drawn, and the
    /// rest stands behind one line that opens in place. Where the owner
    /// has not written there since, nothing says where the ask's own
    /// exchange ends, and all of it is drawn. A thread is the ask's own,
    /// and is drawn whole.
    internal func replySince(_ draft: ReplyDraft, conversation: Bool = false) -> ReplyCard.Since {
        var named: Set<String> = []
        var lines = draft.shown.map { message -> ReplyCard.Line in
            var line = replyLine(message)
            if !message.mine, !named.insert(message.name).inserted { line.who = DayEngine.short(message.name) }
            return line
        }
        var rest: [ReplyCard.Line] = []
        if conversation, let own = lines.firstIndex(where: \.mine), own + 1 < lines.count {
            rest = Array(lines[(own + 1)...])
            lines = Array(lines[...own])
        }
        let read = lines.count + rest.count
        let note: String? =
            if draft.reading {
                "Reading the thread…"
            } else if let problem = draft.readProblem {
                problem
            } else if let at = draft.readAt {
                read == 0
                    ? "Nothing was said since. Read at \(clock(at))."
                    : draft.more ? "Read at \(clock(at)). Only the latest are here: the thread holds more." : "Read at \(clock(at))."
            } else {
                nil
            }
        return ReplyCard.Since(
            lines: lines, rest: rest, more: rest.isEmpty ? nil : "\(rest.count) more in this conversation", note: note, reading: draft.reading)
    }

    /// The other answers a task takes in place of a reply, in the order
    /// they are drawn. "Not now" is an open task's alone, where a task can
    /// be moved: a suggestion left unanswered is one already. "Not mine"
    /// is there where a correction can say why, and "Wrong, and why" where
    /// the owner's words are kept, as on a suggestion.
    func replyAnswers(_ task: TaskItem) -> [ReplyAnswer] {
        ReplyAnswer.allCases.filter { answer in
            switch answer {
            case .notNow: task.isOpen && day.discovery.taskMoves
            case .notMine: keepsReasons
            case .wrong: keepsCorrections
            }
        }
    }

    internal func replyAnswers(_ task: TaskItem, picked: ReplyAnswer?) -> ReplyCard.Answers? {
        let offered = replyAnswers(task)
        guard !offered.isEmpty else { return nil }
        let picked = picked.flatMap { offered.contains($0) ? $0 : nil }
        // On a suggested task the owner's own words say the suggestion is bad, as its own list names it; a task
        // they took on is no suggestion, and its ask is what may be wrong.
        let names: [ReplyAnswer: String] = [
            .notNow: "Not now", .notMine: DayEngine.notMineWords, .wrong: task.isProposed ? DayEngine.badSuggestionWords : "Wrong, and why",
        ]
        // What choosing each means. The owner's words have none: the field they open says what to write.
        let lines: [ReplyAnswer: String] = [.notNow: "It leaves today and is in tomorrow's order.", .notMine: DayEngine.notMineLine]
        let rows = offered.map { answer in
            OptionRow(
                id: answer.rawValue, name: names[answer] ?? answer.rawValue, line: lines[answer], selected: picked == answer,
                command: .start(.answer(task: task.id, answer)))
        }
        return ReplyCard.Answers(
            options: OptionList(.round, rows),
            wrong: picked == .wrong
                ? ReplyCard.Answers.Wrong(placeholder: "What is wrong, or what to do instead", note: DayEngine.keptWords)
                : nil,
            // No tick before its word: a button that showed one read as a thing already done.
            save: ButtonPresentation("Save", role: .secondary, enabled: picked != nil, command: .start(.saveAnswer(task: task.id))))
    }

    internal func replyCopy(_ task: TaskItem, text: String) -> ReplyCard.CopyAndOpen {
        let place = place(of: task)
        return ReplyCard.CopyAndOpen(
            button: ButtonPresentation(
                place == nil ? "Copy" : "Copy and open", glyph: place == nil ? nil : .link, role: .primary,
                command: place == nil ? nil : .start(.open(task: task.id)),
                url: place?.url),
            text: text,
            note: place.map { "This cannot be sent from here. Your words are copied, and \($0.name) opens." }
                ?? "This cannot be sent from here. Your words are copied.")
    }

    /// Whether a receipt's thread can be read for it from here: it says
    /// where it went and after which message, and no call has found its
    /// provider's live read missing.
    internal func looks(for receipt: Receipt) -> Bool {
        receipt.looks && receipt.provider.map { !day.starts.noLiveRead.contains($0) } ?? false
    }

    /// What the row says while a look came too soon after the post.
    static let stillChecking = "Still being checked: a reply can take a minute to arrive. The thread is read again then."
    static let cannotBeRead = "The thread cannot be read from here. Open it to look."
    /// What the row says where the owner opened the thread before the
    /// reply could have arrived: that look says as little as one of the
    /// app's made too soon.
    static let openAgain = "A reply can take a minute to arrive. Open the thread again to look."

    /// A reply that may have gone, as its row says it.
    ///
    /// A look at the thread settles it where one can: found, it went; read
    /// whole and late enough without it, the owner may say it did not go.
    /// Where no look can settle it (the thread cannot be read from here,
    /// it holds more than a look takes, the owner wrote there since in
    /// other words, the message it hangs under is gone) the row's way
    /// forward is `open`, and once the owner opened the thread by it, late
    /// enough for the reply to have been there, it offers both answers as
    /// their own word (`ReplyDraft.ownWord`). Never before.
    /// - Parameter reads: the thread can be read from its provider.
    internal func replyDoubt(_ task: TaskItem, _ receipt: Receipt, _ draft: ReplyDraft, reads: Bool) -> ReplyCard.Doubt {
        // What a look for another receipt found says nothing of this one.
        let own = draft.checkFor == receipt.id
        let checking = own && draft.checking
        // Too soon after the post to count: the core reads again by itself, and the row offers nothing meanwhile.
        let early = own && draft.early && !checking
        let stuck = !reads || (own && draft.undecided != nil)
        let says = draft.ownWord(for: receipt, reads: reads)
        let opened = own ? draft.openedAt : nil
        // Opened, and that look does not count: it came before a reply could have been there.
        let again = stuck && !says && !checking && !early && opened != nil && receipt.state == .unknown
        let note: String? =
            if checking {
                "Looking for it in the thread…"
            } else if early {
                DayEngine.stillChecking
            } else if again {
                DayEngine.openAgain
            } else if !reads {
                DayEngine.cannotBeRead
            } else if own, let problem = draft.checkProblem {
                problem
            } else if own, let at = draft.notFoundAt {
                "Looked at \(clock(at)): your reply is not in the thread."
            } else {
                receipt.error.map(Words.dot)
            }
        // "It did not go" is the owner's to say once the thread was read for this receipt, whole and late enough,
        // and does not hold it; and only of a receipt in `unknown`, since one still `sending` may be another
        // device's, going out now.
        let missed = reads && own && draft.notFoundAt != nil && receipt.state == .unknown
        let link = day.links(for: task.origin).first { $0.id == "source" }
        return ReplyCard.Doubt(
            line: "This may have gone.", text: receipt.text, note: note, link: link,
            checking: checking || early,
            // No button reads a thread again whose first message is gone: no read by it will answer.
            check: reads && !early && !(own && draft.undecided == .gone)
                // It reads the thread again and opens nothing: "Open the thread" is the button that opens.
                ? ButtonPresentation("Look again", command: .start(.check(task: task.id))) : nil,
            notGone: missed || says ? ButtonPresentation("It did not go", role: .quiet, command: .start(.didNotGo(task: task.id))) : nil,
            unmatched: own && !checking ? draft.unmatched.map(replyLine) : [],
            // The thread as a button: it opens the place and has the core remember that the owner went, which is
            // what their own word rests on. Where no look can settle the reply it is the way forward.
            open: link.map {
                ButtonPresentation(
                    "Open the thread", glyph: .link, role: stuck && !says ? .secondary : .quiet, command: .start(.open(task: task.id)), url: $0.url)
            },
            ask: says ? opened.map { "You opened the thread at \(clock($0)). Did your reply go?" } : nil,
            went: says ? ButtonPresentation("It went", role: .secondary, command: .start(.went(task: task.id))) : nil)
    }

    // MARK: Start a session

    /// What a task was made from, as its brief says it. A brief never says
    /// more than the records do: that someone asked only where a record
    /// names who, that the words are the owner's only where a record says
    /// they are, and else neither.
    enum BriefAsk: Equatable, Sendable {
        /// Someone else asked: the task's advice names who (`asking`).
        case asked
        /// The owner's own words (`ownSaying`).
        case mine
        /// Neither is known: a task typed in, a mail nobody is named as
        /// having asked in, a tracker item.
        case task
    }

    /// The second sentence of every brief, whatever the task was made from.
    static let briefReadOnly = "Read only: do not change, send, post, merge or apply anything."

    /// The two sentences every brief opens with: what is below and what to
    /// do with it, by what the task was made from, then the one fixed
    /// sentence that says to change nothing.
    static func briefOpening(_ ask: BriefAsk) -> String {
        let first =
            switch ask {
            case .asked: "Someone asked me the thing quoted below. Look into it and tell me what you find."
            case .mine: "I said the thing quoted below. Look into it and tell me what you find."
            case .task: "Look into the task below and tell me what you find."
            }
        return first + " " + briefReadOnly
    }

    /// The owner's own words in a task's description, where its maker
    /// wrote it as what the owner said: "You said on Tuesday: “I will
    /// go over these tomorrow.”". The words between its quotation
    /// marks. Nil for a description in any other shape: one that says who
    /// asked, one that only describes the task, one that says the owner
    /// said something and quotes nothing.
    static func ownWords(in details: String?) -> String? {
        guard let framed = details.flatMap(framedWords), framed.frame.hasPrefix("You said") else { return nil }
        return framed.words
    }

    /// A description that is the one sentence a task was made with: who
    /// said it, to whom and when, a colon, and their words in quotation
    /// marks. "Lena asked you on Tuesday: “Which build goes to the
    /// pilot?”" is the frame "Lena asked you on Tuesday" and the words in
    /// the marks. Nil for a description in any other shape, and for one
    /// that goes on after the closing mark.
    static func framedWords(in details: String) -> (frame: String, words: String)? {
        let text = Words.prose(details)
        let pairs: [Character: Character] = ["\u{201C}": "\u{201D}", "\"": "\"", "\u{2018}": "\u{2019}", "'": "'"]
        // The first colon that a quotation follows: what stands before it says who, to whom and when.
        var search = text.startIndex
        while let colon = text[search...].firstIndex(of: ":") {
            search = text.index(after: colon)
            let rest = text[search...].drop(while: \.isWhitespace)
            guard let open = rest.first, let close = pairs[open] else { continue }
            var words = rest.dropFirst()
            // To the last closing mark: a sentence's own full stop may follow it.
            while let last = words.last, last.isWhitespace || last == "." { words = words.dropLast() }
            guard words.last == close else { return nil }
            let said = words.dropLast().trimmingCharacters(in: .whitespacesAndNewlines)
            let frame = text[..<colon].trimmingCharacters(in: .whitespacesAndNewlines)
            return said.isEmpty || frame.isEmpty ? nil : (frame, said)
        }
        return nil
    }

    /// The most words a description may hold beside the quotation and
    /// still say only the ask: who, to whom and when ("Leo asked you
    /// directly on Monday 30 November at 17:20").
    static let frameWords = 14

    /// Whether a task's description says only the ask its reply quotes:
    /// the quotation's own words, the sentence the task was made with
    /// around them (`framedWords`), or those words with no more than such
    /// a frame beside them. A description like that is not drawn beside
    /// the quotation, which says who, when and the words once. One that
    /// says more than the quotation does stays.
    static func saysOnlyTheAsk(_ details: String, _ quote: String) -> Bool {
        if sameWords(details, quote) { return true }
        func count(_ text: String) -> Int { text.split(whereSeparator: { !$0.isLetter && !$0.isNumber }).count }
        // The sentence it was made with: what it quotes is the quotation, or a part of it.
        if let framed = framedWords(in: details), count(framed.frame) <= frameWords, holds(quote, framed.words) { return true }
        // It holds the quotation, and beside it no more than who said it and when.
        return holds(details, quote) && count(Words.prose(details)) - count(quote) <= frameWords
    }

    /// Whether one text holds the words of another, whatever their marks
    /// and case.
    internal static func holds(_ text: String, _ words: String) -> Bool {
        let inner = Words.flat(words)
        return !inner.isEmpty && (" " + Words.flat(text) + " ").contains(" " + inner + " ")
    }

    /// The owner's own words a task was made from, as its brief quotes
    /// them, and nil where no record says the words are the owner's. They
    /// are the owner's where the owner wrote the message the check quoted
    /// from (`quotedPage`), where the task's own record says so (its
    /// description is the sentence "You said …: “…”", `ownWords`),
    /// or where the check read that very line in the thread as the owner's
    /// own (`holderWhy` is `asked`, and `holderQuote` holds it).
    /// - Parameter quoted: the line the task's check quoted, where it
    ///   quoted one: only that line is said to be anyone's words, so it is
    ///   the owner's only where one of the two holds it.
    func ownSaying(_ task: TaskItem, quoted: String?) -> String? {
        let said = DayEngine.ownWords(in: task.details)
        guard let quoted else { return said }
        // The owner wrote the message the check quoted from: its own record says whose words they are.
        if quotedPage(task)?.mine == true { return quoted }
        if let said, DayEngine.holds(said, quoted) { return quoted }
        if let advice = advice(task), advice.holderWhy == .asked, let line = advice.holderQuote, DayEngine.holds(line, quoted) { return quoted }
        return nil
    }

    /// The most of a task's own words a brief carries: its address must
    /// hold all of it.
    static let briefLimit = 1200

    /// A text as a quotation in plain text: each line after "> ", with
    /// none of the marks of where it was written (`Words.unmarked`). A
    /// brief is read as plain text where it is drawn and by whoever it is
    /// handed to: a name is a name there, not bold marks or a record's
    /// address.
    internal static func quotation(_ text: String) -> String {
        Words.unmarked(text).split(separator: "\n", omittingEmptySubsequences: false).map { $0.isEmpty ? ">" : "> " + $0 }.joined(separator: "\n")
    }

    /// A task's own words for a brief: its description as it was written,
    /// since an agent reads Markdown and a web link's target is what it
    /// needs, less the paths of records in brackets, and cut at a word
    /// where it is longer than an address carries well. Quoted, it loses
    /// its bold marks, its record links and a chat's ids (`quotation`).
    internal static func briefWords(_ text: String) -> String? {
        let prose = Words.prose(text)
        guard !prose.isEmpty else { return nil }
        guard prose.count > briefLimit else { return prose }
        var cut = String(prose.prefix(briefLimit))
        if let space = cut.lastIndex(where: \.isWhitespace) { cut = String(cut[..<space]) }
        return Words.closed(cut) + "\u{2026}"
    }

    /// The brief for an agent session on a task, composed here from
    /// records alone: no model writes what an agent is told. In order:
    /// 1. two sentences: what is below and what to do with it, by what the
    ///    task was made from (`BriefAsk`), then the one fixed sentence that
    ///    says to change nothing;
    /// 2. what the task was made from, as a quotation under one line that
    ///    says whose words they are, and when and where as its row says
    ///    them. Someone's ask: "Priya asked Wed 18 Nov 15:20, in Linear:"
    ///    over the line a check quoted. The owner's own words: "What I
    ///    said, Wed 18 Nov 17:10, in Slack, #launch:". Words nobody is
    ///    recorded as asking with, whose message names its author: "Stefan
    ///    said Tue 17 Nov 11:00, in Slack:". None of them: where it is
    ///    from and when over the line a check quoted ("From Gmail, Sat 14
    ///    Nov 09:10:"), and where no check quoted one, the task's own
    ///    words (its description, else its name), said to be the task's;
    /// 3. its links: its page at the source and its record, and the place
    ///    its description names where it has no page;
    /// 4. the task's name, where the quotation is not the name already;
    /// then, apart, what the owner adds to every brief.
    ///
    /// It is offered on a task whose check judged that something must be
    /// looked up first, where it is the first step and drawn in full, and
    /// on any task that has a place, behind its one line. The session is
    /// the owner's to start: the button opens a draft at the host, and
    /// nothing runs until they send it there.
    func sessionBrief(_ task: TaskItem) -> SessionBrief? {
        guard task.isOpen || task.isProposed else { return nil }
        let advice = advice(task)
        let first = advice?.step == .check
        let place = place(of: task)
        guard first || place != nil else { return nil }

        // What was asked or said: only what a check quoted is said to be anyone's own words.
        let quoted = askQuote(advice)
        let own = task.details.flatMap(DayEngine.briefWords)
        let asked = asking(task)
        // Whose words they are, by the records alone. The owner's own first: a line that is the owner's is not
        // said to be what someone asked, whoever asked something in the same thread.
        let mine = ownSaying(task, quoted: quoted)
        let ask: DayEngine.BriefAsk = mine != nil ? .mine : asked != nil ? .asked : .task
        let opening = DayEngine.briefOpening(ask)
        let when = askedAt(task).map(dateTime)
        let source = day.source(of: task.origin)
        // The lines over the quotation, and the words quoted under them.
        let over: [String]
        let words: String
        if let mine {
            // When is said only where nobody else is named as asking: the time kept is then when these words were said.
            let label = ["What I said", asked == nil ? when : nil, source.map { "in \($0)" }].compactMap { $0 }.joined(separator: ", ")
            (over, words) = ([label + ":"], mine)
        } else {
            // Who asked, when and where. Where no record says who asked, who wrote the message the check quoted,
            // where its record names them: they said it, and nobody is said to have asked. Where no record says who,
            // only where it is from and when.
            let said: String =
                if let asked {
                    (["\(asked.who) asked"] + [when].compactMap { $0 }).joined(separator: " ") + (source.map { ", in \($0)" } ?? "")
                } else if quoted != nil, let who = saidBy(task) {
                    (["\(who) said"] + [when].compactMap { $0 }).joined(separator: " ") + (source.map { ", in \($0)" } ?? "")
                } else if let source {
                    (["From \(source)"] + [when].compactMap { $0 }).joined(separator: ", ")
                } else {
                    when.map { "Said \($0)" } ?? ""
                }
            if let quoted {
                (over, words) = ([(said.isEmpty ? "What was said" : said) + ":"], quoted)
            } else {
                (over, words) = ((said.isEmpty ? [] : [said + "."]) + [DayEngine.briefWritten], own ?? task.name)
            }
        }
        var parts = [opening, (over + [DayEngine.quotation(words)]).joined(separator: "\n")]
        var links = day.links(for: task.origin)
        if let place, !links.contains(where: { $0.url == place.url }) {
            links.append(SourceLink(id: "place", title: place.name, label: "Open in \(place.name)", url: place.url))
        }
        if !links.isEmpty { parts.append(links.map { "\($0.title): \($0.url)" }.joined(separator: "\n")) }
        // The name once: not again under a quotation that is the name.
        if quoted != nil || own != nil { parts.append("Task: \(task.name)") }
        let brief = parts.joined(separator: "\n\n")
        // As a view draws it: the name is the card's title, so where the text quotes only the name nothing is
        // drawn as a quotation, and the line that says the name is the task as it was written down goes with it.
        let named = mine == nil && quoted == nil && own == nil

        let recipe = day.preference.recipe
        let prompt = recipe.isEmpty ? brief : brief + "\n\n" + recipe
        let investigate = ButtonPresentation(
            FirstStep.session.title, glyph: .moss, role: first ? .primary : .secondary, enabled: day.reachable,
            command: .runAgent(
                agent: TodayKinds.assistant, agentName: "Moss", title: task.name, actionTitle: FirstStep.session.title,
                subject: .task(task.id), prompt: prompt, context: [task.path]))
        return SessionBrief(
            id: task.id, first: first, brief: brief, opening: opening, over: named ? over.filter { $0 != DayEngine.briefWritten } : over,
            quote: named ? nil : Words.unmarked(words), links: links, recipe: recipe.isEmpty ? nil : SessionBrief.Recipe(text: recipe),
            prompt: prompt,
            start: investigate, note: "Follow the investigation in Updates.")
    }

    /// The line over a brief's quotation where the words quoted are the
    /// task's own and nobody's: its description, else its name.
    static let briefWritten = "The task as it was written down:"

    // MARK: Open, and coming back

    /// That the owner went to a task's place from the app, and when: its
    /// return point where that is a mark of having looked, else what this
    /// device remembers of the last place it opened.
    func opened(_ task: TaskItem) -> OpenedMark? {
        let last = day.starts.opened.flatMap { $0.task == task.id ? $0.at : nil }
        guard let at = [day.starts.viewed[task.path], last].compactMap({ $0 }).max() else { return nil }
        // Of today it is a clock time, as "Sent at 11:43." is; of another day, the moment as every line says one.
        let when = isToday(at) ? "at \(clock(at))" : dateTime(at)
        return OpenedMark(line: "You opened this \(when)", at: at, returned: last != nil)
    }
}

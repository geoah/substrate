import Foundation
import SubstrateCore
import SubstrateRuntime
import SubstrateScreens

/// The root's presenter: the day made from the state, then every word the
/// app's screens show, by the engine.
public enum TodayPresenter {
    /// The day the engine reads, from what the root holds.
    public static func day(_ state: TodayApp.State, now: Date, calendar: Calendar) -> Day {
        var day = Day(now: now, calendar: calendar)
        day.discovery = state.discovery ?? Discovery()
        day.take(state.linked.records.values)
        day.take(state.requests)
        day.take(state.approvals.filter { !state.decidedApprovals.contains($0.id) })
        day.take(state.contacts.values)
        day.prepRuns = state.prepRuns
        day.recentSources = state.recentRecords
        day.occurrences = state.windows.occurrences.compactMap(Occurrence.init)
        // Only what is on the owner's own calendars is a meeting of theirs.
        day.meetings = Meeting.merged(state.windows.ownMeetings.compactMap(Meeting.init))
        day.stale = state.stale
        day.drafts = state.drafts
        // The day's notes are another day's until the owner looks.
        if let notes = state.notes, notes.day == day.today { day.notes = notes }
        day.exchanges = state.exchanges
        day.threads = state.threads
        var summaries: [String: ChatThreadSummary] = [:]
        for record in state.windows.chatThreads {
            if let summary = ChatThreadSummary(record) {
                summaries[summary.id] = summary
            }
        }
        day.chatThreads = summaries
        day.sandboxResults = state.windows.sandboxResults
        for (scope, threadID) in state.windows.openingBindings where day.threads[scope] == nil {
            let timestamp = summaries[threadID]?.updatedAt ?? state.windows.readAt ?? now
            day.threads[scope] = MossThread(thread: threadID, at: timestamp)
        }
        day.reachable = state.reachable && state.linked.link?.online != false
        // Read from the device, and not in the first read of a repository it kept nothing of: the read with no
        // bookmark to resume the watch from (`LinkedRecordsState.cursor`).
        day.read = state.linked.loaded && !(state.linked.phase == .reading && state.linked.cursor == nil)
        // A window read covers its own day and the two after: one from further back says nothing of today.
        if state.discovery?.calendars.isEmpty == false {
            let covers = state.windows.readAt.map { calendar.date(byAdding: .day, value: 3, to: calendar.startOfDay(for: $0)) ?? $0 }
            day.meetingsRead = covers.map { $0 > day.startOfToday } ?? false
        }
        day.server = state.linked.link?.server
        if state.linked.link?.signedIn == true { day.evidenceRepository = state.linked.link?.repository }
        day.sources = state.sources
        day.starts.take(state.starts, link: state.linked.link)
        return day
    }

    public static func present(_ state: TodayApp.State, linked: LinkedRecords, build: BuildFacts, now: Date, calendar: Calendar) -> TodayPresentation {
        let day = day(state, now: now, calendar: calendar)
        let engine = DayEngine(day)
        let reminds = state.permission == .on || state.permission == .notTimeSensitive
        var out = TodayPresentation(
            pane: engine.pane, pages: PageSource(maker: engine, stamp: state.revision &+ Int(now.timeIntervalSince1970 / 60)),
            notices: linked.notice(state.linked).map { [$0] } ?? [],
            problem: state.problem.map { ProblemPresentation(title: "A change was not kept", message: $0) }, settings: TodaySettings.sections(day),
            storage: TodaySettings.storage(state.usage ?? [], waiting: state.linked.queue.count),
            about: AboutPresentation.present(
                appName: TodayApp.appName, version: build.version, channel: build.channel, offered: state.offered,
                privacyPolicy: build.privacyPolicy), reminders: reminds ? engine.reminders : [], nextChange: engine.nextChange)
        out.moss = TodaySettings.moss(day)
        out.briefs = TodaySettings.briefs(day)
        out.writing = state.exchanges.contains { $0.state == .writing }
        out.runs = engine.agentRuns
        out.server = day.server
        out.island = engine.island(pane: out.pane, runs: out.runs)
        for (task, delivery) in state.deliveries ?? [:] where day.task(task)?.version == delivery.version {
            out.island.taskContexts[task]?.delivery = delivery
        }
        if let transfer = state.evidence, out.island.taskContexts[transfer.target.task]?.evidenceTarget == transfer.target {
            out.island.taskContexts[transfer.target.task]?.evidenceStatus = transfer.status
        }
        if let reviews = state.reviews {
            for (id, context) in out.island.taskContexts {
                if let target = context.review { out.island.taskContexts[id]?.reviewState = reviews[target.id] }
            }
        }
        out.island.isLoading = !day.read
        out.island.isSyncing =
            !day.read
            || state.linked.phase == .reading
            || (state.linked.link?.signedIn == true && state.linked.link?.online != false
                && ((state.discovery == nil && state.discoveryProblem == nil)
                    || (state.windows.readAt == nil && state.windowsProblem == nil)))
        return out
    }

    /// Settings as one screen: the app's sections, then the kit's.
    public static func settings(_ link: LinkPresentation<TodayPresentation>, _ app: TodayPresentation) -> SettingsPresentation {
        SettingsPresenter.screen(app.settings, link: link, storage: app.storage, about: app.about)
    }
}

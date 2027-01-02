import SwiftUI
import WorkoutsCore

/// One exercise (DESIGN.md §7.9): its facts stacked label over value, the
/// estimated 1RM trend (or the longest hold, or the most reps), and every
/// session with it, newest first, its sets in order with their labels.
struct ExerciseDetailView: View {
    let exerciseID: ExerciseID
    /// Beside a session on a wide screen: opens a past one over both, so it
    /// stays when the phone closes and this view goes.
    var showSession: ((SessionID) -> Void)?

    @Environment(AppModel.self) private var app
    @Environment(SessionModel.self) private var session
    @State private var months = ExerciseTrend.ranges[1]
    @State private var chartSession: SessionID?

    var body: some View {
        // An exercise added in the gym and not saved to the catalogue lives in the session's snapshot.
        if let exercise = app.exercises[exerciseID] ?? session.state?.exercises[exerciseID] {
            let detail = ExercisePresenter.detail(exercise, history: app.historyIndex, settings: app.presenterSettings)
            titled(list(detail), detail.name)
        } else {
            ContentUnavailableView("Exercise not found", systemImage: "list.bullet")
        }
    }

    /// The bar has the session's title there: the name is the list's own.
    private var isBesideSession: Bool { showSession != nil }

    @ViewBuilder
    private func titled(_ list: some View, _ name: String) -> some View {
        if isBesideSession {
            list
        } else {
            list
                .navigationTitle(name)
                .navigationBarTitleDisplayMode(.inline)
                .navigationDestination(item: $chartSession) { id in
                    SessionDetailView(sessionID: id)
                }
        }
    }

    /// Its facts first on its own page; beside a session what was done before, under its name.
    private func list(_ detail: ExerciseDetailPresentation) -> some View {
        List {
            if isBesideSession {
                Text(detail.name)
                    .font(.title3.weight(.semibold))
                    .accessibilityAddTraits(.isHeader)
                    .listRowBackground(Color.clear)
                    .listRowInsets(EdgeInsets(top: 0, leading: 4, bottom: 0, trailing: 4))
                done(detail)
                facts(detail)
            } else {
                facts(detail)
                done(detail)
            }
        }
        .listStyle(.insetGrouped)
    }

    private func facts(_ detail: ExerciseDetailPresentation) -> some View {
        Section {
            ForEach(detail.facts) { fact in
                LabelledValueView(fact)
            }
            if detail.isLocal {
                Label(ExerciseRow.localText, systemImage: "iphone")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private func done(_ detail: ExerciseDetailPresentation) -> some View {
        if detail.trend.metric != .none {
            Section {
                trend(detail.trend)
            } header: {
                Text(detail.trend.title)
                    .textCase(nil)
            }
        }
        Section("History") {
            if detail.sessions.isEmpty {
                Text("Not done yet.")
                    .foregroundStyle(.secondary)
            }
            ForEach(detail.sessions) { session in
                NavigationLink(value: session.id) {
                    VStack(alignment: .leading, spacing: 4) {
                        HStack(spacing: 6) {
                            Text(session.title)
                                .font(.subheadline.weight(.semibold))
                            if session.isDeload {
                                Text("Deload")
                                    .font(.caption)
                                    .foregroundStyle(.secondary)
                            }
                        }
                        ForEach(Array(session.lines.enumerated()), id: \.offset) { _, line in
                            Text(line)
                                .font(.subheadline.monospacedDigit())
                                .foregroundStyle(.secondary)
                        }
                    }
                    .accessibilityElement(children: .combine)
                }
            }
        }
    }

    @ViewBuilder
    private func trend(_ trend: ExerciseTrend) -> some View {
        let points = trend.points(lastMonths: months, now: .now, calendar: app.presenterSettings.calendar)
        Picker("Range", selection: $months) {
            ForEach(ExerciseTrend.ranges, id: \.self) { months in
                Text(months == 12 ? "1Y" : "\(months)M")
                    .accessibilityLabel(months == 12 ? "1 year" : "\(months) months")
                    .tag(months)
            }
        }
        .pickerStyle(.segmented)
        if trend.hasTrend(points) {
            E1RMChart(trend: trend, points: points) { id in
                if let showSession { showSession(id) } else { chartSession = id }
            }
            .frame(height: 200)
            .padding(.vertical, 4)
        } else {
            Text(ExerciseTrend.notEnough)
                .font(.subheadline)
                .foregroundStyle(.secondary)
        }
    }
}

#if DEBUG
#Preview {
    let app = PreviewData.app()
    NavigationStack {
        ExerciseDetailView(exerciseID: SampleRoutine.exerciseID("leg-press-machine"))
    }
    .environment(app)
    .environment(PreviewData.noSession(app))
}
#endif

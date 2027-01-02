import SubstrateUI
import SwiftUI
import WorkoutsCore

/// The Rows session layout (DESIGN.md §7.6a), the default: the session's
/// blocks as opaque cards of one-line sets, the open set in place (any set
/// opens with a tap), and a floating glass island at the bottom. It reads
/// `presentation.rowsLayout` and sends the same commands as the Table. After
/// a Log the list brings the next open set into view, never while a finger
/// is on it. The island's bar insets the list, so nothing it holds ever
/// covers the set being edited; it keeps its docked height until the list is
/// idle, so an undock never moves the content under a finger (`RowsDock`).
///
/// On an iPhone Duo's inner display the list has one side of the fold and the
/// open set's exercise the other, with the bar at its foot: what the last
/// sessions were is beside the set being done, and the keypad covers no list.
struct RowsSessionView: View {
    let presentation: SessionPresentation
    let finish: () -> Void
    let showExercise: (ExerciseID) -> Void
    let showSession: (SessionID) -> Void

    @Environment(SessionModel.self) private var session
    @Environment(CoverModel.self) private var cover
    @Environment(RowsScreenModel.self) private var screen
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var scrollPhase: ScrollPhase = .idle
    /// The open row changed while the list was being dragged: scroll once it settles.
    @State private var scrollPending = false
    /// The bar's height with the open set docked: held while the list moves.
    @State private var dockedBarHeight: CGFloat = 0
    /// Takes the list back to the open set once a fold has settled.
    @State private var settling: Task<Void, Never>?

    private var layout: RowsLayout { presentation.rowsLayout }

    private var isResting: Bool { layout.island.rest != nil }

    /// The open editor's Log button is on screen: the island leaves the next set out.
    private var editorInView: Bool { !screen.dock.isDocked }

    var body: some View {
        ScrollViewReader { proxy in
            GeometryReader { room in
                let sides = Sides(room)?.roomy
                SidesLayout(sides: sides) {
                    list(proxy, hasBar: sides == nil)
                    if sides != nil { openExercise(proxy) }
                }
                .onChange(of: sides == nil, initial: true) { _, isOneSided in
                    screen.barCoversList = isOneSided
                }
                // Opened, closed or turned: the list is another size, and the
                // set being done is still the one to show, once the fold has settled.
                .onChange(of: sides) {
                    settling?.cancel()
                    settling = Task {
                        // Twice: the bar takes its new height after the list has its own.
                        for _ in 0 ..< 2 {
                            try? await Task.sleep(for: .milliseconds(450))
                            // Not from under a finger, nor away from a done set being fixed.
                            guard !Task.isCancelled, !scrollPhase.isUnderFinger, screen.fixing == nil else { return }
                            await centerOpenRow(proxy)
                        }
                    }
                }
                .onDisappear { settling?.cancel() }
            }
        }
        .background(Color(.systemGroupedBackground))
    }

    /// The other side: the open set's exercise, and the bar.
    private func openExercise(_ proxy: ScrollViewProxy) -> some View {
        Group {
            if let exercise = openExerciseID {
                ExerciseDetailView(exerciseID: exercise, showSession: showSession)
                    .id(exercise)
            } else {
                Color.clear
            }
        }
        .safeAreaBar(edge: .bottom) { bottomBar(proxy) }
    }

    /// The exercise of the open set; the last one's when every set is done.
    private var openExerciseID: ExerciseID? {
        let slot = layout.openRow.flatMap { layout.item($0)?.slot }
        return (presentation.cards.first { $0.slot == slot } ?? presentation.cards.last)?.exercise
    }

    private func list(_ proxy: ScrollViewProxy, hasBar: Bool) -> some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 12) {
                if session.historyUnread {
                    HistoryUnreadBanner()
                }
                if session.journalWriteFailed {
                    NotSavingBanner()
                }
                if session.alertsOff {
                    AlertsOffBanner()
                }
                ForEach(layout.blocks) { block in
                    RowsBlockView(
                        block: block, presentation: presentation, isResting: isResting,
                        showExercise: showExercise
                    )
                    .id(block.id)
                }
                Button {
                    cover.sheet = .addExercise(after: nil)
                } label: {
                    Label("Add exercise", systemImage: "plus")
                        .font(.headline)
                        .frame(maxWidth: .infinity, minHeight: 36)
                }
                .buttonStyle(.bordered)
                .padding(.top, 4)
            }
            .padding(.horizontal, 16)
            .padding(.top, 4)
            .padding(.bottom, 16)
            .animation(.smooth(duration: 0.3), value: layout.openRow)
            .animation(.smooth(duration: 0.25), value: screen.fixing?.row)
        }
        .background(Color(.systemGroupedBackground))
        .scrollEdgeEffectStyle(.soft, for: .bottom)
        .safeAreaBar(edge: .bottom) {
            if hasBar { bottomBar(proxy) }
        }
        .onGeometryChange(for: CGRect.self) {
            $0.frame(in: .global)
        } action: { frame in
            screen.listFrame = frame
        }
        .onScrollPhaseChange { _, phase in
            scrollPhase = phase
            screen.scrollPhase(isIdle: phase == .idle)
            if phase == .idle, scrollPending {
                scrollPending = false
                scrollToOpenRow(proxy)
            }
        }
        .onChange(of: layout.openRow) { _, _ in
            if scrollPhase == .idle {
                scrollToOpenRow(proxy)
            } else {
                scrollPending = true
            }
        }
        .onChange(of: presentation, initial: true) { _, _ in
            screen.reconcile(with: layout, entryCheckRow: session.entryCheck?.row)
        }
        .onChange(of: reduceMotion, initial: true) { _, reduce in
            screen.dockAnimation = reduce ? .easeInOut(duration: 0.2) : .smooth(duration: 0.3)
        }
        .onChange(of: screen.typing?.row) { _, row in
            // The keypad takes the bottom: keep the field it types into in view,
            // unless it types into the docked set, which the keypad names.
            guard let row, screen.typing?.fromIsland != true else { return }
            Task {
                try? await Task.sleep(for: .milliseconds(120))
                withAnimation(.smooth) { proxy.scrollTo(row, anchor: nil) }
            }
        }
        .onChange(of: session.scrollTarget, initial: true) { _, target in
            guard let target else { return }
            session.scrollTarget = nil
            scroll(to: target, proxy: proxy)
        }
        .task {
            // A cover opened mid-session shows the set to do now.
            try? await Task.sleep(for: .milliseconds(80))
            scrollToOpenRow(proxy, animated: false)
        }
        .onDisappear { screen.leave() }
    }

    // MARK: - The bottom

    private func bottomBar(_ proxy: ScrollViewProxy) -> some View {
        // Steps aside while a sheet is up: its glass would show through the sheet's.
        let hidden = cover.sheet != nil
        return VStack(spacing: 8) {
            if let typing = screen.typing {
                RowsKeypadPanel(
                    typing: typing,
                    tint: tint(for: typing),
                    onKey: { screen.type($0, session: session) },
                    onPatch: { screen.enter($0, session: session) },
                    onDone: { screen.typing = nil },
                    onCancel: { screen.cancelTyping(session: session) }
                )
                .padding(.horizontal, 8)
                .transition(.move(edge: .bottom).combined(with: .opacity))
            } else {
                if let undo = screen.undo {
                    RowsUndoToast(undo: undo) { screen.undoLast(session: session) }
                        .padding(.horizontal, 12)
                }
                RowsIslandView(
                    island: layout.island,
                    editorInView: editorInView,
                    perform: { screen.perform($0, session: session, cover: cover) },
                    showOpenRow: { scrollToOpenRow(proxy) },
                    showLine: { screen.showLine($0, session: session) },
                    finish: finish,
                    addExercise: { cover.sheet = .addExercise(after: nil) }
                )
                // 12 pt from the screen's edges: on a Plus or Pro Max phone the
                // docked set's values, RPE and Log then share one row.
                .padding(.horizontal, 12)
            }
        }
        .padding(.bottom, 6)
        .onGeometryChange(for: CGFloat.self) {
            $0.size.height
        } action: { height in
            if screen.dock.isDocked, screen.typing == nil { dockedBarHeight = height }
        }
        // Undocked while the list moves: the island shrinks, the inset does not.
        .frame(
            minHeight: screen.dock.holdsHeight && !screen.dock.isDocked && screen.typing == nil ? dockedBarHeight : nil,
            alignment: .bottom
        )
        // The viewport's foot: the bar's top on screen, at its held height too.
        .onGeometryChange(for: CGFloat.self) {
            $0.frame(in: .global).minY
        } action: { top in
            screen.barTop = top
        }
        .animation(.smooth(duration: 0.25), value: screen.typing?.row)
        .animation(.smooth(duration: 0.25), value: screen.undo)
        .opacity(hidden ? 0 : 1)
        .allowsHitTesting(!hidden)
        .accessibilityHidden(hidden)
        .animation(.smooth(duration: 0.2), value: hidden)
    }

    private func tint(for typing: RowsScreenModel.Typing) -> Color {
        let editor = layout.item(typing.row)?.editor
        return RowsStyle.tint(editor?.tint ?? .accent)
    }

    // MARK: - Scrolling

    /// The least scroll that shows the open set whole; none when it already
    /// is. Nothing docks while it runs: the editor is on its way into view.
    private func scrollToOpenRow(_ proxy: ScrollViewProxy, animated: Bool = true) {
        guard let row = layout.openRow, let block = layout.blocks.first(where: { $0.item(row) != nil }) else { return }
        screen.seek()
        Task {
            // A lazy block far away is laid out first, then its row is brought in.
            if animated {
                withAnimation(.smooth) { proxy.scrollTo(block.id, anchor: nil) }
            } else {
                proxy.scrollTo(block.id, anchor: nil)
            }
            try? await Task.sleep(for: .milliseconds(60))
            if animated {
                withAnimation(.smooth) { proxy.scrollTo(row, anchor: nil) }
            } else {
                proxy.scrollTo(row, anchor: nil)
            }
        }
    }

    /// The open set in the middle of a list that has just changed its size.
    /// Its block goes first only where the set is not laid out: a lazy list
    /// goes back to the block it was sent to each time it measures itself.
    private func centerOpenRow(_ proxy: ScrollViewProxy) async {
        guard let row = layout.openRow, let block = layout.blocks.first(where: { $0.item(row) != nil }) else { return }
        screen.seek()
        if screen.laidOut != row {
            proxy.scrollTo(block.id, anchor: nil)
            try? await Task.sleep(for: .milliseconds(60))
        }
        proxy.scrollTo(row, anchor: .center)
    }

    /// The jump menu, a deep link, an added exercise, the entry check's Edit,
    /// Finish's way back. The open set takes the least scroll that shows it,
    /// and never while a finger is on the list (§7.6a).
    private func scroll(to target: WorkoutsCore.ScrollTarget, proxy: ScrollViewProxy) {
        if target.row != layout.openRow { screen.jumped() }
        if let row = target.row, row == layout.openRow {
            if scrollPhase == .idle {
                scrollToOpenRow(proxy)
            } else {
                scrollPending = true
            }
            return
        }
        let slot = target.slot ?? target.row.flatMap { layout.item($0)?.slot }
        guard let slot, let block = layout.blocks.first(where: { $0.slots.contains(slot) }) else { return }
        Task {
            // The jump menu closes first; a scroll issued while it animates
            // out landed short or past the block on the simulator.
            try? await Task.sleep(for: .milliseconds(300))
            // A lazy list estimates the heights of blocks it has not laid out,
            // so jump without animation until the target is laid out, then
            // settle on it with one animated pass.
            for _ in 0 ..< 2 {
                proxy.scrollTo(block.id, anchor: .top)
                try? await Task.sleep(for: .milliseconds(80))
            }
            if let row = target.row {
                withAnimation(.smooth) { proxy.scrollTo(row, anchor: .center) }
            } else {
                withAnimation(.smooth) { proxy.scrollTo(block.id, anchor: .top) }
            }
        }
    }
}

/// The Rows layout's large title and its subtitle, the session's length,
/// which the bar keeps once the title folds into it. The system draws both;
/// the clock is paused and resumed from the `…` menu. The Table keeps its
/// inline title over its own header.
struct RowsLargeTitle: ViewModifier {
    let isOn: Bool
    let subtitle: String

    func body(content: Content) -> some View {
        if isOn {
            content
                .navigationSubtitle(Text(subtitle))
                .navigationBarTitleDisplayMode(.large)
        } else {
            content
                .navigationBarTitleDisplayMode(.inline)
        }
    }
}

extension ScrollPhase {
    /// A finger moves the list, or its throw still does.
    fileprivate var isUnderFinger: Bool { self == .tracking || self == .interacting || self == .decelerating }
}

/// How long the session has run, to the minute, and when it should end:
/// `24 min · ends ~10:12`, `Paused, 24 min`. The finish time, not a
/// countdown: it stays right while the plan holds, and moves when a set or
/// a rest does.
enum RowsClock {
    static func text(_ header: SessionHeaderStats, at now: Date) -> String {
        let end = header.clockPausedAt ?? now
        let length = Format.sessionLength(Seconds(max(0, end.timeIntervalSince(header.clockStart))))
        return header.isPaused ? "Paused, \(length)" : [length, header.endsText].compactMap { $0 }.joined(separator: " \u{00B7} ")
    }
}

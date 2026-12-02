import SubstrateUI
import SwiftUI
import TodayCore

/// Every open task, as a page: a field that narrows them as it is typed
/// in, the filter as one line that opens its list in place, and the tasks
/// grouped by project. A project's head opens the project; a task's words
/// open the task, and its tick finishes it, after the countdown every tick
/// has. What is typed is the view's alone: nothing is sent for it.
struct OpenTasksPageView: View {
    @Environment(\.sizes) private var sizes
    var page: OpenTasksPage

    @Environment(PaneViewState.self) private var state
    @Environment(\.colorScheme) private var scheme
    @State private var typed: String
    @FocusState private var focused: Bool

    private static let filterID = "door:opentasks:filter"

    /// - Parameter typed: what stands in the field at first, for a drawing.
    init(page: OpenTasksPage, typed: String = "") {
        self.page = page
        _typed = State(initialValue: typed)
    }

    var body: some View {
        PageTitle(icon: .glyph(.task), title: page.title)
        search
        DoorView(door: page.filter, open: state.open(Self.filterID))
            .onChange(of: page.filter.options.selected?.id) { _, _ in
                // A choice takes effect at once: it is seen filled, then its list closes over what it left.
                Task { @MainActor in
                    try? await Task.sleep(for: .milliseconds(450))
                    if state.isOpen(Self.filterID) { state.toggle(Self.filterID) }
                }
            }
        let groups = page.shown(matching: typed)
        if let empty = page.empty {
            PageText(empty, quiet: true)
        } else if groups.isEmpty {
            PageText(page.noMatch, quiet: true)
        } else {
            ForEach(groups) { OpenTasksGroupView(group: $0).transition(.arrive) }
        }
    }

    /// The field: a bed with the glass of what narrows a list before its
    /// words, and the way to empty it at its end while it holds something.
    private var search: some View {
        HStack(spacing: 8) {
            Image(systemName: Symbol.search.systemName)
                .font(sizes.font(.subheadline, weight: .semibold))
                .foregroundStyle(.inkSecond)
                .accessibilityHidden(true)
            TextField(page.search, text: $typed)
                .font(sizes.text.field)
                .textFieldStyle(.plain)
                .focused($focused)
                .submitLabel(.search)
                .autocorrectionDisabled()
                #if os(iOS)
            .textInputAutocapitalization(.never)
                #endif
                .frame(minHeight: sizes.target)
            if !typed.isEmpty {
                IconButton(Symbol.dismiss, label: page.clear, small: true) { typed = "" }.transition(.opacity)
            }
        }
        .padding(.leading, 14)
        .padding(.trailing, typed.isEmpty ? 14 : 0)
        .background(TodayLook.bed(scheme), in: Capsule())
        .writes(focused)
    }
}

/// One project's open tasks: its head, which opens the project, and its
/// tasks under it, parted by hairlines, on the page's own card and in no
/// bed of their own. Every line of the page stands on one grid: a flag's
/// stripe at the card's edge, the project's tile after it, and every name,
/// a project's and a task's, on one edge after the tile's room. The tasks
/// on no project have a head that opens nothing.
struct OpenTasksGroupView: View {
    @Environment(\.sizes) private var sizes
    var group: OpenTasksPage.Group
    @Environment(\.pane) private var pane

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let route = group.opens {
                Button {
                    pane.open(route)
                } label: {
                    head.contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityValue(group.stripe.spoken)
                .accessibilityHint("Opens its page")
            } else {
                head.accessibilityAddTraits(.isHeader)
            }
            ForEach(group.rows) { OpenTaskRowView(row: $0) }
        }
    }

    private var head: some View {
        HStack(alignment: .center, spacing: 0) {
            // The tile's room is kept where there is no tile, so every name starts on one edge.
            ZStack {
                if let tile = group.tile { TileView(tile: tile, size: .row) }
            }
            .frame(width: sizes.leadBox)
            .padding(.trailing, OpenTasksGrid.gap)
            Text(group.name).font(sizes.text.rowTitle).foregroundStyle(.ink).multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
            if let pill = group.pill { PillView(pill).padding(.leading, 8) }
            Spacer(minLength: 4)
            // It opens a page: the arrow right, in the column a task's tick is in.
            if group.opens != nil { RowChevron(turn: .page).frame(width: sizes.target) }
        }
        .stripe(group.stripe, inset: 4, room: OpenTasksGrid.stripeRoom)
        .padding(.leading, group.stripe.flag == nil ? OpenTasksGrid.stripeRoom : 0)
        .frame(minHeight: sizes.target)
    }
}

/// The page's grid, from the card's own edge: the room a flag's stripe
/// takes, and from a tile to the name after it.
enum OpenTasksGrid {
    static let stripeRoom: CGFloat = 10
    static let gap: CGFloat = 8
}

/// One open task on the page: its name, cut at two lines, one line of why
/// or when where there is either, and its tick at the middle of the name's
/// first line. Its flag's stripe is at the card's edge, where its
/// project's is, and its words start where its project's name does.
struct OpenTaskRowView: View {
    @Environment(\.sizes) private var sizes
    var row: OpenTasksPage.Row

    @Environment(PaneViewState.self) private var state
    @Environment(\.pane) private var pane

    /// Finished a moment ago and not yet written: crossed out, and a tap on its tick still takes it back.
    private var struck: Bool { state.phase("task:" + row.id) == .settled }

    var body: some View {
        HStack(alignment: .top, spacing: sizes.row.controlGap) {
            Button {
                pane.open(row.opens)
            } label: {
                VStack(alignment: .leading, spacing: sizes.row.textGap) {
                    Text(row.title)
                        .font(sizes.text.bodyStrong)
                        .foregroundStyle(struck ? AnyShapeStyle(.inkSecond) : AnyShapeStyle(.ink))
                        .strikethrough(struck)
                        .lineLimit(2)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                    if let context = row.context {
                        Text(context).font(sizes.text.footnote).foregroundStyle(.inkSecond).lineLimit(1)
                    }
                    if let line = row.line {
                        Text(line).font(sizes.text.footnote).foregroundStyle(.inkSecond).lineLimit(1)
                    }
                    if let pill = row.pill { PillView(pill).padding(.top, 3) }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityValue(row.stripe.spoken)
            .accessibilityHint("Opens its page")
            Text(verbatim: "H")
                .font(sizes.text.bodyStrong)
                .hidden()
                .frame(width: sizes.target)
                .overlay { PaneButton(row.tick, small: true) }
        }
        .padding(.leading, sizes.leadBox + OpenTasksGrid.gap)
        .padding(.vertical, sizes.gap)
        .stripe(row.stripe, inset: 6, room: OpenTasksGrid.stripeRoom)
        .padding(.leading, row.stripe.flag == nil ? OpenTasksGrid.stripeRoom : 0)
        .frame(minHeight: sizes.target)
        .rowLine()
    }
}

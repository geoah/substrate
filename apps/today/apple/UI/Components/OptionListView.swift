import SubstrateUI
import SwiftUI
import TodayCore

/// The one control for a choice: a list of rows, one option each, and
/// every row is always there. The chosen row is filled; tapping another
/// moves the choice. Choosing hides, moves, closes and sends nothing: a
/// tap only sends the row's command.
struct OptionListView: View {
    @Environment(\.sizes) private var sizes
    var list: OptionList
    /// On the urgent card, whose fill the bed sits on.
    var onTint = false

    @Environment(\.pane) private var pane
    @Environment(\.colorScheme) private var scheme
    /// The chosen row's fill is one thing that moves to the row chosen next.
    @Namespace private var choice

    init(_ list: OptionList, onTint: Bool = false) {
        self.list = list
        self.onTint = onTint
    }

    var body: some View {
        VStack(spacing: 2) {
            // One grid down the list: where some rows have an icon, a row with none keeps its room.
            let room = list.rows.compactMap(\.icon).first
            ForEach(list.rows) { row in
                Button {
                    pane.send(row.command)
                } label: {
                    OptionRowView(row: row, mark: list.mark, choice: list.mark == .round ? choice : nil, room: row.icon == nil ? room : nil)
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(row.selected ? .isSelected : [])
            }
        }
        .padding(4)
        .background(
            onTint ? TodayLook.urgent.color.opacity(scheme == .dark ? 0.16 : 0.10) : TodayLook.bed(scheme),
            in: RoundedRectangle(cornerRadius: sizes.bedRadius, style: .continuous))
    }
}

/// One option: its mark, what leads its name, the name with the Suggested
/// pill after it, one line saying what choosing it means (on the selected
/// row and on the assistant's), and the assistant's reason in its hue.
struct OptionRowView: View {
    @Environment(\.sizes) private var sizes
    var row: OptionRow
    var mark: OptionList.Mark
    /// Where one option at most is chosen, the fill of the chosen row is
    /// the same fill in every row of the list: it moves to the next choice.
    var choice: Namespace.ID?
    /// An icon of the list's other rows, where this row has none: its room
    /// is kept, so every name of the list starts on one line.
    var room: Icon?
    /// It is a row of a form's section (Settings), which gives every row
    /// its room and its surface: the option draws neither, and its filled
    /// mark is what says it is the chosen one, as the rows around it are
    /// drawn. Not a panel inside the section's own.
    var formRow = false

    @Environment(\.colorScheme) private var scheme

    var body: some View {
        HStack(alignment: .top, spacing: sizes.gap) {
            OptionMark(mark: mark, selected: row.selected)
            if let stripe = row.stripe { FlagSwatch(stripe: stripe).padding(.top, 1) }
            if let icon = row.icon { IconView(icon: icon, size: .chip).padding(.top, 1) }
            if let room { IconView(icon: room, size: .chip).padding(.top, 1).hidden().accessibilityHidden(true) }
            VStack(alignment: .leading, spacing: 2) {
                WrapLayout(spacing: 8) {
                    Text(row.name)
                        .font(row.selected ? sizes.text.optionChosen : sizes.text.option)
                        .foregroundStyle(.ink)
                        .multilineTextAlignment(.leading)
                    if row.suggested { PillView(.suggested) }
                }
                if let line = row.line, row.selected || row.suggested {
                    Text(line).font(sizes.text.footnote).foregroundStyle(.inkSecond)
                }
                if let reason = row.reason, row.suggested {
                    Text(reason).font(sizes.text.footnote).foregroundStyle(.mossWords)
                }
                if let quote = row.quote {
                    Text(quote).font(sizes.text.footnote).italic().foregroundStyle(.inkSecond)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            // A filter's row ends with how many it holds, in the name's own line.
            if let count = row.count {
                Text(count).font(sizes.text.option.monospacedDigit()).foregroundStyle(.inkSecond).fixedSize()
            }
        }
        .padding(formRow ? 0 : sizes.gap)
        .frame(minHeight: formRow ? nil : sizes.target)
        .background {
            if row.selected, !formRow {
                let fill = RoundedRectangle(cornerRadius: sizes.optionRadius, style: .continuous)
                    .fill(.card)
                    .shadow(color: .black.opacity(scheme == .dark ? 0.3 : 0.12), radius: 1.5, y: 1)
                if let choice { fill.matchedGeometryEffect(id: "chosen", in: choice) } else { fill }
            }
        }
        .contentShape(Rectangle())
    }
}

/// The mark of an option: round when one can be chosen, square when
/// several can. Filled when it is the choice.
struct OptionMark: View {
    @Environment(\.sizes) private var sizes
    var mark: OptionList.Mark
    var selected: Bool

    var body: some View {
        let side = sizes.optionMark
        Group {
            switch mark {
            case .round:
                if selected {
                    Circle().strokeBorder(.action, lineWidth: 6.5)
                } else {
                    Circle().strokeBorder(TodayLook.ink.color.opacity(0.30), lineWidth: 2)
                }
            case .square:
                let shape = RoundedRectangle(cornerRadius: 7, style: .continuous)
                if selected {
                    shape.fill(.action)
                        .overlay {
                            Image(systemName: Symbol.tick.systemName)
                                .font(.system(size: sizes(12), weight: .bold))
                                .foregroundStyle(.onAction)
                        }
                } else {
                    shape.strokeBorder(TodayLook.ink.color.opacity(0.30), lineWidth: 2)
                }
            }
        }
        .frame(width: side, height: side)
        .padding(.top, 1)
        .accessibilityHidden(true)
    }
}

/// A line that opens its option list in place: an open task's "Flag",
/// "Project" and "When", and a page's filter (`FilterDoor`). Its chevron
/// points down, and up while it is open.
struct DoorView: View {
    @Environment(\.sizes) private var sizes
    var door: Door
    @Binding var open: Bool

    @Environment(\.colorScheme) private var scheme

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button {
                open.toggle()
            } label: {
                DoorHead(label: door.label, value: door.value, stripe: door.stripe, icon: door.icon, pills: door.pills, open: open)
            }
            .buttonStyle(.plain)
            .accessibilityValue(door.value)
            .accessibilityHint(open ? "Closes its options" : "Shows its options")
            if open {
                // One view that arrives (a transition on several views at once lays them out as its own).
                VStack(alignment: .leading, spacing: 0) {
                    OptionListView(door.options)
                        .padding(.bottom, door.notes.isEmpty ? 8 : 4)
                    ForEach(door.notes, id: \.self) { NoteText($0).padding(.bottom, 6) }
                }
                .transition(.unfold)
            }
        }
        .overlay(alignment: .top) { Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5) }
    }
}

/// The head of a line that opens in place on a card: what it is, what it
/// holds now, and the arrow of what opens in place, down while closed and
/// up while open. A door's, and that of any other line of a card that
/// opens to more than a list of options.
///
/// Its label stands over its value, and both start at the row's leading
/// edge: so the values of the lines of one card start on one edge whatever
/// each label says, and whether or not a swatch or a tile leads a value.
/// No column is kept for the label: its words are as long as they are. A
/// line that holds nothing yet says so as its value ("Nobody", "No day
/// yet"), and a line that is no choice (it opens to a text) is its words
/// alone, in the value's own type, so it reads as a thing to press and
/// not as a label over nothing.
struct DoorHead: View {
    @Environment(\.sizes) private var sizes
    var label: String
    var value = ""
    var stripe: Stripe?
    var icon: Icon?
    var pills: [Pill] = []
    var open: Bool

    var body: some View {
        HStack(alignment: .center, spacing: sizes.row.controlGap) {
            VStack(alignment: .leading, spacing: 2) {
                if value.isEmpty, pills.isEmpty {
                    Text(label).font(sizes.text.bodyStrong).foregroundStyle(.ink).multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                } else {
                    Text(label).font(sizes.text.sectionLabel).foregroundStyle(.inkSecond).multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                    HStack(alignment: .center, spacing: sizes(8)) {
                        if let stripe { FlagSwatch(stripe: stripe) }
                        if let icon { IconView(icon: icon, size: .chip) }
                        if !value.isEmpty {
                            Text(value).font(sizes.text.bodyStrong).foregroundStyle(.ink).multilineTextAlignment(.leading)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                        ForEach(pills, id: \.self) { PillView($0) }
                    }
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            RowChevron(turn: open ? .open : .closed)
        }
        .padding(.vertical, sizes(6))
        .frame(minHeight: sizes.target)
        .contentShape(Rectangle())
    }
}

/// A page's filter: the line that says what the page lists, which opens
/// its one list in place (`DoorView`). A choice takes effect at once: it is
/// seen filled, then the list closes over what it left.
struct FilterDoor: View {
    var door: Door
    /// What keeps the filter's list open or closed.
    var id: String

    @Environment(PaneViewState.self) private var state

    var body: some View {
        DoorView(door: door, open: state.open(id))
            .onChange(of: door.options.selected?.id) { _, _ in
                Task { @MainActor in
                    try? await Task.sleep(for: .milliseconds(450))
                    if state.isOpen(id) { state.toggle(id) }
                }
            }
    }
}

/// A note under a list or a card: one quiet sentence.
struct NoteText: View {
    @Environment(\.sizes) private var sizes
    var text: String

    init(_ text: String) { self.text = text }

    var body: some View {
        Text(text)
            .font(sizes.text.footnote)
            .foregroundStyle(.inkSecond)
            .frame(maxWidth: .infinity, alignment: .leading)
            .fixedSize(horizontal: false, vertical: true)
    }
}

/// A flag's three options, opened under a row by its flag icon button,
/// with the lines that go under them.
struct FlagOptionsView: View {
    var control: FlagControl

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            OptionListView(control.options)
            ForEach(control.notes, id: \.self) { NoteText($0).padding(.horizontal, 6) }
        }
    }
}

/// A message a choice needs, shown ready under its list in the
/// assistant's hue. Choosing never sends: Send is its own button.
struct ReadyMessageView: View {
    @Environment(\.sizes) private var sizes
    var message: ReadyMessage

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(message.heading).font(sizes.text.sectionLabel).foregroundStyle(.inkSecond)
            Text(message.text).font(sizes.text.bodyStrong).foregroundStyle(.ink)
                .fixedSize(horizontal: false, vertical: true)
            if let send = message.send { PaneButton(send).padding(.top, 2) }
            if let note = message.note { NoteText(note) }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.mossFill, in: RoundedRectangle(cornerRadius: 18, style: .continuous))
    }
}

/// The end of a save card: one line saying what was saved and when, and
/// the one wide button that says what it saves.
struct SaveRowView: View {
    @Environment(\.sizes) private var sizes
    var row: SaveRow

    var body: some View {
        VStack(alignment: .leading, spacing: sizes.gap) {
            if let saved = row.saved { SavedLine(saved) }
            if let button = row.button { PaneButton(button) }
        }
    }
}

/// What was done and when, after an action: a tick and one sentence.
struct SavedLine: View {
    @Environment(\.sizes) private var sizes
    var text: String

    init(_ text: String) { self.text = text }

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Image(systemName: Symbol.tick.systemName).font(sizes.font(.caption, weight: .bold)).foregroundStyle(.ink)
                .accessibilityHidden(true)
            Text(text).font(sizes.text.footnote.weight(.medium)).foregroundStyle(.inkSecond)
                .fixedSize(horizontal: false, vertical: true)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

import SubstrateScreens
import SubstrateSpeech
import SubstrateUI
import SwiftUI
import TodayCore

/// Settings, as one form, in the order a person reaches for it: the
/// connection first (the server, signing out, what the device keeps), then
/// how the assistant behaves and prepares, then what is this device's own,
/// and what the app is last.
public struct SettingsView: View {
    public init() {}

    public var body: some View {
        TodaySettingsScreen()
            .environment(Today.shell)
    }
}

/// The parts of Settings, in the order they are drawn. A new part is a
/// case here and a line in `TodaySettingsScreen.part(_:)`: nothing else
/// knows the order.
enum SettingsPart: CaseIterable {
    /// The link's standing, and the writes the server refused.
    case status
    /// The server and the repository, with Sign Out, and what was approved.
    case repository
    /// What the device keeps, and what waits to be sent.
    case storage
    /// The assistant's standing instructions.
    case moss
    /// The app's own rows: when the assistant prepares.
    case preparing
    /// How speech becomes text.
    case speech
    /// What is this device's alone, kept on it and no record: how large a
    /// Mac draws the day, and what a wide window draws beside it.
    case device
    case about

    /// The kit's sections a part draws; none for a part that is the app's own view.
    var sections: [SettingsSectionID] {
        switch self {
        case .status: [.status, .refused]
        case .repository: [.repository, .approvedAccess]
        case .storage: [.storage]
        case .about: [.about]
        case .moss, .preparing, .speech, .device: []
        }
    }
}

struct TodaySettingsScreen: View {
    @Environment(TodayShell.self) private var shell
    @Environment(\.checkForUpdates) private var checkForUpdates
    @Environment(\.openURL) private var openURL
    @State private var editing: MossSettings.Row?

    var body: some View {
        if let screen = shell.settingsScreen {
            let shell = shell
            TodaySettingsForm(
                screen: screen, moss: shell.presentation.app?.moss, briefs: shell.presentation.app?.briefs,
                words: shell.presentation.app?.words ?? ControlWords(),
                perform: { shell.perform($0, checkForUpdates: checkForUpdates, openURL: { openURL($0) }) }, send: { shell.send($0) },
                edit: { editing = $0 }
            ) {
                SpeechSettingsSections(store: SpeechSettingsStore(), keys: .app(), substrate: Today.speech.substrate)
            }
            .navigationTitle(screen.title)
            .sheet(item: $editing) { row in
                InstructionEditor(moss: shell.presentation.app?.moss ?? MossSettings(), row: row) { text in
                    shell.send(.rewriteInstruction(row.id, text: text))
                }
            }
        }
    }
}

/// Settings' form, from what it is handed: its parts, in `SettingsPart`'s
/// order, each drawn by `part(_:)`.
struct TodaySettingsForm<Speech: View>: View {
    var screen: SettingsPresentation
    var moss: MossSettings?
    /// What goes with a session's brief: two fields, under the rows about
    /// preparing the day.
    var briefs: BriefSettings?
    var words: ControlWords
    var perform: (SettingsCommand) -> Void
    var send: (TodayCommand) -> Void
    var edit: (MossSettings.Row) -> Void
    /// The instructions drawn open, for a gallery.
    var opened: Set<String> = []
    /// Where this device's own choices are kept: its defaults, but for a
    /// drawing, which has a store of its own.
    var device: UserDefaults = .standard
    /// How speech becomes text: the kit's sections, which keep a store of their own.
    @ViewBuilder var speech: () -> Speech

    var body: some View {
        Form {
            ForEach(SettingsPart.allCases, id: \.self) { part($0) }
        }
        .formStyle(.grouped)
    }

    @ViewBuilder private func part(_ part: SettingsPart) -> some View {
        switch part {
        case .status, .repository, .storage, .about:
            kit(screen.sections.filter { part.sections.contains($0.id) })
        case .preparing:
            // Every section the app adds of its own, as the kit's rows, with the fields about a session's brief
            // under the rows about preparing the day.
            ForEach(screen.sections.filter { if case .app = $0.id { true } else { false } }) { section in
                SettingsSectionView(section, send: perform) {
                    if section.id == .app(TodaySettings.prepareSection), let briefs {
                        ForEach(briefs.fields) { BriefFieldRow(field: $0, send: send) }
                    }
                }
            }
        case .moss:
            if let moss, !moss.rows.isEmpty || moss.empty != nil {
                MossSettingsSection(moss: moss, opened: opened, send: send, edit: edit)
            }
        case .speech:
            speech()
        case .device:
            #if os(macOS)
            TextSizeSection(words: words)
            #endif
            ArrangementSection(store: device)
        }
    }

    private func kit(_ sections: [SettingsSection]) -> some View {
        ForEach(sections) { SettingsSectionView($0, send: perform) }
    }
}

/// One field about a session's brief, as a row of Settings: its name, the
/// field, and one line that says what it is for. What is typed is the
/// row's until the field is left, or its one line is entered; it is then
/// written to the preference. Emptied, the preference holds nothing.
struct BriefFieldRow: View {
    var field: BriefSettings.Field
    var send: (TodayCommand) -> Void

    @State private var text: String
    @FocusState private var focused: Bool

    init(field: BriefSettings.Field, send: @escaping (TodayCommand) -> Void) {
        self.field = field
        self.send = send
        _text = State(initialValue: field.text)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(field.label)
            TextField(field.label, text: $text, prompt: Text(field.placeholder), axis: field.long ? .vertical : .horizontal)
                .labelsHidden()
                .lineLimit(field.long ? 3 ... 8 : 1 ... 1)
                .textFieldStyle(.roundedBorder)
                .focused($focused)
                .onSubmit(keep)
                #if os(iOS)
            .textInputAutocapitalization(field.long ? .sentences : .never)
            .keyboardType(field.long ? .default : .URL)
            .autocorrectionDisabled(!field.long)
                #endif
            Text(field.hint).font(.footnote).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(.vertical, 2)
        .onChange(of: focused) { _, now in
            if !now { keep() }
        }
        // The preference changed elsewhere: the field follows, unless it is being typed in.
        .onChange(of: field.text) { _, kept in
            if !focused { text = kept }
        }
        .onDisappear(perform: keep)
    }

    private func keep() {
        guard text.trimmingCharacters(in: .whitespacesAndNewlines) != field.text else { return }
        send(.setBrief(field.id, text))
    }
}

/// What a wide window draws beside the day (`Arrangement`): this device's
/// choice, taken at once, as the one control for a choice (a list of rows,
/// every one always there), under a heading of its own, with one quiet
/// line that says where it applies. On an iPhone, an iPad and a Mac alike:
/// each has a window wide enough for two columns at some size.
struct ArrangementSection: View {
    var words: ArrangementWords
    @AppStorage private var kept: String

    /// - Parameter store: where the choice is kept: the device's defaults,
    ///   but for a drawing.
    init(words: ArrangementWords = ArrangementWords(), store: UserDefaults = .standard) {
        self.words = words
        _kept = AppStorage(wrappedValue: Arrangement.standard.rawValue, Arrangement.key, store: store)
    }

    var body: some View {
        let kept = $kept
        let options = Arrangement.options(chosen: Arrangement(rawValue: kept.wrappedValue) ?? .standard, words: words)
        Section {
            list(options)
                // A tap sends the row's command, as in every option list: this one is kept here, on the device.
                .environment(
                    \.pane,
                    PaneActions(send: { command in
                        if let chosen = Arrangement.chosen(by: command) { kept.wrappedValue = chosen.rawValue }
                    })
                )
        } header: {
            Text(words.title)
        } footer: {
            Text(words.footer)
        }
    }

    /// The list as the section's one row, with no panel inside a panel. A
    /// Mac's form draws a box around every section, so the rows stand on
    /// that box as their bed, at the size the form's own type is set in.
    /// An iPhone's and an iPad's draws a cell, which is left out: the
    /// list's own bed stands on the form's ground.
    @ViewBuilder private func list(_ options: OptionList) -> some View {
        #if os(macOS)
        OptionListView(options, bedded: false).environment(\.sizes, PaneSizes(scale: Self.formScale))
        #else
        OptionListView(options).listRowInsets(EdgeInsets()).listRowBackground(Color.clear)
        #endif
    }

    #if os(macOS)
    /// A Mac form's body type over the pane's option type: 13 points over 15.
    private static let formScale: CGFloat = 13.0 / 15.0
    #endif
}

#if os(macOS)
/// How large the Mac draws the day (`TextSize`): this device's choice,
/// taken at once.
struct TextSizeSection: View {
    var words: ControlWords
    @AppStorage(TextSize.key) private var textSize = TextSize.standard.rawValue

    var body: some View {
        Section {
            Picker(words.textSize, selection: $textSize) {
                ForEach(TextSize.allCases) { size in Text(size.label(words)).tag(size.rawValue) }
            }
            .pickerStyle(.segmented)
        } footer: {
            Text(words.textSizeFooter)
        }
    }
}

/// The View menu's three text size items, with the keys a Mac app's are on.
public struct TextSizeCommands: Commands {
    @AppStorage(TextSize.key) private var textSize = TextSize.standard.rawValue
    private let words = ControlWords()

    public init() {}

    public var body: some Commands {
        CommandGroup(after: .toolbar) {
            let size = TextSize(rawValue: textSize) ?? .standard
            Button(words.textBigger) { if let bigger = size.bigger { textSize = bigger.rawValue } }
                .keyboardShortcut("+", modifiers: .command)
                .disabled(size.bigger == nil)
            Button(words.textSmaller) { if let smaller = size.smaller { textSize = smaller.rawValue } }
                .keyboardShortcut("-", modifiers: .command)
                .disabled(size.smaller == nil)
            Button(words.textActual) { textSize = TextSize.standard.rawValue }
                .keyboardShortcut("0", modifiers: .command)
                .disabled(size == .standard)
            Divider()
        }
    }
}
#endif

/// The assistant's standing instructions, one line each: the start of its
/// words, quieter where it is off. A line opens in place to all of its
/// words, with its switch, who wrote it and Edit under them, and ends with
/// the arrow of what opens in place, down while closed and up while open,
/// as every such line of the app does: the system's own disclosure points
/// right, which here says a page. A switch and a saved edit take effect at
/// once.
struct MossSettingsSection: View {
    var moss: MossSettings
    var send: (TodayCommand) -> Void
    var edit: (MossSettings.Row) -> Void
    /// The lines opened: the view's own, as what is open is everywhere.
    @State private var opened: Set<String> = []

    /// - Parameter opened: the lines drawn open, for a gallery.
    init(moss: MossSettings, opened: Set<String> = [], send: @escaping (TodayCommand) -> Void, edit: @escaping (MossSettings.Row) -> Void) {
        self.moss = moss
        self.send = send
        self.edit = edit
        _opened = State(initialValue: opened)
    }

    var body: some View {
        Section {
            if let empty = moss.empty { Text(empty).foregroundStyle(.secondary) }
            ForEach(moss.rows) { row in
                let isOpen = opened.contains(row.id)
                VStack(alignment: .leading, spacing: 10) {
                    Button {
                        withAnimation { if isOpen { opened.remove(row.id) } else { opened.insert(row.id) } }
                    } label: {
                        // The line is the instruction's own words: one line of them closed, all of them open, so
                        // nothing is said twice. One that is off says so on its line.
                        HStack(alignment: .firstTextBaseline, spacing: 8) {
                            Text(row.text)
                                .lineLimit(isOpen ? nil : 1)
                                .foregroundStyle(row.on ? Color.primary : Color.secondary)
                                .multilineTextAlignment(.leading)
                                .fixedSize(horizontal: false, vertical: isOpen)
                                .frame(maxWidth: .infinity, alignment: .leading)
                            if !row.on, !isOpen { Text(moss.off).font(.footnote).foregroundStyle(.secondary) }
                            RowChevron(turn: isOpen ? .open : .closed)
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityHint(isOpen ? "Closes" : "Opens in place")
                    if isOpen {
                        Toggle(moss.on, isOn: Binding(get: { row.on }, set: { send(.instruction(row.id, on: $0)) }))
                        HStack {
                            Text(row.source).font(.footnote).foregroundStyle(.secondary)
                            Spacer()
                            Button(moss.edit) { edit(row) }
                                .buttonStyle(.bordered)
                                .controlSize(.small)
                                .accessibilityLabel("\(moss.edit): \(row.text)")
                        }
                    }
                }
            }
        } header: {
            Text(moss.title)
        } footer: {
            if let footer = moss.footer { Text(footer) }
        }
    }
}

/// One instruction's text, edited: nothing is written until Save.
struct InstructionEditor: View {
    var moss: MossSettings
    var row: MossSettings.Row
    var save: (String) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var text: String

    init(moss: MossSettings, row: MossSettings.Row, save: @escaping (String) -> Void) {
        self.moss = moss
        self.row = row
        self.save = save
        _text = State(initialValue: row.text)
    }

    private var trimmed: String { text.trimmingCharacters(in: .whitespacesAndNewlines) }

    var body: some View {
        NavigationStack {
            Form {
                TextEditor(text: $text)
                    .frame(minHeight: 220)
                    .accessibilityLabel(moss.editTitle)
            }
            .formStyle(.grouped)
            .navigationTitle(moss.editTitle)
            #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            #endif
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button(moss.cancel) { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button(moss.save) {
                        save(trimmed)
                        dismiss()
                    }
                    .disabled(trimmed.isEmpty || trimmed == row.text)
                }
            }
        }
        #if os(macOS)
        .frame(minWidth: 460, minHeight: 320)
        #endif
    }
}

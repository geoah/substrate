import SubstrateScreens
import SubstrateSpeech
import SubstrateUI
import SwiftUI
import TodayCore

/// Settings, as one form, in the order a person reaches for it: the
/// connection first (the server and signing out), then what is this
/// device's own (how large a Mac draws the day, and what a wide window
/// draws beside it) and what the device keeps, then how the assistant
/// behaves and prepares, and what the app is last.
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
    /// What is this device's alone, kept on it and no record: how large a
    /// Mac draws the day, and what a wide window draws beside it. Near the
    /// top: it is what changes the screen the owner is looking at, and it
    /// stood under every instruction of the assistant's, screens down.
    case device
    /// What the device keeps, and what waits to be sent.
    case storage
    /// The assistant's standing instructions, behind one line.
    case moss
    /// The app's own rows: when the assistant prepares.
    case preparing
    /// How speech becomes text.
    case speech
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
                edit: { editing = $0 }, columns: false,
                rules: shell.presentation.app?.island.moss.rules ?? [],
                memories: shell.presentation.app?.island.moss.memories ?? [],
                playbooks: shell.presentation.app?.island.playbooks ?? []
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
    /// The assistant's instructions drawn open, for a gallery.
    var opened = false
    /// Whether the window can have two columns, as it is held or turned:
    /// only there is there anything to choose about what stands beside the
    /// day (`Arrangement.applies`). A Mac's window can always be made wide
    /// enough.
    var columns = true
    /// Where this device's own choices are kept: its defaults, but for a
    /// drawing, which has a store of its own.
    var device: UserDefaults = .standard
    /// Attention rules surfaced under Moss settings.
    var rules: [RulePresentation] = []
    /// Memories surfaced under Moss settings.
    var memories: [MemoryPresentation] = []
    /// Automation playbooks surfaced under Moss settings.
    var playbooks: [Playbook] = []
    /// How speech becomes text: the kit's sections, which keep a store of their own.
    @ViewBuilder var speech: () -> Speech

    init(
        screen: SettingsPresentation,
        moss: MossSettings? = nil,
        briefs: BriefSettings? = nil,
        words: ControlWords,
        perform: @escaping (SettingsCommand) -> Void,
        send: @escaping (TodayCommand) -> Void,
        edit: @escaping (MossSettings.Row) -> Void,
        opened: Bool = false,
        columns: Bool = true,
        device: UserDefaults = .standard,
        rules: [RulePresentation] = [],
        memories: [MemoryPresentation] = [],
        playbooks: [Playbook] = [],
        @ViewBuilder speech: @escaping () -> Speech
    ) {
        self.screen = screen
        self.moss = moss
        self.briefs = briefs
        self.words = words
        self.perform = perform
        self.send = send
        self.edit = edit
        self.opened = opened
        self.columns = columns
        self.device = device
        self.rules = rules
        self.memories = memories
        self.playbooks = playbooks
        self.speech = speech
    }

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
            if !playbooks.isEmpty {
                Section("Automations & Playbooks") {
                    ForEach(playbooks) { playbook in
                        Toggle(
                            isOn: Binding(
                                get: { playbook.enabled },
                                set: { enabled in send(.togglePlaybook(id: playbook.id, version: playbook.version, enabled: enabled)) }
                            )
                        ) {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(playbook.title)
                                Text("\(playbook.autonomy.label) · \(playbook.triggerKind.label)")
                                    .font(.caption)
                                    .foregroundStyle(.secondary)
                            }
                        }
                    }
                }
            }
            if let moss, !moss.rows.isEmpty || moss.empty != nil {
                MossSettingsSection(moss: moss, opened: opened, send: send, edit: edit)
            }
            if !rules.isEmpty {
                MossRulesSettingsSection(rules: rules, opened: opened, send: send)
            }
            if !memories.isEmpty {
                MossMemoriesSettingsSection(memories: memories, opened: opened, send: send)
            }
        case .speech:
            speech()
        case .device:
            #if os(macOS)
            TextSizeSection(words: words, store: device)
            #endif
            IslandPanelSettingsSection(store: device)
            if columns { ArrangementSection(store: device) }
        }
    }

    private func kit(_ sections: [SettingsSection]) -> some View {
        ForEach(sections) { section in
            if section.id == .refused {
                let discardIDs: [UUID] = section.rows.compactMap { row in
                    if case let .status(.action(.discard(id))) = row.id { id } else { nil }
                }
                SettingsSectionView(section, send: perform) {
                    if discardIDs.count > 1 {
                        Button("Discard All (\(discardIDs.count))", role: .destructive) {
                            for id in discardIDs {
                                perform(.perform(row: .status(.action(.discard(id)))))
                            }
                        }
                    }
                }
            } else {
                SettingsSectionView(section, send: perform)
            }
        }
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

/// A choice of one in a section of Settings' form: each option is a row of
/// the section, every one always there, with the round mark of a choice of
/// one, filled on the chosen row, and under each name what choosing it
/// means where the option says so: on every row, so what the other does is
/// read before it is chosen. The rows draw no bed and no fill of their own:
/// a panel inside the section's would be one more box to read. A tap does
/// what the row's command says, as in every option list.
struct ChoiceRows: View {
    var options: OptionList
    var choose: (OptionRow) -> Void

    var body: some View {
        ForEach(options.rows) { row in
            Button {
                choose(row)
            } label: {
                ChoiceRow(row: row, mark: options.mark)
            }
            .buttonStyle(.plain)
            .accessibilityAddTraits(row.selected ? .isSelected : [])
        }
        #if os(macOS)
        // At the size a Mac form's own type is set in.
        .environment(\.sizes, PaneSizes(scale: Self.formScale))
        #endif
    }

    #if os(macOS)
    /// A Mac form's body type over the pane's option type: 13 points over 15.
    private static let formScale: CGFloat = 13.0 / 15.0
    #endif
}

/// One option of such a choice (`ChoiceRows`).
struct ChoiceRow: View {
    @Environment(\.sizes) private var sizes
    var row: OptionRow
    var mark: OptionList.Mark

    var body: some View {
        HStack(alignment: .top, spacing: sizes.gap) {
            OptionMark(mark: mark, selected: row.selected)
            VStack(alignment: .leading, spacing: 2) {
                Text(row.name)
                    .font(row.selected ? sizes.text.optionChosen : sizes.text.option)
                    .foregroundStyle(.ink)
                    .multilineTextAlignment(.leading)
                if let line = row.line {
                    Text(line).font(sizes.text.footnote).foregroundStyle(.inkSecond)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .contentShape(Rectangle())
    }
}

/// What a wide window draws beside the day (`Arrangement`): this device's
/// choice, taken at once. It is a section of the form as the others are,
/// under its heading, with one quiet line that says where it applies: each
/// option is a row of the section, every one always there, with the round
/// mark of a choice of one, filled on the chosen row, and each says what
/// choosing it means (`ChoiceRows`). Drawn only where the window can have
/// two columns (`Arrangement.applies`): on a phone that never has them
/// there is nothing to choose.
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
        let options = Arrangement.options(chosen: Arrangement(rawValue: kept) ?? .standard, words: words)
        Section {
            // A tap does what the row's command says, as in every option list: this one is kept here, on the device.
            ChoiceRows(options: options) { row in
                if let chosen = Arrangement.chosen(by: row.command) { kept = chosen.rawValue }
            }
        } header: {
            Text(words.title)
        } footer: {
            Text(words.footer)
        }
    }
}

/// Controls whether opening an Island panel blurs and dims the rest of the window.
struct IslandPanelSettingsSection: View {
    @AppStorage private var blurBackdrop: Bool

    init(store: UserDefaults = .standard) {
        _blurBackdrop = AppStorage(wrappedValue: true, Island.blurBackdropKey, store: store)
    }

    var body: some View {
        Section {
            Toggle("Blur background behind open panels", isOn: $blurBackdrop)
        } header: {
            Text("Panels")
        } footer: {
            Text("Softly blurs and dims the rest of the window while a panel is open. Click outside or press Esc to close.")
        }
    }
}

extension EnvironmentValues {
    /// Whether the window Settings stands over can have two columns, held
    /// as it is or turned (`Arrangement.applies`): what whoever puts
    /// Settings up says. True where nobody says: a Mac, a drawing.
    @Entry var columnsApply = true
}

extension Arrangement {
    /// Whether a window can have two columns, held as it is or turned on
    /// its side: only there does the choice of what stands beside the day
    /// change anything. An iPad's does, and an iPhone Duo's while it is
    /// open; an iPhone's does not, on its side either.
    /// - Parameters:
    ///   - held: the room the window gives the day as it is held: its
    ///     width between the safe edges, and its whole height, which is
    ///     what the day's screen reads for its columns.
    ///   - turned: the same once it is turned: as wide as it is tall
    ///     between its safe edges now, and as high as it is wide.
    static func applies(held: CGSize, turned: CGSize, sizes: PaneSizes = PaneSizes()) -> Bool {
        NextColumns.fit(width: held.width, height: held.height, sizes: sizes) != .one
            || NextColumns.fit(width: turned.width, height: turned.height, sizes: sizes) != .one
    }
}

extension TextSize {
    /// The setting as the one control for a choice: a row for each size,
    /// every row always there, the chosen one filled.
    static func options(chosen: TextSize, words: ControlWords) -> OptionList {
        OptionList(.round, allCases.map { OptionRow(id: $0.rawValue, name: $0.label(words), selected: $0 == chosen, command: $0.command) })
    }

    /// What a tap on its row sends: a choice on one of the app's own rows
    /// of Settings, which the section that draws the list keeps on the
    /// device (`chosen(by:)`).
    var command: TodayCommand { .settings(.choose(row: .app(Self.key), option: rawValue)) }

    /// The size a command chooses; nil for every other command.
    static func chosen(by command: TodayCommand) -> TextSize? {
        guard case let .settings(.choose(row: .app(row), option: option)) = command, row == key else { return nil }
        return TextSize(rawValue: option)
    }
}

#if os(macOS)
/// How large the Mac draws the day (`TextSize`): this device's choice,
/// taken at once. A section of the form under its heading, its three sizes
/// as rows (`ChoiceRows`), every one always there and the chosen one
/// filled, as "Columns" is: a strip of segments was a second kind of
/// control for a choice.
struct TextSizeSection: View {
    var words: ControlWords
    @AppStorage private var textSize: String

    /// - Parameter store: where the choice is kept: the device's defaults,
    ///   but for a drawing.
    init(words: ControlWords, store: UserDefaults = .standard) {
        self.words = words
        _textSize = AppStorage(wrappedValue: TextSize.standard.rawValue, TextSize.key, store: store)
    }

    var body: some View {
        Section {
            ChoiceRows(options: TextSize.options(chosen: TextSize(rawValue: textSize) ?? .standard, words: words)) { row in
                if let chosen = TextSize.chosen(by: row.command) { textSize = chosen.rawValue }
            }
        } header: {
            Text(words.textSize)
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

/// The assistant's standing instructions, behind one line that says how
/// many there are ("Moss's instructions, 14") and opens in place to them,
/// with the arrow of what opens in place, down while closed and up while
/// open, as every such line of the app has: the system's own disclosure
/// points right, which here says a page. Fourteen instructions, even one
/// line each, were a screen and more between the top of Settings and
/// everything under them.
///
/// Opened, each instruction is all of its words, with its switch, who
/// wrote it and Edit under them: an opened thing shows everything it
/// holds, and there is no fold inside the fold. One that is off is drawn
/// quieter, and its switch says so. A switch and a saved edit take effect
/// at once.
struct MossSettingsSection: View {
    var moss: MossSettings
    var send: (TodayCommand) -> Void
    var edit: (MossSettings.Row) -> Void
    /// Whether the instructions are shown: the view's own, as what is open is everywhere.
    @State private var opened: Bool

    /// - Parameter opened: drawn open, for a gallery.
    init(moss: MossSettings, opened: Bool = false, send: @escaping (TodayCommand) -> Void, edit: @escaping (MossSettings.Row) -> Void) {
        self.moss = moss
        self.send = send
        self.edit = edit
        _opened = State(initialValue: opened)
    }

    var body: some View {
        Section {
            if let empty = moss.empty { Text(empty).foregroundStyle(.secondary) }
            if let line = moss.line {
                Button {
                    withAnimation { opened.toggle() }
                } label: {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Text(line).foregroundStyle(Color.primary).frame(maxWidth: .infinity, alignment: .leading)
                        RowChevron(turn: opened ? .open : .closed)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityHint(opened ? "Hides them" : "Shows them in place")
                if opened {
                    ForEach(moss.rows) { row in
                        VStack(alignment: .leading, spacing: 10) {
                            Text(row.text)
                                .foregroundStyle(row.on ? Color.primary : Color.secondary)
                                .multilineTextAlignment(.leading)
                                .fixedSize(horizontal: false, vertical: true)
                                .frame(maxWidth: .infinity, alignment: .leading)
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
            }
        } header: {
            Text(moss.title)
        } footer: {
            if let footer = moss.footer { Text(footer) }
        }
    }
}

/// Moss attention rules, folded behind a single toggle line inside Settings.
struct MossRulesSettingsSection: View {
    var rules: [RulePresentation]
    var send: (TodayCommand) -> Void
    @State private var opened: Bool

    init(rules: [RulePresentation], opened: Bool = false, send: @escaping (TodayCommand) -> Void) {
        self.rules = rules
        self.send = send
        _opened = State(initialValue: opened)
    }

    var body: some View {
        let activeCount = rules.count(where: \.enabled)
        let summary = "\(activeCount) of \(rules.count) active"
        Section {
            Button {
                withAnimation { opened.toggle() }
            } label: {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(summary).foregroundStyle(Color.primary).frame(maxWidth: .infinity, alignment: .leading)
                    RowChevron(turn: opened ? .open : .closed)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityHint(opened ? "Hides them" : "Shows them in place")
            if opened {
                ForEach(rules) { rule in
                    let meta = [rule.effect, rule.scope, rule.match].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
                    Toggle(isOn: Binding(get: { rule.enabled }, set: { _ in send(.toggleRule(rule.id)) })) {
                        VStack(alignment: .leading, spacing: 3) {
                            Text(rule.text)
                                .foregroundStyle(rule.enabled ? Color.primary : Color.secondary)
                                .multilineTextAlignment(.leading)
                                .fixedSize(horizontal: false, vertical: true)
                            if !meta.isEmpty {
                                Text(meta).font(.footnote).foregroundStyle(.secondary)
                            }
                        }
                    }
                }
            }
        } header: {
            Text("Attention rules")
        }
    }
}

/// Moss memories, folded behind a single line inside Settings so any item can be toggled on or off.
struct MossMemoriesSettingsSection: View {
    var memories: [MemoryPresentation]
    var send: (TodayCommand) -> Void
    @State private var opened: Bool

    init(memories: [MemoryPresentation], opened: Bool = false, send: @escaping (TodayCommand) -> Void) {
        self.memories = memories
        self.send = send
        _opened = State(initialValue: opened)
    }

    var body: some View {
        let activeCount = memories.count(where: \.active)
        let summary = "\(activeCount) of \(memories.count) remembered"
        Section {
            Button {
                withAnimation { opened.toggle() }
            } label: {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(summary).foregroundStyle(Color.primary).frame(maxWidth: .infinity, alignment: .leading)
                    RowChevron(turn: opened ? .open : .closed)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityHint(opened ? "Hides them" : "Shows them in place")
            if opened {
                ForEach(memories) { memory in
                    Toggle(isOn: Binding(get: { memory.active }, set: { _ in send(.toggleMemory(memory.id)) })) {
                        VStack(alignment: .leading, spacing: 3) {
                            Text(memory.text)
                                .foregroundStyle(memory.active ? Color.primary : Color.secondary)
                                .multilineTextAlignment(.leading)
                                .fixedSize(horizontal: false, vertical: true)
                            Text(memory.source).font(.footnote).foregroundStyle(.secondary)
                        }
                    }
                }
            }
        } header: {
            Text("Memory")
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

import SubstrateScreens
import SubstrateSpeech
import SubstrateUI
import SwiftUI
import TodayCore

/// Settings: how the assistant behaves (its standing instructions, each
/// with a switch and its text to edit), then the app's own rows, then the
/// kit's status, repository, storage and about, as one form.
public struct SettingsView: View {
    public init() {}

    public var body: some View {
        TodaySettingsScreen()
            .environment(Today.shell)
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
            Form {
                if let moss = shell.presentation.app?.moss, !moss.rows.isEmpty || moss.empty != nil {
                    MossSettingsSection(moss: moss, send: { shell.send($0) }, edit: { editing = $0 })
                }
                SpeechSettingsSections(store: SpeechSettingsStore(), keys: .app(), substrate: Today.speech.substrate)
                #if os(macOS)
                TextSizeSection(words: shell.presentation.app?.words ?? ControlWords())
                #endif
                ArrangementSection()
                ForEach(screen.sections) { section in
                    SettingsSectionView(section) { shell.perform($0, checkForUpdates: checkForUpdates, openURL: { openURL($0) }) }
                }
            }
            .formStyle(.grouped)
            .navigationTitle(screen.title)
            .sheet(item: $editing) { row in
                InstructionEditor(moss: shell.presentation.app?.moss ?? MossSettings(), row: row) { text in
                    shell.send(.rewriteInstruction(row.id, text: text))
                }
            }
        }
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

/// The assistant's standing instructions: each in full, with who wrote it,
/// a switch and Edit. A switch and a saved edit take effect at once.
struct MossSettingsSection: View {
    var moss: MossSettings
    var send: (TodayCommand) -> Void
    var edit: (MossSettings.Row) -> Void

    var body: some View {
        Section {
            if let empty = moss.empty { Text(empty).foregroundStyle(.secondary) }
            ForEach(moss.rows) { row in
                VStack(alignment: .leading, spacing: 6) {
                    Toggle(isOn: Binding(get: { row.on }, set: { send(.instruction(row.id, on: $0)) })) {
                        Text(row.text)
                            .foregroundStyle(row.on ? Color.primary : Color.secondary)
                            .multilineTextAlignment(.leading)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    HStack {
                        Text(row.source).font(.footnote).foregroundStyle(.secondary)
                        Spacer()
                        Button(moss.edit) { edit(row) }
                            .buttonStyle(.bordered)
                            .controlSize(.small)
                            .accessibilityLabel("\(moss.edit): \(row.text)")
                    }
                }
                .padding(.vertical, 2)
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

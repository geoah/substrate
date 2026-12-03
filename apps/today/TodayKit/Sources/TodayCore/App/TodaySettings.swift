import Foundation
import SubstrateCore
import SubstrateLocal
import SubstrateScreens

/// The app's part of Settings: how the assistant behaves (its standing
/// instructions), when it prepares, and what goes with a session's brief,
/// from the one `today/preference`.
public enum TodaySettings {
    /// The section about preparing the day, which the fields about a
    /// session's brief are drawn in.
    public static let prepareSection = "prepare"
    static let prepares = "assistantPrepares"
    static let prepareAt = "prepareAt"
    static let urgentWait = "urgentWait"

    /// Half past five to nine, by the half hour: when the morning is
    /// prepared. The function that prepares runs every half hour.
    static let hours = ["05:30", "06:00", "06:30", "07:00", "07:30", "08:00", "08:30", "09:00"]
    /// How long an urgent mark nobody checked waits, in seconds.
    static let waits: [(seconds: Int, label: String)] = [(60, "One minute"), (120, "Two minutes"), (300, "Five minutes"), (600, "Ten minutes")]

    /// The assistant's standing instructions, oldest first.
    static func moss(_ day: Day) -> MossSettings {
        guard day.discovery.present.contains(TodayKinds.instruction) else { return MossSettings() }
        let rows = day.instructions.map { instruction in
            MossSettings.Row(
                id: instruction.id, text: instruction.text, on: instruction.active,
                source: instruction.source == "owner" ? "Yours" : instruction.source == "agent" ? "Written by Moss" : "Came with a package")
        }
        return MossSettings(
            rows: rows, empty: rows.isEmpty ? "Moss has no standing instructions yet." : nil,
            footer: "Moss reads these at the start of everything it does, here and in every other app. One that is off is not read.")
    }

    /// The preference's rows, where the repository holds the kind.
    static func sections(_ day: Day) -> [SettingsSection] {
        guard day.discovery.present.contains(TodayKinds.preference) else { return [] }
        let preference = day.preference
        var rows = [SettingsRow(id: .app(prepares), label: "Moss prepares the day", control: .toggle(preference.assistantPrepares))]
        if preference.assistantPrepares {
            var hours = hours
            if !hours.contains(preference.prepareAt) { hours = (hours + [preference.prepareAt]).sorted() }
            rows.append(
                SettingsRow(
                    id: .app(prepareAt), label: "The morning is prepared at",
                    control: .choice(selected: preference.prepareAt, options: hours.map { SettingsOption(id: $0, label: $0) })))
        }
        let seconds = Int(preference.urgentWait)
        var waits = waits
        if !waits.contains(where: { $0.seconds == seconds }) { waits.append((seconds, "\(seconds) seconds")) }
        rows.append(
            SettingsRow(
                id: .app(urgentWait), label: "An urgent mark nobody checked waits",
                control: .choice(
                    selected: String(seconds), options: waits.sorted { $0.seconds < $1.seconds }.map { SettingsOption(id: String($0.seconds), label: $0.label) }
                )))
        return [
            SettingsSection(
                id: .app(prepareSection), title: "Preparing the day", rows: rows,
                footer: preference.assistantPrepares
                    ? "Each morning Moss writes its advice on your suggested tasks and what to know before the day's meetings, and suggests flags. It changes nothing you chose."
                    : "Moss prepares nothing: no advice on suggested tasks, nothing before meetings, and no check of an urgent mark.")
        ]
    }

    /// The two fields about a session's brief, where the repository holds
    /// the preference they are written to.
    static func briefs(_ day: Day) -> BriefSettings? {
        guard day.discovery.present.contains(TodayKinds.preference) else { return nil }
        return BriefSettings(
            recipe: BriefSettings.Field(
                id: .recipe, label: "Added to every brief", text: day.preference.recipe,
                placeholder: "Work in a new worktree. Open a pull request, and do not merge it.",
                hint: "Your own words, added under the brief of every agent session you start from Today.", long: true),
            sessionStart: BriefSettings.Field(
                id: .sessionStart, label: "Where a session starts", text: day.preference.sessionStart ?? "",
                placeholder: "https://agents.example.com/new?prompt={prompt}",
                hint: "The address that opens a new session at your agent host. It holds {prompt}, where the brief goes."))
    }

    /// What a field about a session's brief writes to the preference, or
    /// nil where it holds what the preference already does. Empty clears
    /// the property.
    static func change(_ setting: BriefSetting, _ text: String, in day: Day) -> JSONObject? {
        let words = text.trimmingCharacters(in: .whitespacesAndNewlines)
        let held =
            switch setting {
            case .recipe: day.preference.recipe
            case .sessionStart: day.preference.sessionStart ?? ""
            }
        guard words != held else { return nil }
        return [setting.rawValue: words.isEmpty ? .null : .string(words)]
    }

    /// The kit's storage section, with what waits to be sent said as what
    /// it is: how many changes, not how large the file that holds them is.
    static func storage(_ usage: [AreaUsage], waiting: Int) -> SettingsSection {
        var section = SettingsPresenter.storage(usage, budget: nil)
        let words = waiting == 0 ? "Nothing" : waiting == 1 ? "1 change" : "\(waiting) changes"
        for index in section.rows.indices where section.rows[index].id == .storage(.area(.outbox)) {
            section.rows[index].control = .value(words, verbatim: false)
        }
        return section
    }

    /// What a row's command writes to the preference, as its properties.
    static func change(_ command: SettingsCommand) -> JSONObject? {
        switch command {
        case let .toggle(.app(row), on) where row == prepares: [prepares: .bool(on)]
        case let .choose(.app(row), option) where row == prepareAt: [prepareAt: .string(option)]
        case let .choose(.app(row), option) where row == urgentWait: Int(option).map { [urgentWait: .string("PT\($0)S")] }
        default: nil
        }
    }
}

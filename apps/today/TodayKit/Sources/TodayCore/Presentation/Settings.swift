import Foundation

/// How the assistant behaves, as Settings draws it: its standing
/// instructions, oldest first as it reads them, behind one line that says
/// how many there are (`line`) and opens in place to them, each with all of
/// its words, its switch and its text to edit. They are the assistant's
/// everywhere it works, not this app's alone, and the footer says so.
public struct MossSettings: Codable, Equatable, Hashable, Sendable {
    public struct Row: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var text: String
        public var on: Bool
        /// Who wrote it: "Yours", "Came with a package", "Written by Moss".
        public var source: String

        public init(id: String, text: String, on: Bool, source: String) {
            self.id = id
            self.text = text
            self.on = on
            self.source = source
        }
    }

    public var title = "How Moss behaves"
    public var rows: [Row] = []
    /// Said in place of the rows where there are none.
    public var empty: String?
    public var footer: String?
    /// The words of the editor: its title, and its two buttons.
    public var editTitle = "Edit instruction"
    public var edit = "Edit"
    /// The switch of an opened instruction, and the word on the line of
    /// one that is off.
    public var on = "Moss reads it"
    public var off = "Off"
    public var save = "Save"
    public var cancel = "Cancel"

    public init(rows: [Row] = [], empty: String? = nil, footer: String? = nil) {
        self.rows = rows
        self.empty = empty
        self.footer = footer
    }

    /// The one line the instructions stand behind, which says what they
    /// are and then how many, as every line that stands for items does:
    /// "Moss's instructions, 14". Nil where there is none to open to.
    public var line: String? { rows.isEmpty ? nil : Words.counted("Moss's instructions", rows.count) }
}

/// Which of the two fields about a session's brief: both are properties of
/// the one `today/preference`, under these names.
public enum BriefSetting: String, Codable, Hashable, Sendable, CaseIterable {
    /// What the owner adds to every brief.
    case recipe
    /// The address that opens a new session at the owner's agent host.
    case sessionStart
}

/// Settings, "Preparing the day": what the owner adds to every brief for
/// an agent session, and where a session starts. Each is a field with its
/// label over it and one line under it that says what it is for. What is
/// typed is the view's until the field is left; it is then sent with
/// `setBrief(_:_:)` and written to the preference.
public struct BriefSettings: Codable, Equatable, Hashable, Sendable {
    public struct Field: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: BriefSetting
        /// "Added to every brief", "Where a session starts".
        public var label: String
        /// What the preference holds; empty for nothing.
        public var text: String
        public var placeholder: String
        /// What it is for, and for the address that it holds `{prompt}`.
        public var hint: String
        /// The field runs to several lines.
        public var long: Bool

        public init(id: BriefSetting, label: String, text: String, placeholder: String, hint: String, long: Bool = false) {
            self.id = id
            self.label = label
            self.text = text
            self.placeholder = placeholder
            self.hint = hint
            self.long = long
        }
    }

    public var recipe: Field
    public var sessionStart: Field

    public init(recipe: Field, sessionStart: Field) {
        self.recipe = recipe
        self.sessionStart = sessionStart
    }

    /// The two, in the order drawn.
    public var fields: [Field] { [recipe, sessionStart] }
}

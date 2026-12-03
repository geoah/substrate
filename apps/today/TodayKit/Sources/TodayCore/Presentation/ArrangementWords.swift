import Foundation

/// The words of the setting that chooses what a wide window draws beside the
/// day: its heading, its two options, each with the line that says what
/// choosing it means, and the one line under them. The choice itself is the
/// device's own and no record's (the views' `Arrangement`), so only its
/// words are here.
public struct ArrangementWords: Codable, Equatable, Hashable, Sendable {
    /// The heading over the two options.
    public var title = "Columns"
    /// Next with what stands above it and Updates, the page of what is
    /// selected, and Today: the parts as the day itself names them.
    public var next = "Next, a page, Today"
    public var nextLine =
        "The page of the row selected in Next stands beside it, and Today has a column of its own where there is room for three. The conversation opens over the last column."
    /// The day whole, a page or the projects, and the conversation with the
    /// assistant.
    public var day = "The day, a page, the conversation"
    public var dayLine = "The conversation has a column of its own, and a page stands between it and the day where there is room for three."
    /// Said under the options: where the choice shows at all.
    public var footer = "This applies where the window is wide enough for two columns."

    public init() {}
}

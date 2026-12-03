import Foundation

// The fixed words of the screens: the label over each part of a card or a
// page, and the name of each control that is drawn as an icon alone. They
// are presentation, as every other word is, so a view spells none.

/// The labels over the parts of the wrap.
public struct WrapLabels: Codable, Equatable, Hashable, Sendable {
    public var done = "Done today"
    public var moved = "Moved earlier today"
    public var carry = "Carries over: where does each go?"
    public var dismissed = "Won't do"
    public var tomorrow = "Tomorrow"

    public init() {}
}

/// The labels over the parts of a meeting in full.
public struct MeetingLabels: Codable, Equatable, Hashable, Sendable {
    public var raise = "To raise"
    public var invite = "From the invitation"

    public init() {}
}

/// The labels over the parts of a project's and a person's page.
public struct PageLabels: Codable, Equatable, Hashable, Sendable {
    public var projects = "Projects inside"
    public var tasks = "Tasks"
    public var done = "Done"
    public var notToday = "Not today"
    public var suggested = "Suggested"
    public var meetings = "Meetings today"
    public var timeline = "Timeline"
    /// Over a task's steps, on its page and in its card.
    public var steps = "Steps"

    public init() {}
}

/// What each icon button is called: said to a screen reader, and shown
/// where a pointer rests on it.
public struct ControlWords: Codable, Equatable, Hashable, Sendable {
    public var back = "Back"
    public var close = "Close"
    /// The button that empties a search field.
    public var clear = "Clear"
    public var send = "Send"
    public var add = "Add"
    public var dictate = "Dictate"
    /// The microphone while it listens: a tap ends the listening.
    public var doneListening = "Done listening"
    /// The field while the microphone listens and nothing is heard yet.
    public var listening = "Listening…"
    /// How the microphone is held, for VoiceOver.
    public var holdToTalk = "Hold to talk, and let go to stop"
    /// The door to the day's conversation with the assistant.
    public var chat = "Today's conversation"
    /// The button before a box's field, which opens the thing's conversation.
    public var conversation = "Open the conversation"
    public var settings = "Settings"
    /// How large a Mac draws the pane, chosen in Settings and from the View
    /// menu: the setting's name, each size's, and the menu's three items.
    public var textSize = "Text size"
    public var textSizeLargest = "Largest"
    public var textSizeLarger = "Larger"
    public var textSizeDefault = "Default"
    public var textSizeSmaller = "Smaller"
    public var textSizeSmallest = "Smallest"
    public var textSizeFooter =
        "Default is the size an iPhone draws the day at. Smaller sizes fit more of it in the window, and leave room for the conversation beside it."
    public var textBigger = "Make Text Bigger"
    public var textSmaller = "Make Text Smaller"
    public var textActual = "Actual Size"

    public init() {}
}

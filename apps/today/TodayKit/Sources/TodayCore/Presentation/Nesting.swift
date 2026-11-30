import Foundation

// A record drawn under another of its kind: a project inside a project, a
// step of a task. A list of them is flat, in the order drawn, and each
// says what it is drawn under, so a view hides what sits under a folded
// one and indents each by its depth.

/// What a record holds of its own kind, drawn under it and folded away on
/// a tap. Unfolded is how it starts; the device keeps each fold by `key`,
/// the same wherever the record is drawn, across launches. Being folded or
/// not is the view's to keep, as being open is.
public struct Disclosure: Codable, Equatable, Hashable, Sendable {
    /// What a fold is kept under: "task:<id>", "project:<id>".
    public var key: String
    /// How many it holds, said beside the control whether folded or not:
    /// "2 of 5 steps", "Two projects inside".
    public var count: String
    /// The control's name while what it holds is folded away: "Show steps".
    public var show: String
    /// Its name while they are shown: "Hide steps".
    public var hide: String
    /// How many it holds where the control stands at the end of a line,
    /// beside its chevron: "2". Nil where it stands in a line of words,
    /// which says `count`.
    public var short: String?

    public init(key: String, count: String, show: String, hide: String, short: String? = nil) {
        self.key = key
        self.count = count
        self.show = show
        self.hide = hide
        self.short = short
    }
}

/// Where a record stands in a list drawn as a tree.
public struct Nesting: Codable, Equatable, Hashable, Sendable {
    /// The keys of the disclosures it is drawn under, the outermost first:
    /// it is drawn while none of them is folded.
    public var under: [String]
    /// What it holds; nil where it holds nothing.
    public var disclosure: Disclosure?

    public init(under: [String] = [], disclosure: Disclosure? = nil) {
        self.under = under
        self.disclosure = disclosure
    }

    public static let none = Nesting()

    /// How deep the indent goes: deeper records keep this one's, so a deep
    /// tree still fits a phone 320 points wide.
    public static let deepest = 3

    /// How far under the list's own records it stands.
    public var depth: Int { under.count }

    /// How many steps in it is drawn.
    public var indent: Int { min(depth, Nesting.deepest) }

    /// Whether it is drawn while `folded` are folded.
    public func shown(folded: Set<String>) -> Bool { !under.contains(where: folded.contains) }
}

/// A task's steps where the task is drawn: how many are done, and the
/// steps themselves, which unfold in place under it, each with its tick.
public struct Steps: Codable, Equatable, Hashable, Sendable {
    /// The fold, whose `count` says "2 of 5 steps".
    public var disclosure: Disclosure
    /// Every step under the task, each followed by its own, in order.
    public var items: [Step]

    public init(disclosure: Disclosure, items: [Step]) {
        self.disclosure = disclosure
        self.items = items
    }
}

/// One step of a task, as a line under it: its tick, its title, a line,
/// and its own steps' count where it has some. A tap on its words opens
/// its page.
public struct Step: Codable, Equatable, Hashable, Sendable, Identifiable {
    /// The step's task id.
    public var id: String
    public var title: String
    /// "Due today.", "Done at 11:52."
    public var line: String?
    public var done: Bool
    /// Open, it finishes the step, with the countdown every tick has; filled,
    /// on a step that is done, it takes that back.
    public var tick: ButtonPresentation
    public var nesting: Nesting
    public var opens: TodayRoute

    public init(id: String, title: String, line: String? = nil, done: Bool, tick: ButtonPresentation, nesting: Nesting) {
        self.id = id
        self.title = title
        self.line = line
        self.done = done
        self.tick = tick
        self.nesting = nesting
        opens = .task(id)
    }
}

/// The field on a task's page that adds a step to it. What is typed is
/// the view's until it is sent with `TodayCommand.addStep`.
public struct StepField: Codable, Equatable, Hashable, Sendable {
    /// The task the step is added to.
    public var task: String
    /// "Add a step".
    public var placeholder: String
    /// "Add", the button that sends it.
    public var add: String

    public init(task: String, placeholder: String = "Add a step", add: String = "Add") {
        self.task = task
        self.placeholder = placeholder
        self.add = add
    }

    /// What the field sends: nil for words that are only space.
    public func command(_ typed: String) -> TodayCommand? {
        let name = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        return name.isEmpty ? nil : .addStep(task: task, name: name)
    }
}

public extension Array where Element == Step {
    /// The steps drawn while `folded` are folded.
    func shown(folded: Set<String>) -> [Step] { filter { $0.nesting.shown(folded: folded) } }
}

public extension Array where Element == ProjectLine {
    /// The projects drawn while `folded` are folded.
    func shown(folded: Set<String>) -> [ProjectLine] { filter { $0.nesting.shown(folded: folded) } }
}

public extension Array where Element == TaskLine {
    /// The tasks drawn while `folded` are folded.
    func shown(folded: Set<String>) -> [TaskLine] { filter { $0.nesting.shown(folded: folded) } }
}

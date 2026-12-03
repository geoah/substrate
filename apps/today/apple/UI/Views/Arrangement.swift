import SubstrateScreens
import SwiftUI
import TodayCore

/// What a window with room for two columns or more draws beside the day
/// (proposal 111, "Width"): the device's own choice, made in Settings and
/// kept in its defaults, in no record. A window too narrow for two columns
/// draws the day alone whichever is chosen.
public enum Arrangement: String, CaseIterable, Identifiable, Sendable {
    /// Next, a page, Today (`NextColumns`; Settings calls it "Next, a
    /// page, the clock"). With two columns the day stands whole and the
    /// page column beside it; with three, Next with what stands above it
    /// and below it, the page column, and Today. A row of Next is
    /// selected, not opened in place, and its page stands in the page
    /// column. The conversation is no column: one that is asked for opens
    /// as a card over the last column.
    case next
    /// The day, a page, the conversation (`DayColumns`): the conversation
    /// has a column of its own beside the day, and a page or the projects
    /// stand between them where there is room for three. A row opens in
    /// place, as on a phone.
    case day

    public var id: String { rawValue }

    /// The defaults key the choice is kept under.
    public static let key = "TodayArrangement"

    /// What a device that never chose draws.
    public static let standard = Arrangement.next

    /// The arrangement kept in `store`. A value this build does not know
    /// (a later build's) reads as none kept.
    public static func kept(in store: UserDefaults = .standard) -> Arrangement {
        store.string(forKey: key).flatMap(Arrangement.init(rawValue:)) ?? standard
    }

    public func name(_ words: ArrangementWords) -> String {
        switch self {
        case .next: words.next
        case .day: words.day
        }
    }

    /// What choosing it means, said on the chosen row.
    public func line(_ words: ArrangementWords) -> String {
        switch self {
        case .next: words.nextLine
        case .day: words.dayLine
        }
    }

    /// The setting as the one control for a choice: a row for each
    /// arrangement, every row always there, the chosen one filled.
    static func options(chosen: Arrangement, words: ArrangementWords) -> OptionList {
        OptionList(
            .round,
            allCases.map { arrangement in
                OptionRow(
                    id: arrangement.rawValue, name: arrangement.name(words), line: arrangement.line(words), selected: arrangement == chosen,
                    command: arrangement.command)
            })
    }

    /// What a tap on its row sends: a choice on one of the app's own rows
    /// of Settings. The screen that draws the list keeps it on the device
    /// (`chosen(by:)`); the root, sent it, would find no preference of that
    /// name and write nothing.
    var command: TodayCommand { .settings(.choose(row: .app(Self.key), option: rawValue)) }

    /// The arrangement a command chooses; nil for every other command.
    static func chosen(by command: TodayCommand) -> Arrangement? {
        guard case let .settings(.choose(row: .app(row), option: option)) = command, row == key else { return nil }
        return Arrangement(rawValue: option)
    }
}

/// The columns of the arrangement that leads with Next (`Arrangement.next`),
/// from the room the window has. They appear at the widths the other
/// arrangement's do (`DayColumns`), so a folding phone held open keeps its
/// two, and a window too low for a column of its own to be worth reading
/// (an iPhone on its side) has the day and the page from 900 points, and
/// never three.
enum NextColumns: Equatable, Sendable {
    /// The day alone. A row opens in place, a page covers the day, and a
    /// conversation stands over it as a sheet.
    case one
    /// The day as one view, as one column has it, and the page column.
    case two
    /// Next with what stands above it and below it, the page column, and
    /// Today. Each scrolls by itself.
    case three

    /// - Parameters:
    ///   - height: the window's whole height, with what the keyboard covers.
    ///   - sizes: the sizes the pane is drawn at: each width is the pane's
    ///     at that scale, as `DayColumns.fit` has it.
    static func fit(width: CGFloat, height: CGFloat, sizes: PaneSizes) -> NextColumns {
        // The other arrangement's own rule, asked as where there is a conversation to show: this one needs none
        // to have its columns.
        switch DayColumns.fit(width: width, height: height, chat: true, sizes: sizes) {
        case .one: .one
        case .beside, .chat: .two
        case .all: .three
        }
    }

    /// How the columns share a window.
    struct Widths: Equatable, Sendable {
        /// The first column's: the day, or Next with what stands above it.
        var first: CGFloat
        /// The page column's; none where the day has the window to itself.
        var page: CGFloat = 0
        /// Today's; none but in three columns.
        var today: CGFloat = 0

        var total: CGFloat { first + page + today }
        /// The last column's, which a conversation that was asked for stands over.
        var last: CGFloat { today > 0 ? today : page }
    }

    /// The width of each column in a window `width` wide. Beside the day
    /// the page has what the conversation has in the other arrangement, a
    /// little under half. Of three, Today has a little over a quarter,
    /// and Next and the page share the rest evenly. No column is narrower
    /// than a small iPhone nor wider than is read with ease: in a window
    /// wider than the three at their widest, they stand in its middle.
    func widths(in width: CGFloat, sizes: PaneSizes) -> Widths {
        switch self {
        case .one:
            return Widths(first: width)
        case .two:
            let page = DayColumns.chat.chatWidth(in: width, sizes: sizes)
            return Widths(first: width - page, page: page)
        case .three:
            let today = min(max(width * 0.27, sizes(320)), sizes(460))
            let rest = width - today
            let page = min(max(rest * 0.5, sizes(340)), sizes(640))
            return Widths(first: min(rest - page, sizes(640)), page: page, today: today)
        }
    }
}

extension EnvironmentValues {
    /// The arrangement the day's screen draws a wide window in. Its own
    /// value is what a drawing that names none gets: the day, a page and
    /// the conversation, as every drawing was before there was a choice,
    /// so each still draws what its name says. The app's root gives the
    /// device's (`followingArrangement`), which starts at
    /// `Arrangement.standard`.
    @Entry var arrangement = Arrangement.day
}

extension View {
    /// Draws the day's screen in the arrangement kept in `store`
    /// (`Arrangement`), and again when Settings changes it.
    func followingArrangement(in store: UserDefaults = .standard) -> some View {
        modifier(FollowsArrangement(store: store))
    }
}

private struct FollowsArrangement: ViewModifier {
    @AppStorage private var kept: String

    init(store: UserDefaults) {
        _kept = AppStorage(wrappedValue: Arrangement.standard.rawValue, Arrangement.key, store: store)
    }

    func body(content: Content) -> some View {
        content.environment(\.arrangement, Arrangement(rawValue: kept) ?? .standard)
    }
}

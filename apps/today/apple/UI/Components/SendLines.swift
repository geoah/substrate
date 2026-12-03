import SubstrateUI
import SwiftUI
import TodayCore

// A send follows the owner inside the app (proposal 111, "Answer"). The
// replies on their way, and the ones that did not go, are said in one
// place at the bottom of the window whenever their own card is not on the
// screen saying it: a tap on another row, a page opened, a sheet, none of
// them leaves a send counting with no Stop in view. Every word is the
// core's (`SendLine`). Here is when a line is drawn, and how.

extension EnvironmentValues {
    /// The view stands under something that covers it, and is kept alive
    /// there: the day under a page on one column, a column under a
    /// conversation's card, the window under a sheet. What it holds is in
    /// the hierarchy and is not on the screen: a reply's card there shows
    /// its send to nobody.
    @Entry var covered = false
    /// What a page fixes at its bottom over its own field or Save, where
    /// the page is what the window's first column shows: the replies on
    /// their way (`SendLinesView`). Nil on every other page.
    @Entry var overField: AnyView?
    /// The window's whole height, which the ground spans from its top:
    /// what stands on the ground over what scrolls draws the ground as it
    /// lies at that very place (`GroundUnder`). Nil outside the day's
    /// screen.
    @Entry var windowHeight: CGFloat?
}

/// Where a reply's card stands in the day's screen. A card shows its send
/// only while its place is on the screen (`ScreenPlaces`). The screen knows
/// which page it draws and which rows are open the moment a tap changes
/// them; the view of a page that is replaced is told so only once it has
/// finished leaving, most of a second later and on some systems not at
/// all, and for that long its send had no Stop anywhere (found on a
/// simulator on 3 December: a reply sent from the page column, another
/// row of Next tapped, and the reply went out at zero with nothing said).
enum CardPlace: Hashable, Sendable {
    /// In the day's own column, in a row the day draws in full.
    case day
    /// In a row of the day opened in place, by the row's id as the day
    /// names it ("row:task:t-vendor").
    case row(String)
    /// On a page, by its route.
    case page(TodayRoute)
}

/// What of the day's screen is drawn now, where a reply's card may stand:
/// worked out from what the screen keeps, in the same drawing as a tap
/// changes it.
struct ScreenPlaces: Equatable, Sendable {
    /// The day's own column is drawn, with no page over it.
    var day = true
    /// The pages drawn, by their routes.
    var pages: Set<TodayRoute> = []
    /// The rows behind the line that says Next holds more, as the day
    /// names them ("row:task:t-vendor"): they are drawn only while that
    /// line is open (`PanePlace.moreID`), whatever is kept open of them.
    var behind: Set<String> = []

    /// Whether a card's place is on the screen.
    /// - Parameter open: what is opened in place (`PaneViewState.inPlace`):
    ///   the rows, and the line that says Next holds more.
    func holds(_ place: CardPlace, open: Set<String>) -> Bool {
        switch place {
        case .day: day
        case let .row(id): day && open.contains(id) && (!behind.contains(id) || open.contains(PanePlace.moreID))
        case let .page(route): pages.contains(route)
        }
    }

    /// The places of a screen.
    /// - Parameters:
    ///   - one: the window has one column for the day and a page, so a
    ///     page that is open covers the day.
    ///   - entries: the rows of Next that have a page
    ///     (`PageColumn.entries`), which the page column draws from where
    ///     the arrangement leads with Next.
    ///   - behind: the rows behind the line that says Next holds more
    ///     (`PanePresentation.behindTheLine`).
    static func of(
        _ arrangement: Arrangement, one: Bool, path: [TodayRoute], selected: String?, entries: [PageColumn.Entry], behind: Set<String> = []
    ) -> ScreenPlaces {
        let opened = path.last
        if one { return ScreenPlaces(day: opened == nil, pages: Set([opened].compactMap { $0 }), behind: behind) }
        // A column each. Where the day leads with Next, the page column holds the page that was opened, else the
        // selected row's, else the first row's; in the other arrangement, the page that was opened.
        let beside = arrangement == .next ? PageColumn.of(path: path, selected: selected, entries: entries).route : opened
        return ScreenPlaces(day: true, pages: Set([beside].compactMap { $0 }), behind: behind)
    }
}

extension EnvironmentValues {
    /// Where a reply's card stands, as whoever draws it says: the page
    /// it is on, the row it is opened in. Nil where nothing says, and the
    /// card then counts for as long as its own view does.
    @Entry var cardPlace: CardPlace?
}

/// Says that what a view holds is covered, or already was by what the
/// view stands in.
private struct Covers: ViewModifier {
    var covered: Bool
    @Environment(\.covered) private var already

    func body(content: Content) -> some View { content.environment(\.covered, already || covered) }
}

/// Tells the screen while the part of a reply's card that shows its send
/// is on the screen, true to the eye: inside its scroll view's visible
/// bounds, which end at a bar, a field or a keyboard fixed over the scroll
/// view; in the hierarchy; and under nothing that covers it. The screen
/// draws the reply's line only while no card says so (`PaneViewState.lines`).
///
/// The system says where the part is a moment after it appears. For that
/// moment the card goes by what the owner sees:
/// - with no line of the send on the screen (a screen first drawn with
///   the card on it), the card is taken to show its send, so the line is
///   never drawn beside its own card, a second Stop, and comes a moment
///   later where the card turns out to be out of view;
/// - where the send's line has stood there (`PaneViewState.lineStood`),
///   the line stays until the card is found in view, so a card that
///   appears below the fold does not make the line leave and come back.
private struct ShowsSend: ViewModifier {
    var task: String
    /// Why the reply's last send did not go, where the part says so.
    var notice: String?

    @Environment(PaneViewState.self) private var state: PaneViewState?
    @Environment(\.covered) private var covered
    /// Where this card stands: it shows its send only while that is on
    /// the screen (`CardPlace`).
    @Environment(\.cardPlace) private var place
    /// This card, among the ones that may show the same reply.
    @State private var card = UUID()
    /// Whether the part is inside what its scroll view shows, as the
    /// system last said; nil before it has said.
    @State private var inView: Bool?
    /// The send's line stood on the screen as this card appeared.
    @State private var late = false

    /// How much of the part must be in view: nearly all of it, so its
    /// Stop is, whichever edge cuts it.
    static let threshold = 0.9
    /// How long a card is taken to show its send while the system has not
    /// said where it is. It says so at once; were it ever not to, the
    /// send has its line after this moment, and is never left without one.
    static let patience: Duration = .seconds(1)

    func body(content: Content) -> some View {
        content
            .onScrollVisibilityChange(threshold: Self.threshold) { inView = $0 }
            .onAppear {
                let stood = state?.lineStood(for: task) ?? false
                late = stood
                tell(inView, late: stood, covered, notice, moving: false)
            }
            .task(id: inView == nil) {
                guard inView == nil else { return }
                try? await Task.sleep(for: Self.patience)
                if !Task.isCancelled, inView == nil { inView = false }
            }
            // What the system says first is where the card stands as it appears, with nothing to move from; from
            // then on it is a change the owner made, and is seen to happen.
            .onChange(of: inView) { was, now in tell(now, late: late, covered, notice, moving: was != nil) }
            .onChange(of: covered) { _, covered in tell(inView, late: late, covered, notice, moving: true) }
            .onChange(of: notice) { _, notice in tell(inView, late: late, covered, notice, moving: true) }
            .onDisappear { state?.shows(send: task, on: card, false) }
    }

    /// - Parameters:
    ///   - inView: what the system said, or nil where it has not yet.
    ///   - late: the send's line stood on the screen as the card appeared.
    private func tell(_ inView: Bool?, late: Bool, _ covered: Bool, _ notice: String?, moving: Bool) {
        state?.shows(
            send: task, on: card, in: place, (inView ?? !late) && !covered, seen: inView == true && !covered, notice: notice, moving: moving)
    }
}

extension View {
    /// What this view holds is covered where `covered` says so, and where
    /// what it stands in already is (`EnvironmentValues.covered`).
    func covered(_ covered: Bool) -> some View { modifier(Covers(covered: covered)) }

    /// Names the part of a reply's card that shows its send, so the
    /// screen knows while it is on the screen (`ShowsSend`).
    func showsSend(of task: String, notice: String?) -> some View { modifier(ShowsSend(task: task, notice: notice)) }
}

/// The replies on their way that no card on the screen shows, and the
/// ones that did not go and the owner has not had yet: one line each on
/// one surface, in the order their sends began, over the field at the
/// bottom of the window as the assistant's answer is. While a send counts
/// its line is where it goes and the reply's own ten seconds with their
/// Stop; then that it is being sent; and where it did not go, why, with
/// the way to the reply and a way to put the line away.
struct SendLinesView: View {
    @Environment(\.sizes) private var sizes
    var lines: [SendLine]
    /// The lines stand in a bar of their own, which is their surface: on
    /// a sheet (`SendLinesOver`). False gives them the surface the day's
    /// field has, over the day's ground.
    var bar = false
    /// A line that joins the others, or leaves them, is seen to. False
    /// while the screen is first drawn, where each stands at once.
    var moves = true

    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let stack = VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(lines.enumerated()), id: \.element.id) { index, line in
                SendLineView(line: line, stands: !bar)
                    .padding(.vertical, 10)
                    .overlay(alignment: .top) {
                        if index > 0 { Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5) }
                    }
                    .transition(moves ? .unfold : .identity)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 4)
        .frame(maxWidth: .infinity, alignment: .leading)
        if bar {
            stack.padding(.horizontal, sizes.side - 2)
        } else {
            stack
                .glass(in: RoundedRectangle(cornerRadius: sizes.listRadius, style: .continuous), dense: true)
                .padding(.horizontal, sizes.side - 2)
                .padding(.bottom, 8)
        }
    }
}

/// The ground as it lies under the lines, drawn behind them over what
/// scrolls there: the window's own gradient at the very place, whole from
/// the lines' top edge down to the window's and fading in over the little
/// room above them. What scrolls under the lines is not seen through
/// their surface, and no band is seen where nothing is scrolled. A fill
/// of the ground's bottom colour is right under a field, at the window's
/// very bottom (`EdgeFade`); behind lines that reach a third of the way
/// up a column it shows as a block with sides, as it would at a column's
/// top (`GroundCover`).
private struct GroundUnder: ViewModifier {
    @Environment(\.ground) private var ground
    @Environment(\.colorScheme) private var scheme
    @Environment(\.windowHeight) private var window

    func body(content: Content) -> some View {
        content.background {
            if let window {
                GeometryReader { proxy in
                    LinearGradient(stops: ground.stops(scheme), startPoint: .top, endPoint: .bottom)
                        .frame(height: window)
                        // The ground starts at the window's top, wherever the lines stand.
                        .offset(y: -proxy.frame(in: .global).minY)
                        .frame(height: proxy.size.height, alignment: .top)
                        .mask {
                            VStack(spacing: 0) {
                                LinearGradient(colors: [.clear, .black], startPoint: .top, endPoint: .bottom).frame(height: EdgeFade.reach)
                                Color.black
                            }
                        }
                }
                .padding(.top, -EdgeFade.reach)
                .ignoresSafeArea(edges: .bottom)
                .allowsHitTesting(false)
                .accessibilityHidden(true)
            }
        }
    }
}

extension View {
    /// Stands on the ground itself, over what scrolls under it
    /// (`GroundUnder`).
    func groundUnder() -> some View { modifier(GroundUnder()) }
}

/// One reply's line (`SendLine`), in the state its send is in.
struct SendLineView: View {
    @Environment(\.sizes) private var sizes
    var line: SendLine
    /// It stands at the bottom of the window, where a card of the same
    /// reply may come onto the screen: the screen is told while it is
    /// there (`PaneViewState.stands`). False on a sheet, which covers
    /// every card.
    var stands = false

    @Environment(PaneViewState.self) private var state

    var body: some View {
        content
            .onAppear { if stands { state.stands(line: line.id, true) } }
            .onDisappear { if stands { state.stands(line: line.id, false) } }
    }

    private var content: some View {
        VStack(alignment: .leading, spacing: 6) {
            switch line.state {
            case .counting:
                goes
                if let countdown = line.countdown { SendCountdownView(countdown: countdown) }
            case .sending:
                goes
                HStack(alignment: .center, spacing: 8) {
                    ProgressView().controlSize(.small)
                    Text(line.sending ?? "").font(sizes.text.bodyStrong).foregroundStyle(.ink)
                }
                .frame(minHeight: sizes.target)
                .accessibilityElement(children: .combine)
            case .notSent:
                if let notice = line.notice {
                    Text(notice)
                        .font(sizes.text.second.weight(.medium))
                        .foregroundStyle(.urgentWords)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let goes = line.goes { NoteText(goes).accessibilityLabel(line.said) }
                // The way to the reply, and the way to put the line away: neither sends anything.
                WrapLayout(spacing: 8) {
                    if let open = line.open { PaneButton(open, small: true) { state.want(reply: line.id) } }
                    if let close = line.close { PaneButton(close, small: true) { state.putAway(line) } }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// Where the reply goes, as its card says it: a screen reader is told
    /// which reply it is as well.
    @ViewBuilder private var goes: some View {
        if let goes = line.goes {
            Text(goes)
                .font(sizes.text.second.weight(.medium))
                .foregroundStyle(.ink)
                .multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityLabel(line.said)
        }
    }
}

/// The same lines on something that covers the window: a sheet. No card
/// under it is seen, so every send on its way has its line here, with its
/// Stop, and one that did not go says so until the owner has had it. The
/// sheet stands outside the day's screen, so it is handed what the lines
/// read from it. A line that asks for its reply asks the screen under the
/// sheet (`PaneViewState.want`), and whoever put the sheet up takes it
/// down.
///
/// A sheet is the system's own, on no ground of the day's: the lines are
/// a bar at its bottom, on the sheet's own background and whole, with a
/// hairline over it, so what the sheet scrolls is never seen through
/// them.
struct SendLinesOver: View {
    var sends: [SendLine]
    var state: PaneViewState
    var actions: PaneActions
    var words: ControlWords

    var body: some View {
        let lines = state.lines(of: sends, covering: true)
        if !lines.isEmpty {
            SendLinesView(lines: lines, bar: true)
                .background(.background)
                .overlay(alignment: .top) { Divider() }
                .transition(.arrive)
                .environment(state)
                .environment(\.pane, actions)
                .environment(\.words, words)
        }
    }
}

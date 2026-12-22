import SubstrateUI
import SwiftUI
import TodayCore

/// A page: a bar with only the back button and at most one icon button at
/// the right, and under it one card that says, once, the icon of the thing
/// and its title. Nothing opens a panel inside a panel.
///
/// Where the page has the window's one column, the bar is its own and is
/// fixed at its top. In a window with more than one column the page's card
/// stands where every column's first card does, under the room the day's
/// bar takes (`columnLead`), and what the page has in its bar stands in
/// that room, on the line the day's date is on: no bar of its own pushes
/// its card down.
struct PageScaffold<Content: View, Bottom: View>: View {
    @Environment(\.sizes) private var sizes
    /// The one icon button a page may have at the right of its bar.
    var trailing: ButtonPresentation?
    /// Nil where the page stands beside the day and has nowhere to go back to.
    var back: (() -> Void)?
    /// False where the page is several cards, each drawn by its content:
    /// the suggested tasks, a title card and then its rows on the ground.
    var carded = true
    /// The one control at the right of the bar where it is the page's own
    /// and no button of the presentation's: a project's flag. What it
    /// opens stands at the top of the page, so it is handed the way there.
    var control: ((_ top: @escaping () -> Void) -> AnyView)?
    @ViewBuilder var content: () -> Content
    /// What is fixed at the bottom: the field, or the page's Save.
    @ViewBuilder var bottom: () -> Bottom

    @Environment(\.words) private var words
    @Environment(\.accessibilityReduceMotion) private var still
    /// What stands over whatever the page fixes at its bottom, where the
    /// page is what the window's first column shows: the replies on their
    /// way.
    @AppStorage(Island.key) private var island = true
    @Environment(\.overField) private var overField
    /// The room the day's bar takes above the day's first card, where the
    /// page stands in a column of a window that has more than one. Nil
    /// where the page has the window's one column.
    @Environment(\.columnLead) private var columnLead
    @Environment(\.ground) private var ground
    @Environment(\.windowHeight) private var window

    private static var top: String { "page:top" }

    private var barred: Bool { back != nil || trailing != nil || control != nil }

    /// An icon button's circle, inside its target (`IconFace`).
    private static var circle: CGFloat { 36 }

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                Group {
                    if carded {
                        VStack(alignment: .leading, spacing: 12, content: content).card()
                    } else {
                        VStack(alignment: .leading, spacing: sizes.gap, content: content)
                    }
                }
                .padding(.horizontal, sizes.side)
                // In a column the card stands where every column's first card does, whatever its bar holds: the
                // room above it is the column's (`inColumn`), and the bar is laid in that room.
                .padding(.top, columnLead == nil && barred ? 10 : sizes.columnTop)
                .padding(.bottom, 16)
                .id(Self.top)
            }
            .scrollDismissesKeyboard(.interactively)
            // Under the island the page scrolls on: room at its end, and no fade.
            .contentMargins(.bottom, island ? Island.room : 0, for: .scrollContent)
            // What a first step is taken in comes into view when asked for, and a reply stays in view over the
            // keyboard while it is written (`ScrollPlace`).
            .scrollPlace(proxy)
            .safeAreaInset(edge: .top, spacing: 0) {
                if barred, columnLead == nil {
                    bar { toTop(proxy) }
                }
            }
            // Over the page's own field or Save, and so placed before it: the nearer to the page, the higher.
            .safeAreaInset(edge: .bottom, spacing: 0) {
                if let overField { overField }
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                // With nothing fixed there (a page beside the day) the fade would be the inset's whole content, and
                // its ground would be laid over the page.
                if Bottom.self != EmptyView.self { bottom().edgeFade(.bottom) }
            }
            .edgeFade(.top)
            // Over the top's fade, as the bar's row has always stood in a column.
            .overlay(alignment: .top) {
                if let columnLead, barred {
                    barRow(lead: columnLead) { toTop(proxy) }.transition(.opacity)
                }
            }
        }
    }

    private func toTop(_ proxy: ScrollViewProxy) {
        withAnimation(Motion.panel(still: still)) { proxy.scrollTo(Self.top, anchor: .top) }
    }

    /// The bar stands on the ground itself (`GroundBar`), so nothing shows
    /// through its buttons.
    private func bar(top: @escaping () -> Void) -> some View {
        HStack {
            if island, let back {
                // One labelled way back, on glass, on the edge the page's words start on.
                Button(action: back) {
                    Label(words.back, systemImage: Symbol.back.systemName).font(sizes.text.body.weight(.semibold)).foregroundStyle(.ink)
                        .padding(.horizontal, 12).padding(.vertical, 7).contentShape(Capsule())
                }
                .buttonStyle(.plain)
                .glassEffect(.regular.interactive(), in: Capsule())
                .padding(.leading, sizes.side - 10)
            } else if let back {
                IconButton(Symbol.back, label: words.back, action: back)
            }
            Spacer()
            if let trailing { PaneButton(trailing) }
            if let control { control(top) }
        }
        // In a window on an iPad the system's window controls sit where the back button would: it stands beside them.
        .containerCornerOffset(.leading, sizeToFit: true)
        .padding(.horizontal, 10)
        .padding(.bottom, 4)
        .groundBar()
    }

    /// The same bar in a column: the way back and the page's one control
    /// on the line the day's date is on, in the room every column leaves
    /// above its first card. The way back's circle starts where the card
    /// under it does, and the control's ends where the card ends. The row
    /// is fixed while the page scrolls, and the page scrolls under the
    /// ground itself there (`GroundCover`), so nothing shows through the
    /// buttons and no band is seen where nothing is scrolled.
    private func barRow(lead: CGFloat, top: @escaping () -> Void) -> some View {
        // The foot of the bar's row: the card begins a gap under it.
        let foot = sizes.columnTop + lead - sizes.gap
        return ZStack(alignment: .top) {
            // Whole down to the foot of the bar's row, and gone where the card begins. As wide as the column's
            // shadows reach (`shadowRoom`), so none shows beside it.
            GroundCover(ground: ground, window: window ?? 0, whole: foot, gone: foot + sizes.gap)
                .ignoresSafeArea(.container, edges: .horizontal)
            HStack(spacing: 0) {
                if let back { IconButton(Symbol.back, label: words.back, action: back).accessibilitySortPriority(1) }
                Spacer(minLength: 0)
                if let trailing { PaneButton(trailing).accessibilitySortPriority(1) }
                if let control { control(top).accessibilitySortPriority(1) }
            }
            .padding(.horizontal, sizes.side - max(0, (sizes.target - Self.circle) / 2))
            .padding(.top, foot - sizes.target)
        }
    }
}

extension EnvironmentValues {
    /// The room the day's bar takes above the day's first card (the bar as
    /// it was laid out, and the gap under it), for a page that stands in a
    /// column of a window with more than one: beside the day, or beside
    /// the conversation's column. The page's card stands under as much
    /// room, so every column's first card is at one height, and the
    /// page's own bar is laid in that room (`PageScaffold`). Nil where a
    /// page has the window's one column, as on a phone.
    @Entry var columnLead: CGFloat?
}

extension View {
    /// A page in a column of a window that has more than one: the room
    /// above its card is the bar's row (`columnLead`), which is the page's
    /// own and scrolls away with it, as the bar does with the day. What is
    /// brought into view in it stops under that row. Nil leaves the page
    /// as one column has it.
    func inColumn(lead: CGFloat?) -> some View {
        contentMargins(.top, lead ?? 0, for: .scrollContent).environment(\.columnLead, lead)
    }
}

/// The ground as it lies under a strip at the top of a column, drawn over
/// what scrolls there: the window's own gradient at the very place, so the
/// strip is not seen while nothing is under it. A fill of the ground's top
/// colour is right from one edge of a window to the other, where a page's
/// bar is on a phone; in a column it shows as a band with sides.
struct GroundCover: View {
    var ground: Ground
    /// The window's whole height, which the ground spans from its top.
    var window: CGFloat
    /// How far down the strip is whole, and where it is gone, from its top.
    var whole: CGFloat
    var gone: CGFloat

    @Environment(\.colorScheme) private var scheme

    var body: some View {
        GeometryReader { proxy in
            LinearGradient(stops: ground.stops(scheme), startPoint: .top, endPoint: .bottom)
                .frame(height: max(window, gone))
                // The ground starts at the window's top, wherever this strip stands.
                .offset(y: -proxy.frame(in: .global).minY)
                .frame(height: gone, alignment: .top)
                .mask {
                    LinearGradient(
                        stops: [.init(color: .black, location: 0), .init(color: .black, location: whole / gone), .init(color: .clear, location: 1)],
                        startPoint: .top, endPoint: .bottom)
                }
        }
        .frame(height: gone)
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}

/// A page's title, said once: the icon of the thing (a tile, a badge or a
/// glyph) and its name, with a line above it only when that line is
/// information, and the flag's stripe on the leading edge.
struct PageTitle<Trailing: View>: View {
    @Environment(\.sizes) private var sizes
    var eyebrow: String?
    var icon: Icon?
    var title: String
    var stripe: Stripe = .none
    @ViewBuilder var trailing: () -> Trailing

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            if let eyebrow {
                Text(eyebrow).font(sizes.text.sectionLabel).foregroundStyle(.inkSecond)
            }
            HStack(alignment: .top, spacing: sizes.lead) {
                if let icon { IconView(icon: icon, size: .page).padding(.top, 1) }
                Text(title)
                    .font(sizes.text.pageTitle(title))
                    .foregroundStyle(.ink)
                    .multilineTextAlignment(.leading)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .accessibilityAddTraits(.isHeader)
                trailing()
            }
            .stripe(stripe, inset: 3, room: 12)
            .accessibilityValue(stripe.spoken)
        }
    }
}

extension PageTitle where Trailing == EmptyView {
    init(eyebrow: String? = nil, icon: Icon? = nil, title: String, stripe: Stripe = .none) {
        self.init(eyebrow: eyebrow, icon: icon, title: title, stripe: stripe) { EmptyView() }
    }
}

/// A section of a page: a plain label, then what it holds.
struct PageSection<Content: View>: View {
    var label: String?
    @ViewBuilder var content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if let label { SectionLabel(label).padding(.top, 4) }
            content()
        }
    }
}

/// A sentence of a page.
struct PageText: View {
    @Environment(\.sizes) private var sizes
    var text: String
    var quiet = false

    init(_ text: String, quiet: Bool = false) {
        self.text = text
        self.quiet = quiet
    }

    var body: some View {
        Text(text)
            .font(sizes.text.body)
            .foregroundStyle(quiet ? AnyShapeStyle(.inkSecond) : AnyShapeStyle(.ink))
            .multilineTextAlignment(.leading)
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

import SubstrateUI
import SwiftUI
import TodayCore

/// A page: a bar with only the back button and at most one icon button at
/// the right, and under it one card that says, once, the icon of the thing
/// and its title. Nothing opens a panel inside a panel.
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
    @Environment(\.overField) private var overField

    private static var top: String { "page:top" }

    private var barred: Bool { back != nil || trailing != nil || control != nil }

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
                .padding(.top, barred ? 10 : sizes.columnTop)
                .padding(.bottom, 16)
                .id(Self.top)
            }
            .scrollDismissesKeyboard(.interactively)
            // What a first step is taken in comes into view when asked for, and a reply stays in view over the
            // keyboard while it is written (`ScrollPlace`).
            .scrollPlace(proxy)
            .safeAreaInset(edge: .top, spacing: 0) {
                if barred {
                    bar {
                        withAnimation(Motion.panel(still: still)) { proxy.scrollTo(Self.top, anchor: .top) }
                    }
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
        }
    }

    /// The bar stands on the ground itself (`GroundBar`), so nothing shows
    /// through its buttons.
    private func bar(top: @escaping () -> Void) -> some View {
        HStack {
            if let back { IconButton(Symbol.back, label: words.back, action: back) }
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
                    .font(sizes.text.pageTitle)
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

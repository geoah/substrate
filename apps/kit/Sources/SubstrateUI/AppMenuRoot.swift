#if canImport(SwiftUI)
import SubstrateScreens
import SwiftUI

/// The App menu (§5.6) as the window's width draws it, for an app whose wide
/// layout is a split view of its own: the tabs (`AppMenuView`) on a phone,
/// the split view on an iPad and a Mac. Both are drawn from the same
/// presentation; which section is open is its `selected`, never the view's.
///
/// An iPhone Duo open and upright is a regular width that is too narrow for
/// three columns: the split view would put the list away behind a button and
/// open on an empty detail, so it has the tabs.
public struct AppMenuRoot<Tabs: View, Split: View>: View {
    @Environment(\.horizontalSizeClass) private var sizeClass
    let tabs: Tabs
    let split: Split

    public init(@ViewBuilder tabs: () -> Tabs, @ViewBuilder split: () -> Split) {
        self.tabs = tabs()
        self.split = split()
    }

    public var body: some View {
        #if os(iOS)
        GeometryReader { proxy in
            if Self.splits(width: proxy.size.width, compact: sizeClass == .compact, phone: UIDevice.current.userInterfaceIdiom == .phone) {
                split
            } else {
                // The views under the tabs ask the size class how they are
                // shown: pushed, one at a time.
                tabs.environment(\.horizontalSizeClass, .compact)
            }
        }
        #else
        split
        #endif
    }

    /// Whether the list and the open record fit beside each other. An open
    /// iPhone Duo held upright is regular too, and too narrow for both.
    static func splits(width: CGFloat, compact: Bool, phone: Bool) -> Bool { !compact && (!phone || width >= 700) }
}
#endif

import SwiftUI

#if canImport(UIKit)
import UIKit
#endif

/// One scroll view of the day's screen (a column of the day, a page) as
/// what stands inside it reaches it. A view of a card knows which part of
/// it matters and when: the reply's field with where it goes and its Send
/// while the field has the keyboard, the brief a first step asked for.
/// Only the scroll view around it can move, so the scroll view hands this
/// down to what it holds (`scrollPlace`), and a part asks through it to be
/// seen.
@MainActor
final class ScrollPlace {
    /// A part of the scroll view's content, by the id it is drawn under.
    struct Part: Equatable {
        var id: String
        /// How tall it is drawn.
        var height: CGFloat = 0
        /// The edge of it that is shown where the scroll view is too low
        /// to hold all of it.
        var edge: UnitPoint = .bottom
    }

    /// The part whose field has the keyboard: it stays in view while the
    /// keyboard comes up under it and as it grows by a line.
    private(set) var kept: Part?
    /// How tall the room of the scroll view is that nothing covers: under
    /// a bar fixed at its top, over a keyboard and a field fixed at its
    /// bottom.
    fileprivate var seen: CGFloat = 0
    fileprivate var proxy: ScrollViewProxy?

    /// Brings a part into view. All of it where the room holds it, moving
    /// no further than shows it whole, so a part that is seen already
    /// stays where it is; where the room is too low for it, the edge it
    /// names.
    func bring(_ part: Part, animation: Animation?) {
        guard let proxy else { return }
        let anchor: UnitPoint? = seen > 0 && part.height > seen ? part.edge : nil
        if let animation {
            withAnimation(animation) { proxy.scrollTo(part.id, anchor: anchor) }
        } else {
            proxy.scrollTo(part.id, anchor: anchor)
        }
    }

    /// The part's field has the keyboard, or the part was drawn at another
    /// height while it has.
    func keep(_ part: Part) { kept = part }

    /// The part's field gave the keyboard up, or the part is gone.
    func release(_ id: String) {
        if kept?.id == id { kept = nil }
    }

    /// The place, moving the scroll view through `proxy`: its reader hands
    /// one to each drawing of the scroll view, and the last is the one
    /// that moves it.
    fileprivate func moving(through proxy: ScrollViewProxy) -> ScrollPlace {
        self.proxy = proxy
        return self
    }
}

extension EnvironmentValues {
    /// The scroll view a view stands in, where it is one of the day's
    /// screen (`ScrollPlace`). Nil where a part is drawn by itself.
    @Entry var scrollPlace: ScrollPlace?
}

extension View {
    /// On a scroll view inside the `ScrollViewReader` that gave `proxy`:
    /// what it holds can ask to be brought into view, and the part of it
    /// that has the keyboard is kept in view (`ScrollPlace`).
    func scrollPlace(_ proxy: ScrollViewProxy) -> some View { modifier(HoldsScrollPlace(proxy: proxy)) }
}

private struct HoldsScrollPlace: ViewModifier {
    let proxy: ScrollViewProxy
    @State private var place = ScrollPlace()
    @Environment(\.accessibilityReduceMotion) private var still

    /// What of the scroll view's own layout moves a part out of view with
    /// nothing scrolled: how tall its content is, and how much of it is
    /// seen.
    private struct Room: Equatable {
        var content: CGFloat
        var seen: CGFloat
    }

    func body(content: Content) -> some View {
        content
            .onScrollGeometryChange(for: Room.self) { geometry in
                Room(content: geometry.contentSize.height, seen: geometry.visibleRect.height)
            } action: { old, new in
                place.seen = new.seen
                // Room that grows (the keyboard is put away) and content that shrinks move nothing.
                guard let kept = place.kept else { return }
                if new.seen < old.seen - 0.5 {
                    // A keyboard is coming up under the part that has it: the part moves up with it.
                    place.bring(kept, animation: still ? nil : .easeOut(duration: 0.25))
                } else if new.content > old.content + 0.5 {
                    // The part grew by a line: it is shown at once, so what stands at its end stays where it was
                    // over the keyboard while the lines above it move up.
                    place.bring(kept, animation: nil)
                }
            }
            #if os(iOS)
        // The keyboard is up. Where the room it left was not known while it came, the part is shown now;
        // where it was, the part is in view already and nothing moves.
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardDidShowNotification)) { _ in
            if let kept = place.kept { place.bring(kept, animation: still ? nil : .easeOut(duration: 0.2)) }
        }
            #endif
            .environment(\.scrollPlace, place.moving(through: proxy))
    }
}

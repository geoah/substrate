import SubstrateTodayUI
import SwiftUI

@main
struct SubstrateTodayApp: App {
    /// Keeps a released build current from its feed (apps/README.md). A
    /// local build has no update address and never checks.
    @StateObject private var updates = Updater()
    @Environment(\.scenePhase) private var scenePhase

    init() {
        Today.start()
        #if os(macOS)
        FrontFollower.follow()
        #endif
    }

    var body: some Scene {
        #if os(macOS)
        window
            .commands {
                UpdateCommands(updates: updates)
                TextSizeCommands()
                IslandSizeCommands()
            }
        Settings {
            SettingsView()
                .checkingForUpdates { updates.checkNow() }
                .frame(width: 520, height: 620)
        }
        #else
        window
        #endif
    }

    private var window: some Scene {
        WindowGroup {
            RootView()
                .checkingForUpdates { updates.checkNow() }
                .updateOffer(updates)
                .onChange(of: updates.offer?.version, initial: true) { _, version in Today.updateOffered(version) }
                // A tap on a widget, or on one of its lines, opens the app with a link of its own, in the
                // window that is already open.
                .onOpenURL { Today.open($0) }
                .handlesExternalEvents(preferring: ["*"], allowing: ["*"])
                #if os(macOS)
            .frame(minWidth: 360, minHeight: 420)
                #endif
        }
        #if os(macOS)
        // Wide enough at first for the day with a page beside it: that layout starts at 900 points.
        .defaultSize(width: 1180, height: 820)
        #endif
        .onChange(of: scenePhase, initial: true) { _, phase in
            if phase == .active {
                Today.cameForward()
            } else {
                // On an iPhone and an iPad the app's phase, which is active while any of its scenes is, is
                // whether it is in front. It leaves `.active` for `.inactive` at once (the Home gesture, the app
                // switcher, the lock, the system's own panels, a call) and only then goes to the background,
                // and the system may run it for seconds after: a reply counting down would go with nobody
                // there. So the first step out of `.active` says it, and the background says it again.
                #if os(iOS)
                Today.leftFront()
                #endif
            }
        }
    }
}

#if os(macOS)
/// When the Mac app is no longer in front. A Mac never suspends an app
/// that lost the front, and a scene's phase is not that fact there: a
/// window may be active without having focus, and a window loses focus to
/// another window of the same app (Settings, a panel) while the app stays
/// the one in front. So the app's own state is read, from AppKit:
/// - it gave up being the active app to another
///   (`NSApplication.didResignActiveNotification`), or
/// - no part of any of its windows can be seen any more
///   (`NSApplication.didChangeOcclusionStateNotification` with
///   `occlusionState` no longer `.visible`: every window closed, minimised
///   or wholly covered), though it may still be the active app.
///
/// A window that merely loses focus posts neither. The observers live as
/// long as the app, and need no window to be open.
@MainActor private enum FrontFollower {
    private static var observers: [any NSObjectProtocol] = []

    static func follow() {
        guard observers.isEmpty else { return }
        let center = NotificationCenter.default
        observers.append(
            center.addObserver(forName: NSApplication.didResignActiveNotification, object: nil, queue: .main) { _ in
                MainActor.assumeIsolated { Today.leftFront() }
            })
        observers.append(
            center.addObserver(forName: NSApplication.didChangeOcclusionStateNotification, object: nil, queue: .main) { _ in
                MainActor.assumeIsolated {
                    if !NSApplication.shared.occlusionState.contains(.visible) { Today.leftFront() }
                }
            })
    }
}
#endif

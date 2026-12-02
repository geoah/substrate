import SubstrateScreens
import SubstrateSpeech
import SubstrateUI
import SwiftUI
import TodayCore

/// The sign-in while there is no session, the access-ended screen while the
/// token is refused, else the day.
public struct RootView: View {
    public init() {}

    public var body: some View {
        // What a wide window draws beside the day is the device's choice (`Arrangement`), in Settings.
        #if os(macOS)
        content.environment(Today.links).environment(\.speech, Today.speech).followingArrangement().followingTextSize()
        #else
        content.environment(Today.links).environment(\.speech, Today.speech).followingArrangement()
        #endif
    }

    @ViewBuilder private var content: some View {
        #if DEBUG
        if let scene = TodayDebug.demo {
            DayScreen(app: scene)
        } else {
            signedIn
        }
        #else
        signedIn
        #endif
    }

    private var signedIn: some View {
        AppShellRoot<TodayApp, DayRoot>(tagline: "Your day, in one pane, from your substrate.") { link, app in
            DayRoot(link: link, app: app)
        }
        .environment(Today.shell)
    }
}

/// The day under the shell: every command goes to the app's root, and what
/// stands in the way of the link is said above the pane.
struct DayRoot: View {
    @Environment(TodayShell.self) private var shell
    let link: LinkPresentation<TodayPresentation>
    let app: TodayPresentation
    @State private var settings = false
    @Environment(\.scenePhase) private var scenePhase
    #if os(macOS)
    @Environment(\.openSettings) private var openSettingsWindow
    #endif

    var body: some View {
        let shell = shell
        DayScreen(app: app, send: { shell.send($0) }, openSettings: settingsButton) {
            // The link's banner already says a server that is not answering: the records' own line would say it twice.
            let lines = link.banner == nil ? app.notices : []
            // With nothing to say there is nothing above the strip: an empty stack there still took the gap
            // between two things of the day, which was the strip's room from the top by accident. The room is
            // the column's own now (`PaneSizes.columnTop`), the same for a card beside the day.
            if link.banner != nil || !lines.isEmpty || link.status.notice != nil {
                LinkNotices<TodayApp>(link: link, lines: lines, openStatus: showSettings)
            }
        }
        .problem(app.problem, dismiss: { shell.send(.dismissProblem) })
        .task { shell.send(.looked) }
        // The day's conversation is the chat's own screen, over this app's session: it reads the session again
        // when the link's standing moves, and follows the app to the front and away from it.
        .environment(\.chatScreen, Today.chatScreen)
        .onChange(of: link.snapshot.phase) { _, _ in Today.sessionChanged() }
        .onChange(of: scenePhase) { _, phase in Today.chatPhase(phase) }
        #if os(macOS)
        // A Mac's Settings is in the app's menu, and here, where it is seen.
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button(action: showSettings) { Label(app.words.settings, systemImage: Symbol.settings.systemName) }
                .help(app.words.settings)
            }
        }
        #endif
        #if os(iOS)
        .sheet(isPresented: $settings) {
            NavigationStack {
                SettingsView()
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) { Button("Done") { settings = false } }
                }
            }
        }
        #endif
    }
}

extension DayRoot {
    /// The Mac has Settings in its menu and in the window's toolbar; an
    /// iPhone and an iPad reach it from a button under the day.
    private var settingsButton: (() -> Void)? {
        #if os(macOS)
        nil
        #else
        showSettings
        #endif
    }

    private var showSettings: () -> Void {
        #if os(macOS)
        let open = openSettingsWindow
        return { open() }
        #else
        return { settings = true }
        #endif
    }
}

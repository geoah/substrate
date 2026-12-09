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
        #if os(macOS)
        content.environment(Today.links).environment(\.speech, Today.speech).followingTextSize()
        #else
        content.environment(Today.links).environment(\.speech, Today.speech)
        #endif
    }

    @ViewBuilder private var content: some View {
        #if DEBUG
        if let scene = TodayDebug.demo {
            DayScreen(app: scene, alwaysIsland: true)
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
    /// What the day's screen keeps to itself, kept here: Settings' sheet
    /// stands over that screen, and says of a reply on its way what the
    /// screen under it would.
    @State private var screen = PaneViewState()
    @Environment(\.scenePhase) private var scenePhase

    var body: some View {
        let shell = shell
        dayContent
            .problem(app.problem, dismiss: { shell.send(.dismissProblem) })
            .task {
                UserDefaults.standard.removeObject(forKey: Island.key)
                shell.send(.looked)
            }
            .environment(\.chatScreen, Today.chatScreen)
            .onChange(of: link.snapshot.phase) { _, _ in Today.sessionChanged() }
            .onChange(of: scenePhase) { _, phase in Today.chatPhase(phase) }
    }

    private var dayContent: AnyView {
        let shell = shell
        let base = AnyView(
            DayScreen(
                app: app, screen: screen, alwaysIsland: true, isSyncing: link.status.busy || app.island.isSyncing,
                focusStore: .standard, send: { shell.send($0) }, openSettings: { settings = true }
            ) {
                // The link's banner already says a server that is not answering: the records' own line would say it twice.
                let lines = link.banner == nil ? app.notices : []
                // With nothing to say there is nothing above the bar: an empty stack there still took the gap
                // between two things of the day, which was the bar's room from the top by accident. The room is
                // the column's own now (`PaneSizes.columnTop`), the same for a card beside the day.
                if link.banner != nil || !lines.isEmpty || link.status.notice != nil {
                    LinkNotices<TodayApp>(link: link, lines: lines, openStatus: { settings = true })
                        .padding(.horizontal, 12)
                        .padding(.vertical, 6)
                        .islandCard()
                        .padding(.vertical, 6)
                }
            }
        )
        #if os(macOS)
        return AnyView(
            base
                // A Mac's Settings is in the app's menu, and here, where it is seen.
                .toolbar {
                    ToolbarItem(placement: .primaryAction) {
                        Button(action: { settings = true }) { Label(app.words.settings, systemImage: Symbol.settings.systemName) }
                            .help(app.words.settings)
                    }
                }
                // Settings is a sheet with a Done and Esc, as on a phone: never a page that can trap the window.
                .sheet(isPresented: $settings) {
                    AnyView(
                        NavigationStack {
                            SettingsView()
                                .toolbar {
                                    ToolbarItem(placement: .confirmationAction) {
                                        Button("Done") { settings = false }.keyboardShortcut(.escape, modifiers: [])
                                    }
                                }
                        }
                        .frame(minWidth: 540, idealWidth: 620, minHeight: 560, idealHeight: 720)
                    )
                }
        )
        #else
        return AnyView(
            base
                // Under Settings' sheet nothing of the window is seen: a reply's card there shows its send to nobody.
                .covered(settings)
                .sheet(isPresented: $settings) {
                    AnyView(
                        NavigationStack {
                            SettingsView()
                                .toolbar {
                                    ToolbarItem(placement: .confirmationAction) { Button("Done") { settings = false } }
                                }
                        }
                        // The sheet covers the window: a send that counts under it has its line here, with its Stop.
                        .safeAreaInset(edge: .bottom, spacing: 0) {
                            SendLinesOver(
                                sends: app.pane.sends, state: screen, actions: PaneActions(send: { command in screen.send(command) { shell.send($0) } }),
                                words: app.words)
                        }
                        // The sheet is light or dark as the ground under it says: on the closing ground the day is dark
                        // whatever the system's mode, and a bright sheet over it was the one white thing on the screen.
                        .preferredColorScheme(app.pane.ground.sheetScheme)
                    )
                }
                // A line there asked for its reply: the sheet gives the window back, and the day's screen shows it.
                .onChange(of: screen.wanted) { _, wanted in
                    if wanted != nil { settings = false }
                }
        )
        #endif
    }
}

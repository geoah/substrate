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
    /// What the day's screen keeps to itself, kept here: Settings' sheet
    /// stands over that screen, and says of a reply on its way what the
    /// screen under it would.
    @State private var screen = PaneViewState()
    #if os(iOS)
    /// Whether this window can have two columns, held as it is or turned
    /// (`Arrangement.applies`): Settings draws "Columns" only where it can.
    @State private var columnsApply = false
    #endif
    @Environment(\.scenePhase) private var scenePhase
    #if os(macOS)
    @Environment(\.openSettings) private var openSettingsWindow
    #endif

    var body: some View {
        let shell = shell
        Group {
            if island {
                // The island's tabs are the day's own screen, one thing at a time beside nothing but the chat.
                classic.environment(\.arrangement, .day)
            } else {
                classic
            }
        }
        .problem(app.problem, dismiss: { shell.send(.dismissProblem) })
        .task { shell.send(.looked) }
        .environment(\.chatScreen, Today.chatScreen)
        .onChange(of: link.snapshot.phase) { _, _ in Today.sessionChanged() }
        .onChange(of: scenePhase) { _, phase in Today.chatPhase(phase) }
        #if os(macOS)
        .toolbar {
            ToolbarItem(placement: .navigation) {
                Toggle(isOn: $island) { Label("Island", systemImage: "capsule") }.help("The island prototype, or the day as it is")
            }
        }
        #endif
    }

    /// The island prototype (Views/IslandScreen.swift) in place of the day's field; the toolbar's toggle takes it away.
    @AppStorage(Island.key) private var island = true

    @ViewBuilder private var classic: some View {
        let shell = shell
        DayScreen(app: app, screen: screen, send: { shell.send($0) }, openSettings: settingsButton) {
            // The link's banner already says a server that is not answering: the records' own line would say it twice.
            let lines = link.banner == nil ? app.notices : []
            // With nothing to say there is nothing above the bar: an empty stack there still took the gap
            // between two things of the day, which was the bar's room from the top by accident. The room is
            // the column's own now (`PaneSizes.columnTop`), the same for a card beside the day.
            if link.banner != nil || !lines.isEmpty || link.status.notice != nil {
                LinkNotices<TodayApp>(link: link, lines: lines, openStatus: showSettings)
            }
        }
        #if os(macOS)
        // A Mac's Settings is in the app's menu, and here, where it is seen.
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button(action: showSettings) { Label(app.words.settings, systemImage: Symbol.settings.systemName) }
                .help(app.words.settings)
            }
        }
        // The island's Settings is a sheet with a Done and Esc, as on a phone: never a page that can trap the window.
        .sheet(isPresented: Binding(get: { settings && island }, set: { settings = $0 })) {
            NavigationStack {
                SettingsView()
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) {
                        Button("Done") { settings = false }.keyboardShortcut(.escape, modifiers: [])
                    }
                }
            }
            .frame(minWidth: 540, idealWidth: 620, minHeight: 560, idealHeight: 720)
        }
        #endif
        #if os(iOS)
        // Under Settings' sheet nothing of the window is seen: a reply's card there shows its send to nobody.
        .covered(settings)
        // The room the window gives the day, as the day's screen reads it for its columns: its width between
        // the safe edges, and its whole height. Turned, it is as wide as it is tall between its safe edges now.
        .onGeometryChange(for: Bool.self) { proxy in
            let insets = proxy.safeAreaInsets
            return Arrangement.applies(
                held: CGSize(width: proxy.size.width, height: proxy.size.height + insets.top + insets.bottom),
                turned: CGSize(width: proxy.size.height, height: proxy.size.width + insets.leading + insets.trailing))
        } action: { applies in
            columnsApply = applies
        }
        .sheet(isPresented: $settings) {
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
            // "Columns" is drawn only where this window can have two, held as it is or turned.
            .environment(\.columnsApply, columnsApply)
            // The sheet is light or dark as the ground under it says: on the closing ground the day is dark
            // whatever the system's mode, and a bright sheet over it was the one white thing on the screen.
            .preferredColorScheme(app.pane.ground.sheetScheme)
        }
        // A line there asked for its reply: the sheet gives the window back, and the day's screen shows it.
        .onChange(of: screen.wanted) { _, wanted in
            if wanted != nil { settings = false }
        }
        #endif
    }
}

extension DayRoot {
    /// Settings from the day: a button under it on an iPhone and an iPad, and the island's own ways to it on every
    /// platform (the palette, the Now tab, Moss), which the Mac's menu and toolbar do not replace.
    private var settingsButton: (() -> Void)? {
        #if os(macOS)
        // Outside the island the Mac's toolbar button is the one, and a second in the day's bar would repeat it.
        island ? showSettings : nil
        #else
        showSettings
        #endif
    }

    private var showSettings: () -> Void {
        #if os(macOS)
        let open = openSettingsWindow
        let island = island
        return { if island { settings = true } else { open() } }
        #else
        return { settings = true }
        #endif
    }
}

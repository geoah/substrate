import SubstrateAPI
import SubstrateRuntime
import SubstrateScreens
import SubstrateUI
import TasksCore

/// The app's shell: the kit's `AppShell` over `TasksApp`.
public typealias TasksShell = AppShell<TasksApp>

/// What Substrate Tasks hands its shell: its manifest and package, where it
/// keeps its session and folders, its root, and how a reminder's tap and a
/// settings row reach it. The app target reaches the shell through the calls
/// here alone: the kit's types are linked into this framework, never into
/// the app, which would hold a second copy of them.
public enum Tasks {
    @MainActor static let shell = TasksShell(configuration)

    /// Makes the shell, which installs the kit's notification delegate:
    /// called from the app's initialiser, before the app finishes
    /// launching, so the tap that launched it is not lost.
    @MainActor public static func start() { _ = shell }

    /// The record views' reader, one per signed-in identity: a pill in a
    /// task's notes or details opens its record, or its page in Substrate
    /// where the app may not read it.
    @MainActor private static var records: (identity: String?, directory: RecordDirectory)?

    @MainActor public static func recordDirectory() -> RecordDirectory {
        let session = shell.sessions.load()
        if let held = records, held.identity == session?.identity { return held.directory }
        let directory = RecordDirectory(
            reader: session.map {
                HTTPRecordReader(
                    client: SubstrateClient(server: $0.server, token: $0.secret),
                    deniedHint: "Substrate Tasks isn't allowed to read it. Open it in Substrate to see it.")
            })
        records = (session?.identity, directory)
        return directory
    }

    /// The app came to the front.
    @MainActor public static func cameForward() { shell.cameForward() }

    /// File > New Task.
    @MainActor public static func newTask() { shell.send(.newTask) }

    /// The updater found a newer build, or none.
    @MainActor public static func updateOffered(_ version: String?) { shell.send(.offered(version)) }

    static var configuration: TasksShell.Configuration {
        TasksShell.Configuration(
            manifest: TasksManifest.current, keychainService: "dev.reamde.substrate.tasks", folder: "SubstrateTasks",
            packages: TasksManifest.packages, words: TasksApp.words(device:),
            app: {
                TasksApp(
                    cache: $0.cache, outbox: $0.outbox, words: $0.words, device: $0.device, build: $0.build,
                    settingsCache: TasksApp.settingsCache(in: $0.folder))
            },
            refresh: .foreground, respond: Reminders.command(for:), settings: { .settings($0) }, clearSaved: .clearSaved,
            settingsScreen: TasksSettings.screen)
    }
}

extension AppShell where App == TasksApp {
    /// A command for the editor open under `editor`.
    func send(_ command: TaskEditor.Command, to editor: ChildKey) {
        model.send(command, to: Link.appPath + [editor])
    }

    /// The approval the app asks for, on the page every approval uses: the
    /// app hears whether the owner went through it, and the scopes the
    /// link then holds say whether it was granted.
    func approve(_ approval: ApprovalPresentation) {
        send(.approvalAnswered(completed: true))
        Task {
            if (try? await changeAccess(adding: approval.scopes)) == nil { send(.approvalAnswered(completed: false)) }
        }
    }

    /// A page's approval line: the app hears the owner went to the page, and
    /// the scopes the link then holds say whether it was granted.
    func request(_ line: ApprovalLine) {
        send(.requestApproval(line.collection, group: line.group))
        Task {
            if (try? await changeAccess(adding: line.scopes)) == nil { send(.approvalAnswered(completed: false)) }
        }
    }

    /// A row's decision or action, by what it is.
    func perform(_ action: TaskAction, on task: String) {
        switch action {
        case .complete: send(.complete(task))
        case .reopen: send(.reopen(task))
        case .abandon: send(.abandon(task))
        case .delete: send(.deleteTask(task))
        case .accept: send(.accept(task))
        case .dismiss: send(.dismiss(task))
        case .undo: send(.undo(task))
        }
    }

    /// A task's move among tasks, by what it is.
    func perform(_ action: StepAction, on task: String) {
        switch action {
        case .addStep: send(.addStep(task))
        case .indent: send(.indent(task))
        case .outdent: send(.outdent(task))
        }
    }
}

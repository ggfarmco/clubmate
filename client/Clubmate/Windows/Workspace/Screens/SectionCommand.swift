import ClubmateKit

enum SectionCommand {
    case run(CommandInvocation, question: String?)
    case restartNvim(root: String)
    case closeTerminal(String)
    case refused(String)

    static let orphans = "processes.kill-orphans"
    private static let all = "all"
    private static let withRoot: Set<String> = [NvimRestart.command, "editor-nvim.reveal", "editor-nvim.terminal"]

    @MainActor
    init(_ id: String, store: WorkspaceUIStore, screens: WorkspaceScreens?, confirm: String?) {
        let question = confirm.flatMap { $0.isEmpty ? nil : $0 }
        switch id {
        case _ where Self.withRoot.contains(id):
            guard let root = store.front == CodeSection.id ? store.screens.nvimRoot : store.activity.flatMap(store.root(of:)) ?? store.screens.nvimRoot else {
                self = .refused(ScreenNote.noNvim.text)
                return
            }
            self = id == NvimRestart.command ? .restartNvim(root: root) : .run(CommandInvocation(id: id, args: .object(["root": .string(root)])), question: question)
        case TerminalsSection.closeCommand:
            guard let terminal = store.screens.activity.flatMap(ActivityID.terminalID(of:)) else {
                self = .refused("No terminal on this page")
                return
            }
            self = .closeTerminal(terminal)
        case Self.orphans:
            guard let screens, screens.hasPlace else {
                self = .refused("The workspace is still loading")
                return
            }
            guard let session = screens.processesSession, !session.isEmpty, session != Self.all else {
                self = .run(CommandInvocation(id: id, args: .object(["all": .bool(true)])), question: "Kill orphan processes in this workspace?")
                return
            }
            self = .run(CommandInvocation(id: id, args: .object(["session": .string(session)])), question: "Kill orphan processes of \(Self.name(session, store))?")
        default:
            self = .run(CommandInvocation(id: id), question: question)
        }
    }

    @MainActor
    private static func name(_ session: String, _ store: WorkspaceUIStore) -> String {
        if AgentsSection.isSession(session) { return store.title(of: ActivityID.session(session)) }
        return store.terminals.first { $0.session == session || $0.id == session }?.title ?? session
    }
}

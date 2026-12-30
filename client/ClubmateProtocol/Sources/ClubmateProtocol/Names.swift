public enum Topic {
    public static let notifyPosted = "notify.posted"
    public static let agentsChanged = "agents.changed"
    public static let backlogChanged = "backlog.changed"
    public static let docsChanged = "docs.changed"
    public static let docsOpened = "docs.opened"
    public static let sessionRemoved = "session.removed"
    public static let workspaceDeleted = "workspace.deleted"
    public static let pluginChanged = "plugin.changed"
    public static let factoryBoardChanged = "factory.board.changed"
}

public enum AgentCommand {
    public static let sessions = "agents.sessions"
    public static let activity = "agents.activity"
    public static let transcript = "agents.transcript"
    public static let toolCall = "agents.tool-call"
    public static let resultFold = "agents.result-fold"
    public static let prompt = "agents.prompt"
    public static let new = "agents.new"
    public static let sessionsOlder = "agents.sessions-older"
    public static let docSeen = "agents.doc-seen"
    public static let noReply = "agents.no-reply"
}

public enum BacklogCommand {
    public static let list = "backlog.list"
    public static let get = "backlog.get"
    public static let add = "backlog.add"
    public static let update = "backlog.update"
    public static let claim = "backlog.claim"
    public static let release = "backlog.release"
    public static let done = "backlog.done"
    public static let close = "backlog.close"
    public static let start = "backlog.start"
    public static let takeBack = "backlog.takeback"
    public static let discuss = "backlog.discuss"
    public static let workHere = "backlog.work-here"
    public static let keep = "backlog.keep"
    public static let send = "backlog.send"
    public static let returnToBacklog = "backlog.return"
    public static let detachCard = "factory.detach"
}

public enum DocsCommand {
    public static let read = "docs.read"
    public static let list = "docs.list"
}

public enum AgentSessionID {
    public static let prefix = "agt_"

    public static func matches(_ id: String) -> Bool {
        id.hasPrefix(prefix)
    }
}

public enum GraphRunID {
    public static let prefix = "gr_"

    public static func matches(_ id: String) -> Bool {
        id.hasPrefix(prefix)
    }
}

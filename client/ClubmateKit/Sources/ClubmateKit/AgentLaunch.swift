import Foundation

public enum AgentLaunch {
    public static func refused(env: [String: String], parent: pid_t, testMode: Bool) -> Bool {
        !testMode && parent != 1 && !(env["CLUBMATE_AGENT_SESSION"] ?? "").isEmpty
    }

    public static func hint(cli: String) -> String {
        "This is the Clubmate app, not its command line tool, and an agent session cannot start it. Run \(cli) instead."
    }
}

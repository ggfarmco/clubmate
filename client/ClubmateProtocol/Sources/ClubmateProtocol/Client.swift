import Foundation

public enum ClientProtocol {
    public static let version = 1
    public static let nav = "nav"
    public static let uiConfirm = "ui.confirm"
}

public struct ClientApp: Codable, Sendable, Equatable {
    public var build: String
    public var `protocol`: Int
    public var caps: [String]

    public init(build: String, protocol: Int = ClientProtocol.version, caps: [String] = []) {
        self.build = build
        self.protocol = `protocol`
        self.caps = caps
    }
}

public struct ClientSignIn: Codable, Sendable, Equatable {
    public var app: ClientApp
    public var ticket: String?

    public init(app: ClientApp, ticket: String? = nil) {
        self.app = app
        self.ticket = ticket
    }
}

public struct ClientSubject: Codable, Sendable, Equatable {
    public var person: String
    public var device: String
    public var local: Bool
    public var kind: String
    public var session: String?
    public var rights: [String]
}

public struct ClientComputer: Codable, Sendable, Equatable {
    public var id: String
    public var name: String
}

public struct ClientCore: Codable, Sendable, Equatable {
    public var version: String
    public var `protocol`: Int
    public var minProtocol: Int
}

public struct ClientPlugin: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var name: String?
    public var page: Bool?
    public var version: String
    public var state: String
    public var lastError: String

    public init(id: String, version: String = "", state: String, lastError: String = "") {
        self.id = id
        self.version = version
        self.state = state
        self.lastError = lastError
    }
}

public struct ClientSignedIn: Codable, Sendable, Equatable {
    public var admission: LineAdmission?
    public var computer: ClientComputer
    public var core: ClientCore
    public var subject: ClientSubject
    public var plugins: [ClientPlugin]
    public var caps: [String]
}

public struct ClientPlace: Codable, Sendable, Hashable {
    public var workspace: String
    public var route: String
    public var params: [String: String]?
    public var node: String?

    public init(workspace: String, route: String, params: [String: String]? = nil, node: String? = nil) {
        self.workspace = workspace
        self.route = route
        self.params = params
        self.node = node
    }
}

public struct ScreenEnv: Codable, Sendable, Hashable {
    public var idiom: String
    public var width: String
    public var input: String

    public init(idiom: String, width: String, input: String) {
        self.idiom = idiom
        self.width = width
        self.input = input
    }
}

public struct ScreenHave: Codable, Sendable, Equatable {
    public struct Row: Codable, Sendable, Equatable {
        public var id: String
        public var mark: String

        public init(id: String, mark: String) {
            self.id = id
            self.mark = mark
        }
    }

    public struct List: Codable, Sendable, Equatable {
        public var rows: [Row]
        public var start: Bool
        public var end: Bool

        public init(rows: [Row], start: Bool, end: Bool) {
            self.rows = rows
            self.start = start
            self.end = end
        }
    }

    public var parts: [String: String]?
    public var lists: [String: List]?

    public init(parts: [String: String]? = nil, lists: [String: List]? = nil) {
        self.parts = parts
        self.lists = lists
    }
}

public struct ScreenMarks: Codable, Sendable, Equatable {
    public var parts: [String: String]?
    public var rows: [String: [String: String]]?
}

public struct ScreenCaps: Codable, Sendable, Equatable {
    public var nodes: [String: Int]?
    public var expr: Int?
    public var fns: [String: Int]?

    public init(nodes: [String: Int]? = nil, expr: Int? = nil, fns: [String: Int]? = nil) {
        self.nodes = nodes
        self.expr = expr
        self.fns = fns
    }
}

public struct ScreenOp: Codable, Sendable, Equatable {
    public var op: String
    public var id: String?
    public var parent: String?
    public var before: String?
    public var after: String?
    public var first: String?
    public var ids: [String]?
    public var total: Int?
    public var prop: String?
    public var tail: String?
    public var props: [String: JSONValue]?
    public var fields: [String: JSONValue]?
    public var node: JSONValue?
    public var rows: [JSONValue]?
}

public struct ScreenOpen: Codable, Sendable, Equatable {
    public var workspace: String
    public var route: String
    public var params: [String: String]?
    public var env: ScreenEnv
    public var caps: ScreenCaps?
    public var presence: Bool
    public var have: ScreenHave?

    public init(workspace: String, route: String, params: [String: String]? = nil, env: ScreenEnv, caps: ScreenCaps? = nil, presence: Bool, have: ScreenHave? = nil) {
        self.workspace = workspace
        self.route = route
        self.params = params
        self.env = env
        self.caps = caps
        self.presence = presence
        self.have = have
    }
}

public struct ScreenOpened: Codable, Sendable, Equatable {
    public var sub: String
    public var epoch: String
    public var rev: Int64
    public var reset: JSONValue?
    public var ops: [ScreenOp]?
    public var marks: ScreenMarks?
}

public struct ScreenFrame: Codable, Sendable, Equatable {
    public var sub: String
    public var epoch: String
    public var base: Int64
    public var rev: Int64
    public var ops: [ScreenOp]?
    public var reset: Bool?
    public var marks: ScreenMarks?
}

public struct RowsRequest: Codable, Sendable, Equatable {
    public var sub: String
    public var list: String
    public var before: String?
    public var after: String?
    public var ids: [String]?
    public var have: [String: String]?
    public var count: Int?

    public init(sub: String, list: String, before: String? = nil, after: String? = nil, ids: [String]? = nil, have: [String: String]? = nil, count: Int? = nil) {
        self.sub = sub
        self.list = list
        self.before = before
        self.after = after
        self.ids = ids
        self.have = have
        self.count = count
    }
}

public struct RowsAnswer: Codable, Sendable, Equatable {
    public var rev: Int64
    public var rows: [JSONValue]
    public var ids: [String]?
    public var marks: [String: String]?
    public var gone: [String]?
    public var start: Bool?
    public var end: Bool?
}

public struct ReadRequest: Codable, Sendable, Equatable {
    public struct Screen: Codable, Sendable, Equatable {
        public var route: String
        public var params: [String: String]?
        public var have: ScreenHave?

        public init(route: String, params: [String: String]? = nil, have: ScreenHave? = nil) {
            self.route = route
            self.params = params
            self.have = have
        }
    }

    public var workspace: String
    public var env: ScreenEnv
    public var caps: ScreenCaps?
    public var screens: [Screen]

    public init(workspace: String, env: ScreenEnv, caps: ScreenCaps? = nil, screens: [Screen]) {
        self.workspace = workspace
        self.env = env
        self.caps = caps
        self.screens = screens
    }
}

public struct ReadAnswer: Codable, Sendable, Equatable {
    public struct Screen: Codable, Sendable, Equatable {
        public var rev: Int64
        public var same: Bool?
        public var ops: [ScreenOp]?
        public var reset: JSONValue?
        public var gone: Bool?
        public var large: Bool?
        public var marks: ScreenMarks?
    }

    public var screens: [Screen]
    public var next: Int?
}

public struct BlobRequest: Codable, Sendable, Equatable {
    public var sub: String
    public var ref: String
    public var offset: Int64?

    public init(sub: String, ref: String, offset: Int64? = nil) {
        self.sub = sub
        self.ref = ref
        self.offset = offset
    }
}

public struct BlobAnswer: Codable, Sendable, Equatable {
    public var data: Data
    public var size: Int64
    public var type: String?
}

public struct BlobPutRequest: Codable, Sendable, Equatable {
    public var id: String
    public var size: Int64
    public var offset: Int64
    public var data: Data

    public init(id: String, size: Int64, offset: Int64, data: Data) {
        self.id = id
        self.size = size
        self.offset = offset
        self.data = data
    }
}

public struct BlobPutAnswer: Codable, Sendable, Equatable {
    public var next: Int64
    public var ref: String?
}

public struct ScreenAct: Codable, Sendable, Equatable {
    public var workspace: String
    public var route: String
    public var params: [String: String]?
    public var node: String
    public var action: String
    public var item: String?
    public var value: JSONValue?
    public var state: JSONValue?
    public var seen: String?
    public var requestId: String

    public init(workspace: String, route: String, params: [String: String]? = nil, node: String, action: String, item: String? = nil, value: JSONValue? = nil, state: JSONValue? = nil, seen: String? = nil, requestId: String) {
        self.workspace = workspace
        self.route = route
        self.params = params
        self.node = node
        self.action = action
        self.item = item
        self.value = value
        self.state = state
        self.seen = seen
        self.requestId = requestId
    }
}

public struct ScreenNav: Codable, Sendable, Equatable {
    public struct Target: Codable, Sendable, Equatable {
        public var route: String
        public var params: [String: String]?
    }

    public var push: Target?
    public var replace: Target?
    public var pop: Bool?
}

public struct ScreenActed: Codable, Sendable, Equatable {
    public var ok: Bool
    public var nav: ScreenNav?
    public var offered: Bool?
    public var code: String?
    public var message: String?
    public var current: JSONValue?

    public init(ok: Bool, nav: ScreenNav? = nil, offered: Bool? = nil, code: String? = nil, message: String? = nil, current: JSONValue? = nil) {
        self.ok = ok
        self.nav = nav
        self.offered = offered
        self.code = code
        self.message = message
        self.current = current
    }
}

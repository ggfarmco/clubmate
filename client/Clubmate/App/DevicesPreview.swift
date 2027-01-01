#if DEBUG
import Foundation
import CryptoKit
import SwiftUI

import ClubmateClient
import ClubmateKit

enum DevicesPreview {
    static let state: String? = {
        let arguments = CommandLine.arguments
        guard let index = arguments.firstIndex(of: "--devices-preview") else { return nil }
        return arguments.indices.contains(index + 1) ? arguments[index + 1] : "devices"
    }()

    @MainActor
    static func model(_ state: String) -> RemoteDevicesModel {
        let now = Date()
        let identity = Identity()
        if ["phone", "waiting", "retry", "denied", "nokey"].contains(state) { identity.access = state }
        if state == "expired-phone" { identity.access = "phone" }
        if state == "off" { identity.enabled = false }
        return RemoteDevicesModel(
            run: { invocation in
                if state == "unavailable" { return .failure(.rpc(code: -32000, message: #"unknown command: "\#(invocation.id)""#)) }
                if let colour = invocation.args["colour"]?.stringValue { identity.colour = colour }
                if let enabled = invocation.args["enabled"]?.boolValue, invocation.id == "remote.set-title-bar-colour" { identity.titleBar = enabled }
                if invocation.id == "remote.enable" { identity.enabled = invocation.args["enabled"]?.boolValue ?? true }
                if ["remote.invite", "remote.recover"].contains(invocation.id) {
                    identity.codes += 1
                    try? await Task.sleep(for: .milliseconds(300))
                    if state == "expired-failed", identity.codes > 1 { return .failure(.rpc(code: -32000, message: "the core did not answer")) }
                }
                if invocation.id == "remote.reset" { identity.access = "ready" }
                if invocation.id == "remote.recover", identity.access == "phone" { identity.access = "waiting" }
                if invocation.id == "remote.cancel-invite", identity.access == "waiting" { identity.access = "phone" }
                if let on = invocation.args["on"]?.boolValue, invocation.id == "remote.set-tunnel" { identity.tunnelOn = on }
                guard let text = replies(state, now: now, identity: identity)[invocation.id] else { return .success(.null) }
                return .success((try? JSONDecoder().decode(JSONValue.self, from: Data(text.utf8))) ?? .null)
            },
            confirm: { ask in await Confirmation.ask(ask.message, detail: ask.detail, action: ask.action, destructive: ask.destructive) }
        )
    }

    @MainActor
    private final class Identity {
        var colour = "blue"
        var titleBar = true
        var tunnelOn: Bool?
        var enabled = true
        var access = "ready"
        var codes = 0
    }

    @MainActor
    private static func relay(_ state: String, identity: Identity) -> String {
        guard state.hasPrefix("relay-") else { return "" }
        let state = state == "relay-pairing" || state == "relay-tailscale-off" ? "relay-connected" : state
        let on = identity.tunnelOn ?? (state != "relay-off")
        let shown = on ? (state == "relay-off" ? "relay-connected" : state) : "relay-off"
        let url = "https://clubmate-push.exe.xyz"
        switch shown {
        case "relay-signing-up":
            return #","relay":{"mode":"auto","url":"\#(url)","state":"signing-up","detail":"Signing up to the Clubmate relay"},"tunnel":{"on":true,"url":"\#(url)","connected":false,"error":"","channels":0,"state":"connecting","detail":"Connecting"},"pairReady":true,"pairHint":"""#
        case "relay-connected":
            return #","relay":{"mode":"manual","url":"https://relay.example.com","state":"ready","detail":"Ready"},"tunnel":{"on":true,"url":"https://relay.example.com","connected":true,"error":"","channels":1,"state":"connected","detail":"Connected through relay.example.com"},"pairReady":true,"pairHint":"""#
        case "relay-error":
            return #","relay":{"mode":"auto","url":"\#(url)","state":"error","detail":"This Mac is blocked by the relay"},"tunnel":{"on":true,"url":"\#(url)","connected":false,"error":"relay sign-up refused: 403","channels":0,"state":"error","detail":"Relay unreachable, trying again"},"pairReady":false,"pairHint":"Start Tailscale on this Mac, or wait until the relay path connects.""#
        default:
            // The relay can refuse this Mac while the switch is off.
            let relay = state == "relay-error" ? #""state":"error","detail":"This Mac is blocked by the relay""# : #""state":"ready","detail":"Ready""#
            return #","relay":{"mode":"auto","url":"\#(url)",\#(relay)},"tunnel":{"on":false,"url":"\#(url)","connected":false,"error":"","channels":0,"state":"off","detail":"Off"},"pairReady":true,"pairHint":"""#
        }
    }

    @MainActor
    private static func replies(_ state: String, now: Date, identity: Identity) -> [String: String] {
        let others = #"[{"name":"MacBook Pro","colour":"magenta","devices":["Robin’s iPhone"]},{"name":"MacBook Air","colour":"graphite","devices":["Robin’s iPhone"]}]"#
        let route = state == "relay-tailscale-off" ? #""via":"relay","host":"""# : #""via":"tailscale","host":"mac-studio.tail1234.ts.net""#
        let companion = #","companion":{"state":"\#(state == "empty" ? "unpaired" : "dismissed")",\#(route)}"#
        let fields = #""computer":{"id":"cmp_3f9a1c","name":"Mac Studio","colour":"\#(identity.colour)"},"titleBarColour":\#(identity.titleBar),"otherMacs":\#(others),"titleDot":\#(identity.titleBar)"# + relay(state, identity: identity) + companion + #","systemName":"Mac Studio","https":"\#(state == "relay-off" ? "" : "https://clubmate.example.com")","access":{"state":"\#(identity.access)","detail":"\#(identity.access == "retry" ? "the core did not answer" : identity.access == "denied" ? "the proof of this computer does not match" : "")"}"#
        let relayOn = identity.tunnelOn ?? true
        let stopped = relayOn
            ? #""tailnet":{"state":"off","severity":"note","detail":"Tailscale is stopped on this Mac. Phones connect through the relay."}"#
            : #""tailnet":{"state":"off","severity":"error","detail":"Tailscale is stopped on this Mac."}"#
        let listening = switch state {
        case "relay-error":
            #"{"enabled":true,"port":47621,"listening":[],"hosts":[],"error":"Tailscale is stopped on this Mac","tailnet":{"state":"off","severity":"error","detail":"Tailscale is stopped on this Mac."},\#(fields)}"#
        case "relay-tailscale-off":
            #"{"enabled":true,"port":47621,"listening":[],"hosts":[],"error":"Tailscale is stopped on this Mac",\#(stopped),\#(fields)}"#
        default:
            #"{"enabled":\#(identity.enabled),"port":47621,"listening":["100.101.1.2:47621","[fd7a:115c:a1e0::1]:47621"],"hosts":["mac-studio.tail1234.ts.net","100.101.1.2","fd7a:115c:a1e0::1"],"error":"","tailnet":{"state":"ok","severity":"ok","detail":"Listening on mac-studio.tail1234.ts.net:47621"},\#(fields)}"#
        }
        let expires = now.addingTimeInterval(state.hasPrefix("expired") && identity.codes == 1 ? -1 : 287).formatted(.iso8601)
        let link = link(now)
        let invite = #"{"link":"\#(link)","code":"K7Q2M4XJ9P3RT6WZB5N8C2D4F6H8J2L4","expiresAt":"\#(expires)","relay":false}"#
        let recover = identity.access == "ready"
            ? #"{"link":"clubmate://recover?id=cmp_3f9a1c&k=\#(key)"}"#
            : #"{"link":"clubmate://witness?c=J2QK7M4T9XWB&h=100.101.1.2&p=51234","expiresAt":"\#(expires)"}"#
        return [
            "remote.status": listening,
            "remote.devices": devices(state, now: now),
            "remote.enable": listening,
            "remote.invite": invite,
            "remote.recover": recover,
            "remote.verify": listening,
            "remote.reset": listening,
            "remote.set-colour": listening,
            "remote.set-name": listening,
            "remote.set-title-bar-colour": listening,
            "remote.set-tunnel": listening,
            "remote.tunnel-rotate": listening,
        ]
    }

    private static let key = Tunnel.encodeKey(Curve25519.KeyAgreement.PrivateKey().publicKey.rawRepresentation)

    static func link(_ now: Date = .now, computer: String = "cmp_3f9a1c", name: String = "Mac%20Studio", version: Int = OwnerInvitation.currentVersion, life: Double = 287) -> String {
        "clubmate://pair?v=\(version)&c=K7Q2M4XJ9P3RT6WZB5N8C2D4F6H8J2L4&h=mac-studio.tail1234.ts.net&h=100.101.1.2&p=47621&id=\(computer)&n=\(name)&e=\(Int(now.timeIntervalSince1970 + life))&k=\(key)"
    }

    @MainActor
    static func connecting(_ state: String) -> Connecting {
        var used: [UsedComputer] = switch state {
        case "empty", "join", "used", "slow", "old-app", "old-computer": []
        case "lost": [
            UsedComputer(id: "cmp_server", name: "Build server", presence: "Access revoked", tone: .bad, trouble: "Connect this Mac to Build server again with a new invitation.", needsInvitation: true),
            UsedComputer(id: "cmp_away", name: "Studio Mac of the Extremely Long Computer Name That Never Ends", presence: "Last seen 09:12", trouble: "Tailscale is off. Turn on Tailscale on this Mac."),
        ]
        default: [UsedComputer(id: "cmp_server", name: "Build server", presence: "Connected", tone: .good)]
        }
        let connecting = Connecting(source: ConnectionsSource(
            own: { "cmp_3f9a1c" },
            paired: { [] },
            used: { used },
            connect: { link, _ in
                try await Task.sleep(for: .milliseconds(state == "slow" ? 60_000 : 200))
                switch state {
                case "used": throw AdmissionProblem.used
                case "old-app": throw LinkFailure.appTooOld
                case "old-computer": throw LinkFailure.computerTooOld
                default: used.append(UsedComputer(id: link.computerID, name: link.computerName, presence: "Connected", tone: .good))
                }
            },
            disconnect: { computer in
                if await Confirmation.ask("Disconnect this Mac from \(computer.name)?", detail: "shop-api and shop-web will disappear from this Mac. Both stay on \(computer.name). Your other devices stay connected.", action: "Disconnect", destructive: true) { used.removeAll { $0.id == computer.id } }
            }
        ))
        switch state {
        case "join": connecting.open(link(computer: "cmp_server", name: "Build%20server"))
        case "expired-link": connecting.open(link(computer: "cmp_server", name: "Build%20server", life: -5))
        case "used", "slow", "old-app", "old-computer":
            connecting.open(link(computer: "cmp_server", name: "Build%20server"))
            connecting.connect()
        default: break
        }
        return connecting
    }

    private static func devices(_ state: String, now: Date) -> String {
        func device(_ id: String, _ name: String, _ model: String, paired: Double, seen: Double?, connected: Bool, person: String = "", role: String = "") -> String {
            let pairedAt = now.addingTimeInterval(-paired).formatted(.iso8601)
            let lastSeen = seen.map { #","lastSeen":"\#(now.addingTimeInterval(-$0).formatted(.iso8601))""# } ?? ""
            let whose = person.isEmpty ? "" : #","person":"\#(person)","role":"\#(role)""#
            return #"{"id":"\#(id)","name":"\#(name)","model":"\#(model)","pairedAt":"\#(pairedAt)"\#(lastSeen),"connected":\#(connected)\#(whose)}"#
        }
        switch state {
        case "empty", "join", "used", "slow", "old-app", "old-computer":
            return "[]"
        case "many":
            return "[" + (0..<84).map { device("d\($0)", "Test iPhone \($0)", "iPhone", paired: Double($0) * 3600, seen: Double($0) * 600, connected: $0 % 7 == 0) }.joined(separator: ",") + "]"
        default:
            return "[" + [
                device("d1", "Robin’s iPhone", "iPhone", paired: 86_400 * 2, seen: nil, connected: true),
                device("d2", "iPad Pro of the Extremely Long Device Name That Never Ends Anywhere Soon", "iPad", paired: 86_400 * 9, seen: 3 * 3600, connected: false),
                device("d4", "Vasya’s iPhone", "iPhone", paired: 86_400 * 12, seen: 7200, connected: false, person: "Vasya", role: "Developer"),
                device("d3", "Old Phone", "iPhone", paired: 86_400 * 40, seen: nil, connected: false),
            ].joined(separator: ",") + "]"
        }
    }
}

struct DevicesPreviewView: View {
    let state: String

    @Environment(AppModel.self) private var app
    @Environment(\.openWindow) private var openWindow
    @Environment(\.openSettings) private var openSettings
    @State private var model: RemoteDevicesModel
    @State private var connecting: Connecting
    @State private var plugins = SettingsPlugins()
    @State private var navigator = SettingsNavigator(SettingsRequest(.phone))

    init(state: String) {
        self.state = state
        _model = State(initialValue: DevicesPreview.model(state))
        _connecting = State(initialValue: DevicesPreview.connecting(state))
    }

    var body: some View {
        Group {
            if state == "settings" {
                Text("Settings opened").task {
                    app.launch(openWindow)
                    openSettings()
                }
            } else {
                DevicesSettings(model: model, connecting: connecting, plugins: plugins, blocked: state == "offline" ? "Can't change these settings — this Mac is offline" : nil)
                    .environment(navigator)
                    .environment(\.nativeSettings, SettingsNativeFacts.phone(model, computers: connecting.source.used().count))
                    .task { await model.load() }
            }
        }
        .frame(width: SettingsMetrics.window.width - 200, height: SettingsMetrics.window.height)
        .task {
            guard state == "pairing" || state == "expired" || state == "relay-pairing" else { return }
            try? await Task.sleep(for: .milliseconds(300))
            await model.pair()
        }
    }
}
#endif

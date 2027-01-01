import SwiftUI

import ClubmateKit
import ClubmateShared

/// All choices come from the same cached New screen as the first message.
struct NewSessionOptions: View {
    let node: SDUINode
    @Binding var choices: [String: String]

    private typealias Row = [String: JSONValue]

    private struct Place {
        let item: PickerItem
        let root: String
        var branch: String?
        var refusal: String?
    }

    @State private var picker: FuzzyPickerModel?
    @Environment(AppModel.self) private var app: AppModel?
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.theme) private var theme

    private static let pickerWidth: CGFloat = 420
    private static let settings = ["model", "mode", "effort"]
    private static let pickerHint = "Worktree or branch. ⌘↩ makes a branch with the typed name"

    private func rows(_ value: JSONValue?) -> [Row] {
        value?.arrayValue?.compactMap(\.objectValue) ?? []
    }

    private var root: String { choices["root"] ?? node.string("root") ?? "" }
    private var agent: String { choices["agent"] ?? node.string("agent") ?? "" }
    private var places: Row { node.props["places"]?.objectValue ?? [:] }
    private var worktrees: [Row] { rows(places["worktrees"]) }
    private var worktree: Row? { worktrees.first { $0["path"]?.stringValue == root } }
    private var repo: String { worktree?["repo"]?.stringValue ?? root }
    private func place(_ path: String) -> String {
        app?.hosts.host(dispatch.workspaceID)?.showsPaths == true ? path : (path as NSString).lastPathComponent
    }

    private var agents: [Row] { rows(node.props["agents"]?.objectValue?[repo]) }
    private var current: Row? { agents.first { $0["agent"]?.stringValue == agent } }

    var body: some View {
        FlowLayout(spacing: theme.spacing.m, rowSpacing: theme.spacing.xs) {
            placeButton
            agentMenu
            ForEach(Self.settings, id: \.self) { key in
                let values = rows(current?[key + "s"])
                if !values.isEmpty { settingMenu(key, values) }
            }
        }
        .font(theme.uiSmall)
        .lineLimit(1)
    }

    private var placeButton: some View {
        let folder = (root as NSString).lastPathComponent
        let text = choices["branch"] ?? folder
        return Button {
            picker = FuzzyPickerModel(placeholder: "Worktree or branch", debounce: .zero) { .success(found($0).map(\.item)) }
        } label: {
            ChipLabel(text: text, arrow: true)
        }
        .buttonStyle(.plain)
        .help(choices["branch"].map { "New worktree of \($0) in \(place(root))" } ?? place(root))
        .accessibilityLabel("Worktree: \(text)")
        .popover(isPresented: Binding(get: { picker != nil }, set: { if !$0 { picker = nil } }), arrowEdge: .bottom) {
            if let picker {
                FuzzyPickerList(model: picker, choose: { choose($0, query: picker.query) }, alternate: createBranch) { self.picker = nil }
                    .help(Self.pickerHint)
                    .frame(width: Self.pickerWidth)
                    .background(theme.surface3)
                    .environment(\.theme, theme)
            }
        }
        .testNode("new.place", role: "button", label: text)
    }

    private var agentMenu: some View {
        let label = current?["label"]?.stringValue ?? agent
        return Menu {
            ForEach(agents.indices, id: \.self) { index in
                let row = agents[index]
                if let id = row["agent"]?.stringValue {
                    let reason = row["blocked"]?.stringValue
                    Toggle([row["label"]?.stringValue ?? id, reason].compactMap { $0 }.joined(separator: " · "), isOn: Binding(get: { id == agent }, set: { _ in
                        choices = choices.filter { ["root", "branch"].contains($0.key) }.merging(["agent": id]) { $1 }
                    }))
                    .disabled(reason != nil)
                }
            }
        } label: {
            ChipLabel(text: label, arrow: true)
        }
        .chipMenu(title: "Agent", text: label)
        .testMenu("new.agent", agents.map { LayoutMenuItem(title: $0["label"]?.stringValue ?? "", checked: $0["agent"]?.stringValue == agent) })
    }

    private func settingMenu(_ key: String, _ values: [Row]) -> some View {
        let title = key.capitalized
        let text = choices[key].map { chosen in values.first { $0["value"]?.stringValue == chosen }?["label"]?.stringValue ?? chosen }
        return Menu {
            Toggle("Default", isOn: Binding(get: { choices[key] == nil }, set: { _ in choices[key] = nil }))
            ForEach(values.indices, id: \.self) { index in
                if let value = values[index]["value"]?.stringValue {
                    Toggle(values[index]["label"]?.stringValue ?? value, isOn: Binding(get: { choices[key] == value }, set: { _ in choices[key] = value }))
                }
            }
        } label: {
            ChipLabel(text: text ?? title, arrow: true)
        }
        .chipMenu(title: title, text: text ?? "Default")
        .testMenu("new.\(key)", [LayoutMenuItem(title: "Default", checked: choices[key] == nil)] + values.map {
            LayoutMenuItem(title: $0["label"]?.stringValue ?? "", checked: $0["value"]?.stringValue == choices[key])
        })
    }

    // MARK: Places

    private func found(_ query: String) -> [Place] {
        // Rank each group alone, so that a group keeps one header.
        let ranked = [folders, trees, branches].flatMap { FuzzyRank.rank($0, query: query, text: \.item.label) }
        let name = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard creates(name), !branches.contains(where: { $0.branch == name }) else { return ranked }
        return ranked + [Place(item: PickerItem(id: "new", label: "New branch \(name)", section: "New"), root: repo, branch: name)]
    }

    private var folders: [Place] {
        let known = Set(worktrees.compactMap { $0["path"]?.stringValue })
        return (node.props["folders"]?.arrayValue?.compactMap(\.stringValue) ?? []).filter { !known.contains($0) }.map { path in
            let name = (path as NSString).lastPathComponent
            return Place(item: PickerItem(id: "folder:" + path, label: name, detail: place(path) == name ? "" : (path as NSString).abbreviatingWithTildeInPath, checked: chosen(path), section: "Folders"), root: path)
        }
    }

    private var trees: [Place] {
        let repos = rows(places["repos"])
        return worktrees.compactMap { row in
            guard let path = row["path"]?.stringValue else { return nil }
            let missing = row["missing"]?.boolValue == true
            let section = repos.first { $0["repo"] == row["repo"] }?["label"]?.stringValue ?? "Worktrees"
            let item = PickerItem(id: "tree:" + path, label: row["label"]?.stringValue ?? place(path), detail: row["word"]?.stringValue ?? "", checked: chosen(path), section: section, faint: missing)
            return Place(item: item, root: path, refusal: missing ? row["reason"]?.stringValue ?? "The folder is gone." : nil)
        }
    }

    private var branches: [Place] {
        rows(places["branches"]).filter { $0["repo"]?.stringValue == repo }.compactMap { row in
            guard let name = row["name"]?.stringValue else { return nil }
            return Place(item: PickerItem(id: "branch:" + name, label: name, detail: row["word"]?.stringValue ?? "", checked: choices["branch"] == name, section: "Branches"), root: repo, branch: name)
        }
    }

    private func chosen(_ path: String) -> Bool { choices["branch"] == nil && path == root }

    private func creates(_ name: String) -> Bool {
        !name.isEmpty && rows(places["repos"]).contains { $0["repo"]?.stringValue == repo }
    }

    private func choose(_ item: PickerItem, query: String) {
        guard let place = found(query).first(where: { $0.item.id == item.id }) else { return }
        if let refusal = place.refusal {
            dispatch.banner?.show(refusal)
            return
        }
        select(place.root, branch: place.branch)
    }

    private func createBranch(_ query: String) {
        let name = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard creates(name) else { return }
        select(repo, branch: name)
        picker = nil
    }

    private func select(_ path: String, branch: String?) {
        // One write: a second one after an await reads the old choices.
        choices = ["root": path, "agent": agent].merging(branch.map { ["branch": $0] } ?? [:]) { $1 }
    }
}

import SwiftUI
import ClubmateClient
import ClubmateProtocol
import CompanionKit

struct MaterialsView: View {
    let parent: ScreenSeat
    let session: String
    let close: (String?) -> Void
    @State private var seat: ScreenSeat

    init(parent: ScreenSeat, session: String, close: @escaping (String?) -> Void) {
        self.parent = parent
        self.session = session
        self.close = close
        _seat = State(initialValue: ScreenSeat(parent.screens))
    }

    @State private var expanded: Set<MaterialSection> = []

    @ViewBuilder private func section(_ group: MaterialSection, items: [SDUIMaterial], tree: SDUINode) -> some View {
        let rows = items.filter { $0.section == group }
        if !rows.isEmpty {
            Section {
                ForEach(rows.prefix(expanded.contains(group) ? rows.count : group.previewCount)) { item in
                    let anchor = tree.props["anchors"]?[item.id]?.stringValue
                    let off = tree.items().first { $0.id == item.id }?.disabled == true
                    Button {
                        seat.send("materials", "select", .string(item.id))
                    } label: {
                        MaterialRow(item: item, off: off)
                    }
                    .disabled(off)
                    .contextMenu {
                        if group != .decisions, let anchor {
                            Button("Show in chat", systemImage: "bubble.left") { close(anchor) }
                        }
                    }
                }
                if !expanded.contains(group), rows.count > group.previewCount {
                    Button("Show \(rows.count - group.previewCount) more") { expanded.insert(group) }
                }
            } header: {
                Text("\(group.rawValue) · \(rows.count)").textCase(nil)
            }
        }
    }

    var body: some View {
        NavigationStack {
            Group {
                if let tree = seat.drawn?.tree {
                    let items = tree.props["materials"]?.arrayValue?.compactMap(SDUIMaterial.init) ?? []
                    List {
                        ForEach(MaterialSection.allCases, id: \.self) { group in
                            section(group, items: items, tree: tree)
                        }
                    }
                    .overlay { if items.isEmpty { ContentUnavailableView("No Materials", systemImage: "doc") } }
                } else if let problem = seat.model?.refusal {
                    Text(problem)
                } else if seat.screens.computer.line == nil {
                    ContentUnavailableView("Materials unavailable", systemImage: "wifi.slash")
                } else { ProgressView() }
            }
            .navigationTitle("Materials")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { Button("Done") { close(nil) } }
        }
        .frame(idealWidth: 400, idealHeight: 540)
        .modifier(ScreenAsks(seat: seat))
        .onAppear {
            seat.isVisible = true
            seat.move = { move in close(nil); parent.move?(move) }
            seat.open(ScreenRef(workspace: parent.screens.ref, route: "agents.materials", params: ["session": session]))
        }
        .onChange(of: seat.material) { _, value in if let value { close(value) } }
        .onChange(of: seat.sheet) { _, ref in if let ref { close(nil); parent.sheet = ref } }
        .onDisappear {
            seat.isVisible = false
            seat.close()
        }
    }
}

private struct MaterialRow: View {
    let item: SDUIMaterial
    let off: Bool

    private var caption: String {
        if let gone = item.gone { return gone }
        return [item.detail, item.waits ? "" : item.time(now: .now) ?? ""].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    var body: some View {
        HStack(spacing: 12) {
            RowIcon(systemImage: item.section == .decisions ? "checkmark" : "doc", tint: item.waits ? .onWarning : nil, fill: item.waits ? .warning : nil)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                Text(item.title)
                    .foregroundStyle(item.gone == nil && !off ? Color.primary : Color.captionInk)
                    .lineLimit(2)
                if !caption.isEmpty {
                    Text(caption)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(2)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if !off { RowChevron(always: true) }
        }
        .contentShape(.rect)
    }
}

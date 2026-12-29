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

    @ViewBuilder private func section(_ group: MaterialSection, items: [SDUIItem], tree: SDUINode) -> some View {
        let rows = items.filter { MaterialSection(waiting: $0.strong, decision: $0.caption == "decision") == group }
        if !rows.isEmpty {
            Section {
                ForEach(rows.prefix(expanded.contains(group) ? rows.count : group.previewCount)) { item in
                    let anchor = tree.props["anchors"]?[item.id]?.stringValue
                    Button {
                        seat.send("materials", "select", .string(item.id))
                    } label: {
                        VStack(alignment: .leading, spacing: 4) {
                            Text(item.label).foregroundStyle(.primary)
                            if let detail = item.detail { Text(detail).font(.footnote).foregroundStyle(Color.captionInk) }
                        }
                    }
                    .disabled(item.disabled)
                    .contextMenu {
                        if item.caption == "document", let anchor {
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
                    let items = tree.items()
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

import SwiftUI

import CompanionKit

struct AskNode: View {
    let node: SDUINode
    let context: SDUIContext

    @State private var own = SDUIFormState()
    @Environment(\.askForm) private var shared
    @Environment(SDUISends.self) private var sends: SDUISends?

    var body: some View {
        if let form = node.askForm {
            let split = form.footSplit
            let state = shared ?? own
            VStack(alignment: .leading, spacing: 16) {
                FormNode(node: SDUINode(type: form.type, id: form.id, props: form.props, children: split.rest), context: context, shared: state)
                if shared == nil {
                    ActionRow(buttons: split.buttons, context: context, spread: true)
                        .environment(\.sduiForm, state)
                }
            }
            .environment(\.choiceTiles, true)
            .onChange(of: sends?.answered) { _, answered in
                if let id = node.id, answered?.first == id { state.clear() }
            }
        }
    }
}

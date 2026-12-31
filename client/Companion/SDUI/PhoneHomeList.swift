import SwiftUI

struct CountHeader: View {
    let title: String
    let count: String?

    var body: some View {
        HStack {
            Text(title)
            Spacer()
            if let count { Text(count).monospacedDigit() }
        }
    }
}

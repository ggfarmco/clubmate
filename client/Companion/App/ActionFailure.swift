import SwiftUI

import CompanionKit

@MainActor
func attempt(_ failure: Binding<String?>, _ action: @escaping @MainActor () async throws -> Void) {
    Task {
        do {
            try await action()
        } catch {
            failure.wrappedValue = (error as? RemoteError)?.message ?? error.localizedDescription
        }
    }
}

extension View {
    func actionFailure(_ failure: Binding<String?>) -> some View {
        alert("Something Went Wrong", isPresented: Binding(get: { failure.wrappedValue != nil }, set: { if !$0 { failure.wrappedValue = nil } })) {
            Button("OK") { failure.wrappedValue = nil }
        } message: {
            Text(failure.wrappedValue ?? "")
        }
    }
}

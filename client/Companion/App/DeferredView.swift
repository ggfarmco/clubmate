import SwiftUI

struct DeferredView<Content: View>: View {
    let content: () -> Content

    init(@ViewBuilder content: @escaping () -> Content) {
        self.content = content
    }

    var body: AnyView {
        AnyView(content())
    }
}

enum StackBudget {
    static let limit: UInt = 768 * 1024

    static func check(_ place: String) {
        #if DEBUG
        guard Thread.isMainThread else { return }
        var probe = 0
        let base = UInt(bitPattern: pthread_get_stackaddr_np(pthread_self()))
        let used = withUnsafeMutablePointer(to: &probe) { base - UInt(bitPattern: $0) }
        assert(used < limit, "\(place) runs with \(used / 1024) KB of the main thread's stack in use; an iPhone's main thread has 1 MB")
        #endif
    }
}

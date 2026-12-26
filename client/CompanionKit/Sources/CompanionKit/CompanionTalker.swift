import Foundation

enum CompanionTalker {
    static func answers(_ client: RemoteClient) async -> Bool {
        guard (try? await client.hello(quick: true)) != nil else { return false }
        return (try? await firstLine(client, timeout: ConnectionCheck.streamTimeout).get()) == true
    }

    private static func firstLine(_ client: RemoteClient, timeout: Duration) async -> Result<Bool, any Error> {
        await withTaskGroup(of: Result<Bool, any Error>?.self) { group in
            group.addTask {
                do {
                    for try await item in try await client.events(after: nil, probe: true) where item == .alive {
                        return .success(true)
                    }
                    return .success(false)
                } catch {
                    return .failure(error)
                }
            }
            group.addTask {
                try? await Task.sleep(for: timeout)
                return nil
            }
            let first = await group.next() ?? nil
            group.cancelAll()
            return first ?? .success(false)
        }
    }
}

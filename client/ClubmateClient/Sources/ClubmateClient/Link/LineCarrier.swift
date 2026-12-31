import Foundation

protocol LineCarrier: Sendable {
    var incoming: AsyncThrowingStream<Data, any Error> { get }
    var hostKey: Data? { get }

    func send(_ bytes: Data) async throws
    func close()
}

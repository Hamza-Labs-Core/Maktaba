import Foundation

/// Plays a home's short clip (the Remote's review words, `/stream/clip/…?sig=`) through a
/// loopback `StreamProxy`. AVPlayer's own loads don't go through the pinned session, so at the
/// home's own address, whose certificate only the pinned CA vouches for (story 35.17), a clip
/// handed to AVPlayer as it is would be refused; through the proxy it reaches the home over
/// `PinnedTrust` like every other stream. One proxy serves a screen's clips until `stop`.
@MainActor
public final class ClipProxy {
    private var proxy: StreamProxy?
    private let make: (APIClient) throws -> StreamProxy

    public convenience init() {
        self.init { try StreamProxy(client: $0) }
    }

    init(make: @escaping (APIClient) throws -> StreamProxy) {
        self.make = make
    }

    /// `url` through the proxy, nil when the proxy could not start or does not serve it.
    public func local(_ url: URL, client: APIClient) async -> URL? {
        do {
            let p = try proxy ?? make(client)
            proxy = p
            try await p.start()
            return p.local(url)
        } catch {
            return nil
        }
    }

    /// Stops the proxy (a later clip starts another).
    public func stop() {
        proxy?.stop()
        proxy = nil
    }
}

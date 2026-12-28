import Foundation

/// A signed-in user (`user` in the sign-in answer, `GET /api/auth/me`).
public struct User: Codable, Hashable, Sendable {
    public let id: String
    public let username: String
    public let isAdmin: Bool

    enum CodingKeys: String, CodingKey {
        case id, username
        case isAdmin = "is_admin"
    }
}

/// `GET /api/auth/me`: who is signed in, and the home's name for people (an admin renames
/// it in the web Settings; a home that does not say keeps the name the app has).
public struct Me: Decodable, Sendable {
    public let user: User
    public let homeName: String?
    /// The sign-in came through Maktaba Cloud with this link scope (`play`: watch only,
    /// `manage`); nil for a sign-in on the home itself.
    public let cloudScope: String?

    enum CodingKeys: String, CodingKey {
        case homeName = "home_name"
        case cloudScope = "cloud_scope"
    }

    public init(from decoder: Decoder) throws {
        user = try User(from: decoder)
        let name = try decoder.container(keyedBy: CodingKeys.self)
            .decodeIfPresent(String.self, forKey: .homeName)?
            .trimmingCharacters(in: .whitespacesAndNewlines)
        homeName = name?.isEmpty == false ? name : nil
        let scope = try? decoder.container(keyedBy: CodingKeys.self).decodeIfPresent(String.self, forKey: .cloudScope)
        cloudScope = scope?.isEmpty == false ? scope : nil
    }
}

/// `POST /api/auth/login` and `/api/auth/refresh` for a native client (`X-Maktaba-Client:
/// native`): the tokens in the body, not cookies.
public struct AuthTokens: Codable, Sendable {
    public let accessToken: String
    public let refreshToken: String
    public let user: User?

    enum CodingKeys: String, CodingKey {
        case accessToken = "access_token"
        case refreshToken = "refresh_token"
        case user
    }
}

/// `GET /api/libraries`.
public struct Library: Codable, Identifiable, Hashable, Sendable {
    public let id: String
    public let name: String
    /// The folders it reads (an admin's view; nil when the home does not say).
    public let roots: [String]?
}

/// A video in `GET /api/videos` and `GET /api/videos/{id}`.
public struct Video: Codable, Identifiable, Hashable, Sendable {
    public let id: String
    public let libraryID: String
    public let filename: String
    public let title: String?
    public let description: String?
    public let durationSec: Double?
    /// Where this person stopped (`GET /api/videos/{id}` only).
    public let playbackState: PlaybackState?

    enum CodingKeys: String, CodingKey {
        case id, filename, title, description
        case libraryID = "library_id"
        case durationSec = "duration_sec"
        case playbackState = "playback_state"
    }

    /// What a person reads: the title, else the file's name without its extension.
    public var displayTitle: String { VideoTitle.of(title, filename) }
}

/// Where a person stopped watching a video.
public struct PlaybackState: Codable, Hashable, Sendable {
    public let positionSec: Double
    public let completed: Bool

    enum CodingKeys: String, CodingKey {
        case positionSec = "position_sec"
        case completed
    }
}

/// `GET /api/recommendations`: the home screen's rails.
struct Recommendations: Decodable, Sendable {
    let rails: [Rail]
}

/// One rail of the home screen. Its title is the app's to say, from `reasonKind`
/// (`continue_watching`, `for_you`, `from_library`, `newly_added`, `editor_picks`).
public struct Rail: Codable, Identifiable, Hashable, Sendable {
    public let id: String
    public let reasonKind: String
    public let items: [RailItem]

    enum CodingKeys: String, CodingKey {
        case id, items
        case reasonKind = "reason_kind"
    }
}

/// A video on a rail: its id, and where the person stopped (continue watching).
public struct RailItem: Codable, Identifiable, Hashable, Sendable {
    public var id: String { videoID }
    public let videoID: String
    public let positionSec: Double?
    public let durationSec: Double?

    enum CodingKeys: String, CodingKey {
        case videoID = "video_id"
        case positionSec = "position_sec"
        case durationSec = "duration_sec"
    }

    /// How much was watched, 0...1.
    public var progress: Double {
        guard let positionSec, let durationSec, durationSec > 0 else { return 0 }
        return min(max(positionSec / durationSec, 0), 1)
    }
}

/// `POST /api/pairing/device`: the code a TV shows until a signed-in person approves it
/// (on the web at `verifyPath`, or a phone), and the TV's own secret it asks with.
public struct DevicePairing: Codable, Sendable, Equatable {
    public let code: String
    public let deviceCode: String
    public internal(set) var expiresAt: Date
    public let verifyPath: String
    /// The whole approve page's address, when the home gives it (Epic 42: a home that
    /// knows its public address); the QR code holds it.
    public let verifyLink: String?
    public let interval: Int

    /// How long the home keeps a code (its `DeviceCodeTTL`).
    static let lifetime: TimeInterval = 600

    /// The code with an expiry this device's clock can count to. `expires_at` is the home's
    /// time: on a device whose clock is ahead a new code is over, or all but, as it comes, so
    /// it would never show and the home would be asked for another at once, over and over.
    /// Such a code gets its whole life from now; the home says when it is really over (410).
    /// Android's `DeviceSignIn` guards against such a clock too.
    func counted(from now: Date) -> DevicePairing {
        guard expiresAt.timeIntervalSince(now) < 10 else { return self }
        var p = self
        p.expiresAt = now.addingTimeInterval(Self.lifetime)
        return p
    }

    public enum State: Sendable, Equatable {
        /// Not approved yet; `lookedUp`: not yet, but a phone signed in on the home has
        /// read this code (the person is about to approve it).
        case waiting, lookedUp, approved, expired
    }

    enum CodingKeys: String, CodingKey {
        case code, interval
        case deviceCode = "device_code"
        case expiresAt = "expires_at"
        case verifyPath = "verify_path"
        case verifyLink = "verify_url"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        code = try c.decode(String.self, forKey: .code)
        deviceCode = try c.decode(String.self, forKey: .deviceCode)
        verifyPath = try c.decodeIfPresent(String.self, forKey: .verifyPath) ?? "/pair?code=\(code)"
        verifyLink = try c.decodeIfPresent(String.self, forKey: .verifyLink)
        interval = max(1, try c.decodeIfPresent(Int.self, forKey: .interval) ?? 2)
        let exp = try c.decode(String.self, forKey: .expiresAt)
        expiresAt = homeTime(exp) ?? .now.addingTimeInterval(600)
    }

    /// The page that approves it: `verify_url` when the home gives one, else
    /// `verify_path` on the address this device reached the home at (under its base path).
    public func verifyURL(home: URL) -> URL? {
        if let verifyLink, let u = URL(string: verifyLink), let s = u.scheme?.lowercased(), s == "http" || s == "https", u.host() != nil {
            return u
        }
        let base = home.path().hasSuffix("/") ? String(home.path().dropLast()) : home.path()
        guard var c = URLComponents(url: home, resolvingAgainstBaseURL: false),
              let rel = URLComponents(string: verifyPath) else { return nil }
        c.path = base + (rel.path.hasPrefix("/") ? rel.path : "/" + rel.path)
        c.percentEncodedQuery = rel.percentEncodedQuery
        c.fragment = nil
        return c.url
    }
}

/// `GET /api/pairing/device/{code}` (signed in): what is asking to be signed in with a
/// code, for the person to check before approving.
public struct PendingDevice: Decodable, Sendable, Equatable {
    public let code: String
    /// `player`, `remote`, `tv`, … (the asking app's `X-Maktaba-Client`).
    public let clientApp: String?
    public let platform: String?
    public let device: String?
    /// The name the device gave itself ("Living room").
    public let deviceLabel: String?
    public let expiresAt: Date?

    enum CodingKeys: String, CodingKey {
        case code, platform, device
        case clientApp = "client_app"
        case deviceLabel = "device_label"
        case expiresAt = "expires_at"
    }

    public init(code: String, clientApp: String? = nil, platform: String? = nil, device: String? = nil,
                deviceLabel: String? = nil, expiresAt: Date? = nil) {
        self.code = code
        self.clientApp = clientApp
        self.platform = platform
        self.device = device
        self.deviceLabel = deviceLabel
        self.expiresAt = expiresAt
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        code = try c.decode(String.self, forKey: .code)
        func text(_ k: CodingKeys) throws -> String? {
            try c.decodeIfPresent(String.self, forKey: k)?.trimmingCharacters(in: .whitespacesAndNewlines).nilIfEmpty
        }
        clientApp = try text(.clientApp)
        platform = try text(.platform)
        device = try text(.device)
        deviceLabel = try text(.deviceLabel)
        expiresAt = try text(.expiresAt).flatMap(homeTime)
    }
}

/// What a code is, when the person looks it up to approve it.
public enum DeviceLookup: Sendable, Equatable {
    /// A device is waiting for this code.
    case found(PendingDevice)
    /// No device is waiting for it (a wrong code, or it expired).
    case notFound
    /// A home from before this lookup: it cannot say what asks (it may still be approved).
    case unknownOnThisHome
}

/// A page of a list (`{"items": [...], "next": cursor}`).
public struct Page<Item: Decodable & Sendable>: Decodable, Sendable {
    public let items: [Item]
    public let next: String?
}

/// A rung of a stream session's `ladder`: a quality the home can transcode to.
public struct Rendition: Codable, Hashable, Sendable {
    public let height: Int
    public let width: Int
    public let bitrateKbps: Int
    public let codec: String?

    public init(height: Int, width: Int, bitrateKbps: Int, codec: String? = nil) {
        self.height = height
        self.width = width
        self.bitrateKbps = bitrateKbps
        self.codec = codec
    }

    enum CodingKeys: String, CodingKey {
        case height, width, codec
        case bitrateKbps = "bitrate_kbps"
    }
}

/// `POST /api/stream/sessions`: where the video plays from. `direct_url` is the file
/// itself; `manifest_url` an HLS playlist. Both are signed (`?sig=`, good until
/// `expires_at`) and relative to the home. The home's web port also wants a signed-in
/// caller on `/stream/` (`APIClient.playbackHeaders`).
public struct StreamSession: Codable, Sendable {
    public let sessionID: String
    public let mode: String
    public let manifestURL: String?
    public let directURL: String?
    public let expiresAt: String?
    /// The qualities a transcode can be capped to (nil or empty: none offered, as for direct
    /// play).
    public let ladder: [Rendition]?
    /// The quality this session plays at, when the home says.
    public let currentRendition: Rendition?
    /// Where in the video the stream's first segment is, in seconds (nil or 0: it has the whole
    /// video). A player cannot go to a place before it: the stream is opened again there.
    public let startSec: Double?
    /// Whether the home's streaming service sets the Quran's subtitles apart (nil: an older
    /// one, which does not). Ask `setsQuranApart`.
    public let quranMarked: Bool?
    /// The id of the call that opened the session (this app's `X-Request-Id`, not the
    /// home's answer; Epic 53 story 53.08): an HLS playlist's URL carries it as `rid`, so
    /// streaming's lines for the playback share the id of the API's.
    public var requestID: String?

    enum CodingKeys: String, CodingKey {
        case mode, ladder
        case sessionID = "session_id"
        case manifestURL = "manifest_url"
        case directURL = "direct_url"
        case expiresAt = "expires_at"
        case currentRendition = "current_rendition"
        case startSec = "start_sec"
        case quranMarked = "quran_marked"
    }

    /// Whether the Quran's cues are marked in what this session plays. A file played directly
    /// shows the subtitles inside it, which nobody marked.
    public var setsQuranApart: Bool { quranMarked == true && mode != "direct" && directURL == nil }

    /// When the signed URL stops working (nil: the home did not say).
    public var expires: Date? {
        expiresAt.flatMap(homeTime)
    }

    /// The URL the player opens, against the home's address. A home served under a base path
    /// (`https://example.com/maktaba`) that answers with a root path (`/stream/…`) is read
    /// under its base path; a path already under it is kept.
    public func playbackURL(home: URL) -> URL? {
        guard var path = directURL ?? manifestURL else { return nil }
        var base = home.path(percentEncoded: true)
        while base.hasSuffix("/") { base.removeLast() }
        if !base.isEmpty, path.hasPrefix("/"), !path.hasPrefix("//"), !path.hasPrefix(base + "/") {
            path = base + path
        }
        guard let url = URL(string: path, relativeTo: home)?.absoluteURL else { return nil }
        guard directURL == nil, let requestID, !requestID.isEmpty,
              var c = URLComponents(url: url, resolvingAgainstBaseURL: false),
              !(c.queryItems ?? []).contains(where: { $0.name == "rid" }) else { return url }
        c.queryItems = (c.queryItems ?? []) + [URLQueryItem(name: "rid", value: requestID)]
        return c.url ?? url
    }
}

/// A group of failed jobs in "Needs attention" (`GET /api/issues`).
public struct FailureGroup: Codable, Identifiable, Hashable, Sendable {
    public var id: String { "\(stage):\(cause)" }
    public let stage: String
    public let cause: String
    public let label: String
    public let count: Int
    /// "retry", "apply", "open_settings" or "show_workers".
    public let action: String
    public let sampleMessage: String?

    enum CodingKeys: String, CodingKey {
        case stage, cause, label, count, action
        case sampleMessage = "sample_message"
    }
}

public struct FailureGroups: Codable, Sendable {
    public let groups: [FailureGroup]
}

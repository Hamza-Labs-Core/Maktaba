import Foundation
import MaktabaKit

/// What the Apple TV says about its user's age (Epic 57 stories 57.04 and 57.11): nothing.
/// tvOS has no Declared Age Range, and Screen Time's film and TV limits are not read: App
/// Review rejects a build that links a Screen Time framework without the Family Controls
/// entitlement (tools/ci/tests/test_apple_screen_time.py keeps them out). The account's own
/// limit holds, and so does a device limit the home already keeps for this sign-in.
@MainActor
enum TVAgeSignal {
    /// The launch's source: a Debug build's `-maktaba-age-signal none::1000:400` (the UI
    /// tests' double: range, declaration, film ceiling, TV ceiling), or
    /// `-maktaba-age-signal device` for the system's own; a Debug build under the UI tests
    /// otherwise says nothing; else the device.
    static func source(arguments: [String] = CommandLine.arguments) -> any AgeSignalSource {
        #if DEBUG
        if let i = arguments.firstIndex(of: "-maktaba-age-signal"), i + 1 < arguments.count {
            let spec = arguments[i + 1]
            if spec == "device" { return AppleTVAgeSignal() }
            if let fixed = FixedAgeSignal(spec: spec) { return fixed }
        }
        if arguments.contains("-uitest-reset") { return FixedAgeSignal(.notAvailable) }
        #endif
        return AppleTVAgeSignal()
    }
}

/// The Apple TV's own answer: no age range and no rating limits.
@MainActor
final class AppleTVAgeSignal: AgeSignalSource {
    var region: String? { Locale.current.region?.identifier }

    /// tvOS has no Declared Age Range.
    func requestAgeRange() async -> AgeRangeAnswer { .notAvailable }

    func ratingCeilings() -> (movie: Int?, tv: Int?) { (nil, nil) }
}

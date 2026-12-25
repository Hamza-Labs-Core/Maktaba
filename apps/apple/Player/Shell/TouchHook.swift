#if DEBUG && os(iOS)
import os
import UIKit

/// Tells a UI test when the simulator lost one of its taps (#639).
///
/// XCTest makes a touch device for each synthesized tap. On a loaded CI runner the
/// simulator's `backboardd` sometimes registers that device twice ("already have a main
/// display digitizer" / "unknown digitizer"), the press and the lift land on different
/// copies, and the system cancels the touch. The app never sees the tap end, and the test
/// then fails on whatever the tap should have done. That assertion reads as an app bug.
///
/// Launched with `-maktaba-touch-hook`, the app watches every window's touches with a
/// recognizer that never recognizes and never blocks another (`TouchWatcher`), and counts
/// the touches the system cancelled since launch. A test asks over a Darwin notification
/// (`ask`), and the app answers with the count in the name (`answer(_:)`, one name per
/// count, "more" above `most`). `PlayerUITestCase.record(_:)` asks when a test fails and
/// puts the simulator's lost tap at the front of the failure. Each cancelled touch is also
/// in the app's log (the CI job keeps it). Like `TextSizeHook`: a Debug build's only, and
/// only with the flag. The Player's UI-test targets compile this file too.
///
/// It also logs each time the app's scene leaves or comes back to the front (`sceneNote`),
/// and how long each touch was held (`TouchWatcher.heldLine`, debug): a failing tap's line
/// says whether its touch reached the app at all, and whether it read as a long hold.
///
/// And `animationsWait` after the keyboard hid, it logs each animation still on a layer
/// (`animationsLine`, debug). Search's results sometimes never go idle after Return, though the
/// keyboard was hidden before they came in (#1739): this names what is still moving.
enum TouchHook {
    static let flag = "-maktaba-touch-hook"
    static let ask = "com.hamzalabs.maktaba.uitest.touches.ask"
    static let answerPrefix = "com.hamzalabs.maktaba.uitest.touches.cancelled."
    /// The highest count an answer names; above it the answer is "more".
    static let most = 20

    /// The answer that says `cancelled` touches were cancelled since launch.
    static func answer(_ cancelled: Int) -> String {
        answerPrefix + (cancelled > most ? "more" : String(max(cancelled, 0)))
    }

    /// Every answer the app can give (a Darwin observer needs each exact name).
    static var answers: [String] { (0 ... most).map(answer) + [answerPrefix + "more"] }

    /// The count an answer's name says, `most + 1` for "more", nil for another name.
    static func count(in name: String) -> Int? {
        guard name.hasPrefix(answerPrefix) else { return nil }
        let rest = name.dropFirst(answerPrefix.count)
        return rest == "more" ? most + 1 : Int(rest)
    }

    /// The touches the system cancelled since launch.
    @MainActor private(set) static var cancelled = 0

    /// The app's log, as MaktabaKit's `Log.ui` (the UI-test targets compile this file without
    /// MaktabaKit).
    private static let log = Logger(subsystem: Bundle.main.bundleIdentifier ?? "com.hamzalabs.maktaba", category: "ui")

    @MainActor static func noteCancelled(_ touches: Int) {
        cancelled += max(touches, 1)
        log.notice("touch cancelled by the system (\(cancelled, privacy: .public) since launch): a UI test's tap may be lost (#639)")
    }

    @MainActor static func noteHeld(_ line: String) {
        log.debug("\(line, privacy: .public)")
    }

    /// Watches the touches and answers the tests when launched with `flag`; without it, does
    /// nothing. Whether it watches.
    @discardableResult
    static func start(arguments: [String] = CommandLine.arguments) -> Bool {
        guard arguments.contains(flag) else { return false }
        CFNotificationCenterAddObserver(CFNotificationCenterGetDarwinNotifyCenter(), nil, { _, _, _, _, _ in
            DispatchQueue.main.async {
                MainActor.assumeIsolated {
                    CFNotificationCenterPostNotification(CFNotificationCenterGetDarwinNotifyCenter(),
                                                         CFNotificationName(TouchHook.answer(TouchHook.cancelled) as CFString),
                                                         nil, nil, true)
                }
            }
        }, ask as CFString, nil, .deliverImmediately)
        _ = NotificationCenter.default.addObserver(forName: UIWindow.didBecomeVisibleNotification, object: nil, queue: .main) { note in
            guard let window = note.object as? UIWindow else { return }
            MainActor.assumeIsolated { watch(window) }
        }
        _ = NotificationCenter.default.addObserver(forName: UIResponder.keyboardDidHideNotification, object: nil, queue: .main) { _ in
            DispatchQueue.main.asyncAfter(deadline: .now() + animationsWait) {
                MainActor.assumeIsolated {
                    let windows = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.flatMap(\.windows)
                    noteHeld(animationsLine(under: windows.map(\.layer)))
                }
            }
        }
        for name in scenePhases {
            _ = NotificationCenter.default.addObserver(forName: name, object: nil, queue: .main) { note in
                guard let line = sceneNote(note.name) else { return }
                log.notice("\(line, privacy: .public)")
            }
        }
        return true
    }

    /// How long after the keyboard hid the animations are read: longer than any of a screen's
    /// own, and well inside the 60 s a test's idle wait runs.
    static let animationsWait: TimeInterval = 10

    /// The app log's line for the animations still on the layers under `roots`: for each, its
    /// layer's view, its key, how long it lasts and how often it repeats. At most `limit`.
    @MainActor static func animationsLine(under roots: [CALayer], limit: Int = 12) -> String {
        var found: [String] = []
        var layers = roots
        while let layer = layers.popLast() {
            for key in layer.animationKeys() ?? [] {
                guard let a = layer.animation(forKey: key) else { continue }
                let on = (layer.delegate as? UIView).map { String(describing: type(of: $0)) } ?? String(describing: type(of: layer))
                found.append(String(format: "%@ %@ (%.2f s, repeats %.0f)", String(on.prefix(80)), key, a.duration, a.repeatCount))
            }
            layers += layer.sublayers ?? []
        }
        let said = found.prefix(limit).joined(separator: ", ") + (found.count > limit ? " and \(found.count - limit) more" : "")
        return "animations \(Int(animationsWait)) s after the keyboard hid: " + (found.isEmpty ? "none" : said)
    }

    /// The scene changes the hook logs: leaving the front and coming back.
    static let scenePhases: [Notification.Name] = [
        UIScene.willDeactivateNotification, UIScene.didEnterBackgroundNotification,
        UIScene.willEnterForegroundNotification, UIScene.didActivateNotification,
    ]

    /// The app log's line for a scene change, nil for any other notification.
    static func sceneNote(_ name: Notification.Name) -> String? {
        switch name {
        case UIScene.willDeactivateNotification: "scene: no longer active (a system screen or the Home Screen over it)"
        case UIScene.didEnterBackgroundNotification: "scene: in the background (the app is off the screen; a UI test's tap may be lost)"
        case UIScene.willEnterForegroundNotification: "scene: coming back to the front"
        case UIScene.didActivateNotification: "scene: active"
        default: nil
        }
    }

    /// Adds a `TouchWatcher` to `window` unless it has one. Whether it added one.
    @MainActor @discardableResult
    static func watch(_ window: UIWindow) -> Bool {
        if window.gestureRecognizers?.contains(where: { $0 is TouchWatcher }) == true { return false }
        window.addGestureRecognizer(TouchWatcher())
        return true
    }
}

/// A recognizer that only watches: it never recognizes, never delays or cancels a view's
/// touches, runs beside every other recognizer and cannot be stopped by one, so it sees
/// each touch to its end. A touch the system cancels is counted (`TouchHook`).
final class TouchWatcher: UIGestureRecognizer, UIGestureRecognizerDelegate {
    /// When each live touch began (its `timestamp`), for the held line.
    private var began: [ObjectIdentifier: TimeInterval] = [:]

    init() {
        super.init(target: nil, action: nil)
        cancelsTouchesInView = false
        delaysTouchesBegan = false
        delaysTouchesEnded = false
        delegate = self
    }

    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent) {
        for t in touches { began[ObjectIdentifier(t)] = t.timestamp }
    }

    override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent) {
        noteHeld(touches, cancelled: false)
        if Self.allEnded(event, besides: touches) { state = .failed }
    }

    override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent) {
        noteHeld(touches, cancelled: true)
        TouchHook.noteCancelled(touches.count)
        state = .failed
    }

    private func noteHeld(_ touches: Set<UITouch>, cancelled: Bool) {
        for t in touches {
            guard let start = began.removeValue(forKey: ObjectIdentifier(t)) else { continue }
            TouchHook.noteHeld(Self.heldLine(t.timestamp - start, at: t.location(in: nil), cancelled: cancelled))
            // read now, as the touch ends: the recognizers of the views under the window have
            // had it first, and all go back to `possible` once the touches are over
            TouchHook.noteHeld(Self.landedLine(view: t.view, recognizers: t.gestureRecognizers ?? []))
        }
    }

    /// Where a touch landed and what each gesture recognizer on it made of it, as the touch
    /// ends: a tap that reached the window but not its button's action (Search's Filters and
    /// recent searches on CI, the button left looking pressed) says here whether the button's
    /// gesture failed, was cancelled, or lost the touch to the list's own recognizers.
    static func landedLine(view: UIView?, recognizers: [UIGestureRecognizer]) -> String {
        let on = view.map { String(describing: type(of: $0)) } ?? "no view"
        let states = recognizers.filter { !($0 is TouchWatcher) }
            .map { "\(String(describing: type(of: $0)))=\(stateName($0.state))" }
        return "touch on \(on): " + (states.isEmpty ? "no recognizers" : states.joined(separator: ", "))
    }

    static func stateName(_ s: UIGestureRecognizer.State) -> String {
        switch s {
        case .possible: "possible"
        case .began: "began"
        case .changed: "changed"
        case .ended: "ended"
        case .cancelled: "cancelled"
        case .failed: "failed"
        @unknown default: "unknown"
        }
    }

    /// The app log's line for a touch held `held` seconds, lifted (or cancelled) at `point`.
    static func heldLine(_ held: TimeInterval, at point: CGPoint, cancelled: Bool = false) -> String {
        String(format: "touch held %.2f s at (%.0f, %.0f)", held, point.x, point.y) + (cancelled ? ", cancelled" : "")
    }

    /// Whether no touch of `event` goes on after `ending` (all ended or cancelled).
    static func allEnded(_ event: UIEvent, besides ending: Set<UITouch>) -> Bool {
        (event.allTouches ?? []).allSatisfy { ending.contains($0) || $0.phase == .ended || $0.phase == .cancelled }
    }

    override func canPrevent(_ preventedGestureRecognizer: UIGestureRecognizer) -> Bool { false }
    override func canBePrevented(by preventingGestureRecognizer: UIGestureRecognizer) -> Bool { false }

    func gestureRecognizer(_ gestureRecognizer: UIGestureRecognizer,
                           shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool { true }
}
#endif

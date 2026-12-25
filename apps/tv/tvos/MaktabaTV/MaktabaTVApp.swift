import MaktabaKit
import Security
import SwiftUI

/// Maktaba for Apple TV: a home's libraries on the television, watched from the sofa.
/// The session (homes, tokens, sign-in) and the API client are MaktabaKit's, as in the
/// Player apps; the screens are the TV's own (focus engine, big type, overscan gutters).
@main
struct MaktabaTVApp: App {
    @State private var session: AppSession
    /// Dark by default on a television; Settings can follow the system or go light.
    @AppStorage(ThemeMode.storageKey) private var theme = ThemeMode.dark

    init() {
        Theme.registerFonts()
        // a crash at the last launch is read and kept on the TV (Epic 53 story 53.14)
        CrashCapture.start()
        // the UI tests start from a TV that knows no home and holds no tokens; a Debug build
        // only, so a release build never loses what it kept (the parental flag among it)
        #if DEBUG
        if CommandLine.arguments.contains("-uitest-reset") {
            UserDefaults.standard.removePersistentDomain(forName: Bundle.main.bundleIdentifier ?? "")
            SecItemDelete([kSecClass as String: kSecClassGenericPassword] as CFDictionary)
        }
        #endif
        // Epic 57: the TV asks the home for the account's parental limit and watching time
        // (`session.parental`) and tells it the Screen Time limits set on this Apple TV
        let session = AppSession(app: Bundle.main.bundleIdentifier ?? "com.hamzalabs.maktaba.tv", parental: true,
                                 compat: .current) // story 58.01
        session.ageSignal.use(TVAgeSignal.source())
        _session = State(initialValue: session)
    }

    var body: some Scene {
        WindowGroup {
            RootView(session: session)
                .font(Theme.body(29))
                .maktabaTheme(theme)
                .permissionsWalkthrough()
                .tint(Theme.gold)
        }
    }
}

/// Choose a home, sign in, then the tabs. A home's connect link (`maktaba://connect?…`)
/// opened from outside is asked about first: in the picker, which shows it inline, or here.
struct RootView: View {
    @Bindable var session: AppSession
    private let words = ConnectStrings.forPreferredLanguages()
    @Environment(\.scenePhase) private var scenePhase

    var body: some View {
        ZStack {
            if let block = session.compatBlock {
                // story 58.01: this app and the home are too far apart: the page, instead of signing in
                TVCompatView(block: block, tryAgain: { session.recheckCompat() }, otherHome: { session.switchHome() })
            } else {
            switch session.phase {
            case .choosingHome:
                TVHomePicker(session: session)
            case .signingIn:
                TVSignInView(session: session)
            case let .signedIn(user):
                if let client = session.client {
                    ContentView(session: session, user: user)
                        // what is down on the home: a top strip that takes no focus (Epic 53 story 53.06)
                        .homeStatusStrip(client: client, admin: user.isAdmin,
                                         liveTVOff: session.capabilities.current.shown(.liveTV) == .hidden)
                        .environment(\.client, client)
                        .environment(\.appSession, session)
                        // crash reports to the home: asked once, off until the person says
                        // yes (53.14); Report a problem from Settings (53.15)
                        .crashReports(session: session)
                        .reportsProblems(session: session)
                }
            }
            }
        }
        .onOpenURL { session.open($0) }
        // story 35.17: a home's code, asked about whatever the screen
        .homeTrust(session)
        // the homes on this network, the whole time the app is in front (browsed afresh
        // each time it comes back): a saved home is found again where it announces itself
        .onChange(of: scenePhase != .background, initial: true) { _, front in session.discover(front) }
        // what the home has on, asked again each time the app comes to the front (story 51.11)
        .onChange(of: scenePhase == .active) { _, active in
            if active, session.signedIn { Task { await session.capabilities.refresh() } }
            // the parental limit, the time left and the device's Screen Time limits too (Epic 57)
            if active { Task { await session.parentalForeground() } }
        }
        .alert(words.text(session.pendingLink != nil ? .linkTitle : .connect), isPresented: Binding(
            get: { session.phase != .choosingHome && (session.pendingLink != nil || session.connectProblem != nil) },
            set: { if !$0 { session.dismissLink(); session.connectProblem = nil } })
        ) {
            if session.pendingLink != nil {
                // on success the home is in use (signing in there); else the alert says why
                Button(words.text(.connect)) { session.confirmLink() }
                Button(words.text(.cancel), role: .cancel) { session.dismissLink() }
            } else {
                Button(words.text(.done)) { session.connectProblem = nil }
            }
        } message: {
            if let link = session.pendingLink {
                Text(words.text(.linkMessage, link.name ?? link.urls.first?.host() ?? "",
                                link.urls.map { Home(url: $0, name: "").displayAddress }.joined(separator: ", ")))
            } else {
                Text(session.connectProblem.map(words.reach) ?? "")
            }
        }
    }
}

extension EnvironmentValues {
    /// The signed-in home's client (set under `RootView` once signed in).
    @Entry var client: APIClient?
    /// The session, for a screen that sends the person back to signing in or to the homes.
    @Entry var appSession: AppSession?
}

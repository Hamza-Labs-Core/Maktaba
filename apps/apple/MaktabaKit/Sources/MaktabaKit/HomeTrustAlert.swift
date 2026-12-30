import SwiftUI

/// Check this home's code (Epic 35 story 35.17): the app received the home's own certificate
/// authority and asks the person to compare its code with the home's Settings → This home before
/// it trusts it (`AppSession.trustQuestion`; `changed`: another CA was trusted at that address,
/// the home's identity changed). Shown over every screen while the question waits.
struct HomeTrustAlert: ViewModifier {
    let session: AppSession
    private let words = ConnectStrings.forPreferredLanguages()

    func body(content: Content) -> some View {
        let q = session.trustQuestion
        content.alert(
            words.text(q?.changed == true ? .trustTitleChanged : .trustTitle),
            isPresented: Binding(get: { session.trustQuestion != nil }, set: { if !$0, session.trustQuestion != nil { session.answerTrust(false) } }),
            presenting: q
        ) { _ in
            Button(words.text(.trustMatches)) { session.answerTrust(true) }
                .accessibilityIdentifier("home-trust.matches")
            Button(words.text(.cancel), role: .cancel) { session.answerTrust(false) }
        } message: { q in
            Text(Self.message(q, words))
        }
    }

    /// The alert's words: why, the code and the address (left to right in either language),
    /// and where the home shows its own.
    static func message(_ q: AppSession.TrustQuestion, _ words: ConnectStrings) -> String {
        let ltr = { (s: String) in "\u{2066}" + s + "\u{2069}" }
        return [words.text(q.changed ? .trustBodyChanged : .trustBody), ltr(q.code), ltr(q.address), words.text(.trustWhere)]
            .joined(separator: "\n\n")
    }
}

public extension View {
    /// The home's code question (story 35.17), over this view while one waits.
    func homeTrust(_ session: AppSession) -> some View {
        modifier(HomeTrustAlert(session: session))
    }
}

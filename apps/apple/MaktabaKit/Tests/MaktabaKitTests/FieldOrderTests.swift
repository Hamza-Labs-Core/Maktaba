@testable import MaktabaKit
import Testing

/// The arrows above the keyboard: where each one goes from a field.
struct FieldOrderTests {
    private enum Field { case email, password, address }
    private let order = FieldOrder<Field>(fields: [.email, .password, .address])

    @Test func theMiddleFieldHasBothNeighbours() {
        #expect(order.neighbor(of: .password, -1) == .email)
        #expect(order.neighbor(of: .password, 1) == .address)
    }

    @Test func theEndsGoNoFurther() {
        #expect(order.neighbor(of: .email, -1) == nil)
        #expect(order.neighbor(of: .address, 1) == nil)
    }

    @Test func aFieldThatIsNotShownIsNotReached() {
        let short = FieldOrder<Field>(fields: [.email, .password])
        #expect(short.neighbor(of: .password, 1) == nil)
        #expect(short.neighbor(of: .address, -1) == nil)
    }

    @Test func noFieldWithTheKeyboardGoesNowhere() {
        #expect(order.neighbor(of: nil, 1) == nil)
        #expect(order.neighbor(of: nil, -1) == nil)
    }
}

import SwiftUI

extension View {
    /// A sign-in form's focused field kept in sight above the keyboard: each time the focus
    /// moves (Return's Next, a tap), the form scrolls the field's row (its `.id(field)`) to the
    /// middle, and again once the keyboard has come up, since the keyboard can still be
    /// sliding in (and shrinking the form) when the focus changes.
    func keepsFocusInView<Field: Hashable>(_ focus: Field?, _ rows: ScrollViewProxy) -> some View {
        onChange(of: focus) { _, field in
            guard let field else { return }
            withAnimation { rows.scrollTo(field, anchor: .center) }
            Task { @MainActor in
                try? await Task.sleep(for: .milliseconds(350))
                withAnimation { rows.scrollTo(field, anchor: .center) }
            }
        }
    }
}

/// The fields of a form in the order the keyboard goes through them.
struct FieldOrder<Field: Hashable> {
    let fields: [Field]

    /// The field `step` places from `field` (-1 the one before, 1 the one after); nil at either
    /// end, and when `field` is not one of them (or none has the keyboard).
    func neighbor(of field: Field?, _ step: Int) -> Field? {
        guard let field, let at = fields.firstIndex(of: field), fields.indices.contains(at + step) else { return nil }
        return fields[at + step]
    }
}

extension View {
    /// Two arrows above the on-screen keyboard: to the field before and the field after, in
    /// `fields`' order. An arrow with nowhere to go is dimmed. They point up and down, the way
    /// the fields lie, so they are the same in Arabic. Nothing on the Mac and Apple TV, which
    /// have no such keyboard.
    @ViewBuilder
    public func keyboardFieldArrows<Field: Hashable>(_ focus: FocusState<Field?>.Binding, _ fields: [Field]) -> some View {
        #if os(iOS)
        let order = FieldOrder(fields: fields)
        let before = order.neighbor(of: focus.wrappedValue, -1)
        let after = order.neighbor(of: focus.wrappedValue, 1)
        toolbar {
            ToolbarItemGroup(placement: .keyboard) {
                // only for these fields: another field of the screen has no neighbour here
                if let now = focus.wrappedValue, fields.contains(now) {
                    Button(kit("Previous field"), systemImage: "chevron.up") { focus.wrappedValue = before }
                        .disabled(before == nil)
                        .accessibilityIdentifier("keyboard.previous")
                    Button(kit("Next field"), systemImage: "chevron.down") { focus.wrappedValue = after }
                        .disabled(after == nil)
                        .accessibilityIdentifier("keyboard.next")
                    Spacer()
                }
            }
        }
        #else
        self
        #endif
    }
}

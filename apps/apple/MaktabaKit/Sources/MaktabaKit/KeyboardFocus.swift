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
    /// Two arrows above the on-screen keyboard, while one of `fields` has the focus (with a
    /// hardware keyboard on an iPad too: at the form's bottom edge, no keyboard under them): to the field
    /// before and the field after, in `fields`' order. An arrow with nowhere to go is dimmed.
    /// They point up and down, the way the fields lie, so they are the same in Arabic. Nothing
    /// on the Mac and Apple TV, which have no such keyboard.
    ///
    /// Not a `.keyboard` toolbar: that one lies over the form across the whole width, and the
    /// row under it took no taps (the cloud sign-in's Advanced). This is an inset of the form:
    /// its rows scroll clear of it, and only the arrows themselves take taps. They stand at the
    /// trailing side, away from where the rows' words begin.
    @ViewBuilder
    public func keyboardFieldArrows<Field: Hashable>(_ focus: FocusState<Field?>.Binding, _ fields: [Field]) -> some View {
        #if os(iOS)
        safeAreaInset(edge: .bottom, alignment: .trailing, spacing: 0) {
            // only for these fields: another field of the screen has no neighbour here
            if let now = focus.wrappedValue, fields.contains(now) {
                let order = FieldOrder(fields: fields)
                HStack(spacing: 0) {
                    FieldArrow(name: kit("Previous field"), symbol: "chevron.up", to: order.neighbor(of: now, -1), focus: focus)
                        .accessibilityIdentifier("keyboard.previous")
                    FieldArrow(name: kit("Next field"), symbol: "chevron.down", to: order.neighbor(of: now, 1), focus: focus)
                        .accessibilityIdentifier("keyboard.next")
                }
                .background(.regularMaterial, in: Capsule())
                .padding(.horizontal, 16)
                .padding(.vertical, 6)
            }
        }
        #else
        self
        #endif
    }
}

#if os(iOS)
/// One of the arrows above the keyboard: gives the keyboard to `to`, or is dimmed.
private struct FieldArrow<Field: Hashable>: View {
    let name: String
    let symbol: String
    let to: Field?
    let focus: FocusState<Field?>.Binding

    var body: some View {
        Button {
            focus.wrappedValue = to
        } label: {
            Image(systemName: symbol)
                .imageScale(.large)
                .frame(width: 52, height: 44)
                .contentShape(Rectangle())
        }
        .disabled(to == nil)
        .accessibilityLabel(name)
    }
}
#endif

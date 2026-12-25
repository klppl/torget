import SwiftUI

/// A line about the list with one thing to do about it.
struct NoticeRow: View {
    let text: String
    let action: String
    let perform: () -> Void

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack { message; Spacer(); button }
            VStack(alignment: .leading) { message; button }
        }
        .font(.subheadline)
        .listRowInsets(.vertical, 4)
    }

    private var message: some View {
        Text(text).foregroundStyle(.secondary)
    }

    private var button: some View {
        Button(action: perform) {
            Text(action).frame(minWidth: 44, minHeight: 44, alignment: .trailing).contentShape(.rect)
        }
        .buttonStyle(.borderless)
    }
}

import SwiftUI

/// Shown instead of a list when every story in it is read and hidden.
struct AllStoriesRead: View {
    let count: Int
    let filter: ReadFilter

    var body: some View {
        ContentUnavailableView {
            Label("All read", systemImage: "checkmark.circle")
        } description: {
            Text(count == 1 ? "1 read story is hidden." : "\(count) read stories are hidden.")
        } actions: {
            Button("Show read stories") { filter.showRead() }.buttonStyle(.bordered).controlSize(.large)
        }
    }
}

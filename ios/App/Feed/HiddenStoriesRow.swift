import SwiftUI

/// "12 read stories hidden" and a way to show them for now, or to hide them
/// again; nothing when there are none.
struct HiddenStoriesRow: View {
    let hidden: Int
    /// All read stories in the list, for when they are shown.
    let read: Int
    let filter: ReadFilter

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        if filter.showsRead {
            if read > 0 {
                NoticeRow(text: "Showing \(stories(read))", action: "Hide") { change(filter.hideRead) }
            }
        } else if hidden > 0 {
            NoticeRow(text: "\(stories(hidden)) hidden", action: "Show") { change(filter.showRead) }
        }
    }

    private func stories(_ count: Int) -> String { count == 1 ? "1 read story" : "\(count) read stories" }

    private func change(_ action: () -> Void) {
        withAnimation(reduceMotion ? nil : .default, action)
    }
}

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

import SwiftUI

/// "12 new since 14:05" and a way to clear it; nothing when none are new.
struct NewStoriesRow: View {
    let count: Int
    let markAllRead: () -> Void

    @Environment(Visit.self) private var visit

    var body: some View {
        if count > 0, let mark = visit.mark {
            NoticeRow(text: "\(count) new since \(mark.shortStamp)", action: "Mark all read", perform: markAllRead)
        }
    }
}

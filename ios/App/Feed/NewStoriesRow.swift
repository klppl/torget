import SwiftUI

/// "12 new since 14:05"; nothing when none are new.
struct NewStoriesRow: View {
    let count: Int

    @Environment(Visit.self) private var visit

    var body: some View {
        if count > 0, let mark = visit.mark {
            Text("\(count) new since \(mark.shortStamp)").font(.subheadline).foregroundStyle(.secondary)
        }
    }
}

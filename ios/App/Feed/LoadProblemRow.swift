import SwiftUI

/// Above stories that could not be refreshed: why, and how old they are.
struct LoadProblemRow: View {
    let message: String
    let loadedAt: Date?

    var body: some View {
        Label {
            VStack(alignment: .leading, spacing: 2) {
                Text(message)
                if let loadedAt { Text("Showing stories from \(loadedAt.shortStamp).") }
            }
        } icon: {
            Image(systemName: "exclamationmark.triangle").accessibilityHidden(true)
        }
        .font(.subheadline)
        .foregroundStyle(.secondary)
    }
}

extension Date {
    /// "14:05" today, "21 Dec 2026 at 14:05" otherwise.
    var shortStamp: String {
        formatted(date: Calendar.current.isDateInToday(self) ? .omitted : .abbreviated, time: .shortened)
    }
}

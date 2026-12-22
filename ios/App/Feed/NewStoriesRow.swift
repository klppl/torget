import SwiftUI

/// "12 new since 14:05" and a way to clear it; nothing when none are new.
struct NewStoriesRow: View {
    let count: Int

    @Environment(Visit.self) private var visit

    var body: some View {
        if count > 0, let mark = visit.mark {
            ViewThatFits(in: .horizontal) {
                HStack { summary(mark); Spacer(); button }
                VStack(alignment: .leading) { summary(mark); button }
            }
            .font(.subheadline)
        }
    }

    private func summary(_ mark: Date) -> some View {
        let today = Calendar.current.isDateInToday(mark)
        return Text("\(count) new since \(mark.formatted(date: today ? .omitted : .abbreviated, time: .shortened))")
            .foregroundStyle(.secondary)
    }

    private var button: some View {
        Button("Mark all read") { visit.markAllRead() }
            .buttonStyle(.borderless)
            .frame(minHeight: 44)
    }
}

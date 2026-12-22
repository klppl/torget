import Charts
import SwiftUI

/// A line of one value over time; nothing until there are two points.
struct HistoryChart: View {
    let title: LocalizedStringKey
    let history: [HistoryPoint]
    let value: KeyPath<HistoryPoint, Int?>
    let color: Color
    var lowestOnTop = false

    @ScaledMetric(relativeTo: .caption) private var height = 90

    var body: some View {
        let points = history.compactMap { point in point[keyPath: value].map { (at: point.at, value: $0) } }
        if points.count >= 2 {
            VStack(alignment: .leading, spacing: 8) {
                Text(title).font(.subheadline).foregroundStyle(.secondary)
                Chart(points, id: \.at) { point in
                    LineMark(x: .value("Time", point.at), y: .value(title, point.value))
                        .foregroundStyle(color)
                }
                .chartYScale(domain: .automatic(includesZero: false, reversed: lowestOnTop))
                .chartXAxis { AxisMarks(values: .automatic(desiredCount: 3)) }
                .chartYAxis { AxisMarks(values: .automatic(desiredCount: 3)) }
                .frame(height: height)
            }
            .padding(.vertical, 4)
        }
    }
}

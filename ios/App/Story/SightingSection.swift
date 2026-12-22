import SwiftUI

struct SightingSection: View {
    let sighting: Sighting
    let open: (URL) -> Void

    @Environment(SourceCatalog.self) private var sources

    var body: some View {
        Section {
            if let points = sighting.points { LabeledContent("Points", value: points, format: .number) }
            if sighting.gainPerHour != 0 {
                LabeledContent("Points per hour", value: sighting.gainPerHour,
                               format: .number.precision(.fractionLength(1)).sign(strategy: .always()))
            }
            if let comments = sighting.comments { LabeledContent("Comments", value: comments, format: .number) }
            if let rank = sighting.rank {
                LabeledContent(sighting.onFrontPage ? "Position" : "Last position") {
                    Text(sighting.listSize > 0 ? "\(rank) of \(sighting.listSize)" : "\(rank)")
                }
            }
            if let history = sighting.history {
                HistoryChart(title: "Points over time", history: history, value: \.points,
                             color: .source(sighting.source))
                HistoryChart(title: "Position over time", history: history, value: \.rank,
                             color: .secondary, lowestOnTop: true)
            }
            if let link = sighting.link {
                Button("Open discussion", systemImage: "bubble.left") { open(link) }
            }
        } header: {
            HStack(spacing: 6) {
                Color.source(sighting.source).frame(width: 3).accessibilityHidden(true)
                Text(sources.label(sighting.source))
                if !sighting.onFrontPage { Text("(off the front page)").fontWeight(.regular) }
            }
            .fixedSize(horizontal: false, vertical: true)
        }
        .monospacedDigit()
    }
}

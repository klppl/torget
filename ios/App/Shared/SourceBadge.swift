import SwiftUI

/// "HN 512p 230c" behind the site's colour, as on the website. Dimmed when
/// the story has left that site's front page.
struct SourceBadge: View {
    let sighting: Sighting

    @Environment(SourceCatalog.self) private var sources
    @ScaledMetric(relativeTo: .caption) private var bar = 3

    var body: some View {
        FlowLayout(spacing: 5) { // wraps between the numbers at large text sizes
            Text(sources.short(sighting.source)).fontWeight(.semibold)
            if let points = sighting.points { Text("\(points)p") }
            if let comments = sighting.comments { Text("\(comments)c") }
        }
        .font(.caption)
        .monospacedDigit()
        .foregroundStyle(sighting.onFrontPage ? .primary : .secondary)
        .padding(.vertical, 2)
        .padding(.trailing, 6)
        .padding(.leading, bar + 5)
        .background(alignment: .leading) {
            Color.source(sighting.source).frame(width: bar)
        }
        .background(Color(.secondarySystemBackground))
        .clipShape(.rect(cornerRadius: 3))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(spoken)
    }

    private var spoken: String {
        var parts = [sources.label(sighting.source)]
        if let points = sighting.points { parts.append("\(points) points") }
        if let comments = sighting.comments { parts.append("\(comments) comments") }
        if !sighting.onFrontPage { parts.append("off the front page") }
        return parts.joined(separator: ", ")
    }
}

extension Color {
    private static let knownSources: Set = ["hn", "lobsters", "tildenews", "tildes", "lesswrong"]

    /// The site's colour from the asset catalog, grey for one added later.
    static func source(_ name: String) -> Color {
        knownSources.contains(name) ? Color("src-\(name)") : .gray
    }
}

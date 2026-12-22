import SwiftUI

/// Title and badges open the article; the trailing button opens the story
/// page. Discussions are also one long press away.
struct StoryRow: View {
    let story: Story
    let open: (URL) -> Void
    let showDetails: () -> Void

    @Environment(SourceCatalog.self) private var sources

    var body: some View {
        HStack(alignment: .top, spacing: 4) {
            Button {
                if let link = story.link { open(link) }
            } label: {
                VStack(alignment: .leading, spacing: 6) {
                    Text(story.title)
                        .font(.body.weight(.medium))
                        .foregroundStyle(.primary)
                    StoryMeta(story: story)
                    FlowLayout(spacing: 6) {
                        ForEach(story.sightings, id: \.self) { SourceBadge(sighting: $0) }
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(.rect)
            }
            .accessibilityHint("Opens the article")

            Button("Details and discussions", systemImage: "info.circle", action: showDetails)
                .labelStyle(.iconOnly)
                .foregroundStyle(.tint)
                .frame(minWidth: 44, minHeight: 44)
                .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .contextMenu {
            ForEach(story.sightings, id: \.self) { sighting in
                if let link = sighting.link {
                    Button("Discussion on \(sources.label(sighting.source))", systemImage: "bubble.left") { open(link) }
                }
            }
            if let link = story.link { ShareLink(item: link) }
        }
    }
}

/// "example.com, 3h ago"
struct StoryMeta: View {
    let story: Story

    var body: some View {
        FlowLayout(spacing: 6) {
            if !story.domain.isEmpty { Text(story.domain) }
            if let posted = story.postedAt {
                Text(posted, format: .relative(presentation: .numeric, unitsStyle: .narrow))
            }
        }
        .font(.subheadline)
        .foregroundStyle(.secondary)
    }
}

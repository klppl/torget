import SwiftUI

/// Title and badges open the article; the trailing button opens the story
/// page. Discussions are also one long press away.
struct StoryRow: View {
    let story: Story
    let actions: StoryActions

    @Environment(SourceCatalog.self) private var sources
    @Environment(Visit.self) private var visit
    @Environment(ReadStories.self) private var read

    var body: some View {
        let isRead = read.contains(story)
        HStack(alignment: .top, spacing: 4) {
            Button {
                if let link = story.link { actions.open(story, link) }
            } label: {
                VStack(alignment: .leading, spacing: 6) {
                    Text(story.title)
                        .font(.body.weight(isRead ? .regular : .medium))
                        .foregroundStyle(isRead ? .secondary : .primary)
                    StoryMeta(story: story, isNew: !isRead && visit.isNew(story))
                    FlowLayout(spacing: 6) {
                        ForEach(story.sightings, id: \.self) { SourceBadge(sighting: $0) }
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(.rect)
            }
            .accessibilityValue(isRead ? "Read" : "")
            .accessibilityHint("Opens the article")

            Button("Details and discussions", systemImage: "info.circle") { actions.showDetails(story) }
                .labelStyle(.iconOnly)
                .foregroundStyle(.tint)
                .frame(minWidth: 44, minHeight: 44)
                .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .contextMenu {
            ForEach(story.sightings, id: \.self) { sighting in
                if let link = sighting.link {
                    Button("Discussion on \(sources.label(sighting.source))", systemImage: "bubble.left") { actions.open(story, link) }
                }
            }
            readButton(isRead)
            if let link = story.link { ShareLink(item: link) }
        }
        .swipeActions(edge: .leading, allowsFullSwipe: true) { // VoiceOver lists it as an action
            readButton(isRead).tint(.accentColor)
        }
    }

    private func readButton(_ isRead: Bool) -> some View {
        Button(isRead ? "Mark as unread" : "Mark as read", systemImage: isRead ? "circle" : "checkmark.circle") {
            actions.toggleRead(story)
        }
    }
}

/// "New, example.com, 3h ago"
struct StoryMeta: View {
    let story: Story
    var isNew = false

    var body: some View {
        FlowLayout(spacing: 6) {
            if isNew { Text("New").fontWeight(.semibold).foregroundStyle(.tint) }
            if !story.domain.isEmpty { Text(story.domain) }
            if let posted = story.postedAt {
                Text(posted, format: .relative(presentation: .numeric, unitsStyle: .narrow))
            }
        }
        .font(.subheadline)
        .foregroundStyle(.secondary)
    }
}

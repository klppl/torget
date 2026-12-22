import SwiftUI

/// Every place a story was seen, with its history. Shows what the list knew
/// at once, and fills in the history when it arrives.
struct StoryDetailView: View {
    let api: APIClient
    let open: (URL) -> Void

    @State private var story: Story
    @State private var errorMessage: String?

    init(story: Story, api: APIClient, open: @escaping (URL) -> Void) {
        self.api = api
        self.open = open
        _story = State(initialValue: story)
    }

    var body: some View {
        List {
            Section {
                VStack(alignment: .leading, spacing: 8) {
                    Text(story.title)
                        .font(.title2.weight(.semibold))
                        .accessibilityAddTraits(.isHeader)
                    StoryMeta(story: story)
                }
                if let link = story.link, !story.selfPost {
                    Button("Read article", systemImage: "safari") { open(link) }
                }
            }
            if let errorMessage {
                Section {
                    Text(errorMessage).foregroundStyle(.secondary)
                    Button("Try again") { Task { await load() } }
                }
            }
            ForEach(story.sightings, id: \.url) { sighting in
                SightingSection(sighting: sighting, open: open)
            }
            if let key = story.key {
                Section {
                    Text(key).font(.footnote.monospaced()).foregroundStyle(.secondary).textSelection(.enabled)
                } header: {
                    Text("Merge key")
                } footer: {
                    Text("Posts that share this address are shown as one story.")
                }
            }
        }
        .navigationTitle("Story")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if let link = story.link { ShareLink(item: link) }
        }
        .refreshable { await load() }
        .task { if story.key == nil { await load() } }
    }

    private func load() async {
        do {
            story = try await api.story(id: story.id)
            errorMessage = nil
        } catch is CancellationError {
            // Left the page.
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}

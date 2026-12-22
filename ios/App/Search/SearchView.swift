import SwiftUI

struct SearchView: View {
    let api: APIClient

    @State private var loader: StoryLoader<SearchRequest>
    @State private var text = ""
    @Environment(HiddenSources.self) private var hidden
    @Environment(SourceCatalog.self) private var sources

    init(api: APIClient) {
        self.api = api
        _loader = State(initialValue: StoryLoader { try await api.search($0) })
    }

    private var request: SearchRequest {
        SearchRequest(text: text.trimmingCharacters(in: .whitespacesAndNewlines), hidden: hidden.names)
    }

    var body: some View {
        StoryStack(api: api) { actions in
            List {
                if let stories = loader.stories {
                    if let message = loader.errorMessage {
                        LoadProblemRow(message: message, loadedAt: loader.loadedAt)
                    }
                    ForEach(stories) { StoryRow(story: $0, actions: actions) }
                }
            }
            .listStyle(.plain)
            .overlay { placeholder }
            .navigationTitle("Search")
            .toolbar { SourcesMenu() }
            .searchable(text: $text, prompt: "Titles and sites")
        }
        .task { await sources.loadIfNeeded(from: api) }
        .task(id: request) {
            if request.text.isEmpty {
                loader.clear()
                return
            }
            // Wait for a pause in the typing; the next letter cancels this.
            guard (try? await Task.sleep(for: .milliseconds(300))) != nil else { return }
            await loader.loadIfNeeded(request)
        }
    }

    @ViewBuilder private var placeholder: some View {
        if request.text.isEmpty {
            ContentUnavailableView("Search Torget", systemImage: "magnifyingglass",
                                   description: Text("Finds stories from the last two weeks by title or web address."))
        } else if let stories = loader.stories {
            if stories.isEmpty {
                if hidden.hidesAll(of: sources) { AllSitesHidden() } else { ContentUnavailableView.search(text: request.text) }
            }
        } else if let message = loader.errorMessage {
            LoadFailed(message: message) { await loader.reload(request) }
        } else {
            ProgressView()
        }
    }
}

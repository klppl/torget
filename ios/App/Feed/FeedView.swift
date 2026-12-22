import SwiftUI

struct FeedView: View {
    let feed: Feed
    let api: APIClient

    @State private var loader: StoryLoader<FeedRequest>
    @State private var window: TimeWindow
    @Environment(HiddenSources.self) private var hidden
    @Environment(SourceCatalog.self) private var sources
    @Environment(Visit.self) private var visit
    @Environment(\.scenePhase) private var scenePhase

    init(feed: Feed, api: APIClient) {
        self.feed = feed
        self.api = api
        _window = State(initialValue: feed.defaultWindow)
        _loader = State(initialValue: StoryLoader { try await api.stories(feed, $0) })
    }

    private var request: FeedRequest { FeedRequest(window: window, hidden: hidden.names) }

    var body: some View {
        StoryStack(api: api) { actions in
            List {
                if let stories = loader.stories {
                    if let message = loader.errorMessage {
                        Label(message, systemImage: "exclamationmark.triangle")
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                    }
                    NewStoriesRow(count: stories.count(where: visit.isNew))
                    ForEach(stories) { StoryRow(story: $0, actions: actions) }
                }
            }
            .listStyle(.plain)
            .overlay { placeholder }
            .refreshable {
                await sources.loadIfNeeded(from: api)
                await loader.reload(request)
            }
            .navigationTitle(feed.title)
            .toolbar {
                SourcesMenu()
                windowMenu
            }
        }
        .task { await sources.loadIfNeeded(from: api) }
        .task(id: request) { await loader.loadIfNeeded(request) }
        .onChange(of: scenePhase) {
            if scenePhase == .active { Task { await loader.loadIfNeeded(request) } }
        }
    }

    @ViewBuilder private var placeholder: some View {
        if let stories = loader.stories {
            if stories.isEmpty {
                if hidden.hidesAll(of: sources) {
                    AllSitesHidden()
                } else {
                    ContentUnavailableView("No stories", systemImage: feed.symbol,
                                           description: Text("Nothing was posted in this period. Try a longer one."))
                }
            }
        } else if let message = loader.errorMessage {
            LoadFailed(message: message) {
                await sources.loadIfNeeded(from: api)
                await loader.reload(request)
            }
        } else {
            ProgressView()
        }
    }

    private var windowMenu: some View {
        Menu {
            Picker("Time period", selection: $window) {
                ForEach(TimeWindow.allCases) { Text($0.title).tag($0) }
            }
        } label: {
            Text(window.rawValue)
        }
        .accessibilityLabel("Time period")
        .accessibilityValue(window.title)
    }
}

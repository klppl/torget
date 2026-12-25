import SwiftUI

struct FeedView: View {
    let feed: Feed
    let api: APIClient

    @State private var loader: StoryLoader<FeedRequest>
    @State private var filter: ReadFilter
    @State private var window: TimeWindow
    @State private var showsSettings = false
    @Environment(HiddenSources.self) private var hidden
    @Environment(SourceCatalog.self) private var sources
    @Environment(Visit.self) private var visit
    @Environment(ReadStories.self) private var read
    @Environment(ReadingSettings.self) private var settings
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    init(feed: Feed, api: APIClient, filter: ReadFilter) {
        self.feed = feed
        self.api = api
        _filter = State(initialValue: filter)
        _window = State(initialValue: feed.defaultWindow)
        let cache = DiskCache.shared
        _loader = State(initialValue: StoryLoader { request in
            let stories = try await api.stories(feed, request)
            await cache.save(stories, for: feed, request)
            return stories
        } restore: { request in
            await cache.stories(for: feed, request).map { ($0.stories, $0.savedAt) }
        })
    }

    private var request: FeedRequest { FeedRequest(window: window, hidden: hidden.names) }

    var body: some View {
        StoryStack(api: api, filter: filter) { actions in
            List {
                if let stories = loader.stories {
                    if let message = loader.errorMessage {
                        LoadProblemRow(message: message, loadedAt: loader.loadedAt)
                    }
                    NewStoriesRow(count: stories.count { visit.isNew($0) && !read.contains($0) }) {
                        withAnimation(reduceMotion ? nil : .default) { filter.markAllRead(stories) }
                    }
                    let visible = filter.visible(stories)
                    if !visible.isEmpty {
                        HiddenStoriesRow(hidden: stories.count - visible.count, read: stories.count(where: read.contains), filter: filter)
                    }
                    ForEach(visible) { StoryRow(story: $0, actions: actions) }
                }
            }
            .listStyle(.plain)
            .overlay { placeholder }
            .safeAreaInset(edge: .bottom) { UndoBar(filter: filter) }
            .onDisappear { filter.dismissOffer() }
            .refreshable {
                await sources.loadIfNeeded(from: api)
                await loader.reload(request)
            }
            .navigationTitle(feed.title)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button("Settings", systemImage: "gearshape") { showsSettings = true }
                }
                ToolbarItemGroup {
                    SourcesMenu()
                    windowMenu
                }
            }
        }
        .sheet(isPresented: $showsSettings) { SettingsView() }
        .onChange(of: loader.loadedAt) { filter.refreshed() }
        .onChange(of: settings.hidesRead) { filter.hideRead() }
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
            } else if filter.visible(stories).isEmpty {
                AllStoriesRead(count: stories.count, filter: filter)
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

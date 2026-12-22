import SwiftUI

/// Chooses which sites are shown.
struct SourcesMenu: View {
    @Environment(SourceCatalog.self) private var sources
    @Environment(HiddenSources.self) private var hidden

    var body: some View {
        @Bindable var hidden = hidden
        let filtering = !hidden.names.isEmpty
        Menu {
            Section("Show stories from") {
                ForEach(sources.all, id: \.name) { source in
                    Toggle(source.label, isOn: $hidden[shows: source.name])
                }
            }
            .menuActionDismissBehavior(.disabled)
            if filtering {
                Button("Show all sites") { hidden.names = [] }
            }
        } label: {
            Label("Sites", systemImage: filtering ? "line.3.horizontal.decrease.circle.fill" : "line.3.horizontal.decrease")
        }
        .accessibilityValue(filtering ? "Some sites are hidden" : "Showing all sites")
    }
}

/// Shown instead of a list when every site is hidden.
struct AllSitesHidden: View {
    @Environment(HiddenSources.self) private var hidden

    var body: some View {
        ContentUnavailableView {
            Label("All sites are hidden", systemImage: "line.3.horizontal.decrease")
        } description: {
            Text("Turn at least one back on to see stories.")
        } actions: {
            Button("Show all sites") { hidden.names = [] }.buttonStyle(.borderedProminent)
        }
    }
}

/// Shown when nothing could be loaded.
struct LoadFailed: View {
    let message: String
    let retry: () async -> Void

    var body: some View {
        ContentUnavailableView {
            Label("Couldn’t load stories", systemImage: "wifi.exclamationmark")
        } description: {
            Text(message)
        } actions: {
            Button("Try again") { Task { await retry() } }.buttonStyle(.borderedProminent)
        }
    }
}

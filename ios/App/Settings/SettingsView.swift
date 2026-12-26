import SwiftUI

struct SettingsView: View {
    private static let privacyPolicy = URL(string: "https://nder.se/torget/privacy/")!

    @Environment(ReadingSettings.self) private var settings
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        @Bindable var settings = settings
        NavigationStack {
            Form {
                Section {
                    Toggle("Mark as read on scroll", isOn: $settings.marksReadOnScroll)
                } footer: {
                    Text("Stories you scroll past in Hot, Rising, New and Top count as read.")
                }
                Section {
                    Toggle("Hide read stories", isOn: $settings.hidesRead)
                } footer: {
                    Text("Leaves them out of Hot, Rising, New and Top. Stories you open or scroll past stay until the list refreshes. Search always shows read stories.")
                }
                Section {
                    Link("Privacy policy", destination: Self.privacyPolicy)
                }
            }
            .navigationTitle("Settings")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
            }
        }
    }
}

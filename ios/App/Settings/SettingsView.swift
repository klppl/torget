import SwiftUI

struct SettingsView: View {
    @Environment(ReadingSettings.self) private var settings
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        @Bindable var settings = settings
        NavigationStack {
            Form {
                Section {
                    Toggle("Hide read stories", isOn: $settings.hidesRead)
                } footer: {
                    Text("Leaves them out of Hot, Rising, New and Top. A story you open stays until the list refreshes. Search always shows read stories.")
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

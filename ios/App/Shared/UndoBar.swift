import SwiftUI

/// Offers to undo for a few seconds, above the tab bar.
struct UndoBar: View {
    let filter: ReadFilter

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.dynamicTypeSize) private var textSize
    @Environment(\.accessibilityVoiceOverEnabled) private var voiceOver
    @Environment(\.accessibilitySwitchControlEnabled) private var switchControl

    var body: some View {
        if let offer = filter.offer {
            layout {
                message(offer)
                button
            }
            .font(.subheadline)
            .padding(.horizontal, 20)
            .background(Color(.secondarySystemBackground), in: .rect(cornerRadius: 22))
            .overlay { RoundedRectangle(cornerRadius: 22).strokeBorder(Color(.separator)) }
            .padding(.horizontal)
            .padding(.bottom, 8)
            .accessibilityElement(children: .contain)
            .transition(.opacity)
            .task(id: offer.id) {
                announce(offer)
                // Finding the button takes longer without touch.
                let time: Duration = voiceOver || switchControl ? .seconds(20) : .seconds(5)
                guard (try? await Task.sleep(for: time)) != nil else { return }
                withAnimation(animation) { filter.dismissOffer() }
            }
        }
    }

    /// Not ViewThatFits: a safe area inset can size one layout and draw the other.
    private var layout: AnyLayout {
        textSize.isAccessibilitySize ? AnyLayout(VStackLayout(spacing: 0)) : AnyLayout(HStackLayout(spacing: 16))
    }

    private var animation: Animation? { reduceMotion ? nil : .default }

    private func message(_ offer: UndoOffer) -> some View {
        Text(offer.message).multilineTextAlignment(.center).padding(.vertical, 4)
    }

    private var button: some View {
        Button { withAnimation(animation) { filter.undo() } } label: {
            Text("Undo")
                .fontWeight(.semibold)
                .frame(minWidth: 44, minHeight: 44)
                .contentShape(.rect)
        }
        .buttonStyle(.borderless)
    }

    /// High priority, or the row that takes the focus would interrupt it.
    private func announce(_ offer: UndoOffer) {
        var text = AttributedString("\(offer.message). Undo is at the bottom of the screen.")
        text.accessibilitySpeechAnnouncementPriority = .high
        AccessibilityNotification.Announcement(text).post()
    }
}

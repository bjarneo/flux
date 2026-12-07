import FluxKit
import SwiftUI

/// On a generic wake tap, Chats shows the actual items received over TLS.
/// A computer's own chat shows only its items. Neither surface copies on open.
struct ClipboardOfferCards: View {
    let deviceID: String?
    @Environment(AppModel.self) private var model
    @Environment(\.tn) private var tn

    var body: some View {
        if let clipboard = model.core.plugin(ClipboardPlugin.self) {
            ForEach(clipboard.model.offers.items) { offer in
                if (deviceID == nil || offer.deviceID == deviceID), let device = model.device(offer.deviceID), device.paired {
                    VStack(alignment: .leading, spacing: 8) {
                        Label("Clipboard from \(device.name)", systemImage: "doc.on.clipboard")
                            .font(.subheadline.weight(.semibold))
                        Text(verbatim: offer.preview)
                            .lineLimit(3)
                            .font(.body)
                            .privacySensitive()
                        HStack(spacing: 12) {
                            Button("Copy") { clipboard.copyOffer(offer.id) }
                                .buttonStyle(.borderedProminent)
                            Button("Dismiss") { clipboard.dismissOffer(offer.id) }
                                .buttonStyle(.bordered)
                        }
                    }
                    .padding(12)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(tileShape().fill(tn.tile))
                    .accessibilityElement(children: .contain)
                }
            }
        }
    }
}

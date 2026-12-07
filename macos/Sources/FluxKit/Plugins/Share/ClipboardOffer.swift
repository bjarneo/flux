import Foundation

/// Received over paired TLS. No pasteboard access is needed to preview or dismiss an offer.
public struct ClipboardOffer: Identifiable, Sendable {
    public let id = UUID()
    public let deviceID: String
    let certificate: [UInt8]
    let content: Content
    let expires: Date

    enum Content: Sendable {
        case text(String)
        case image(Data, mime: String)

        var bytes: Int {
            switch self {
            case .text(let text): return text.utf8.count
            case .image(let data, _): return data.count
            }
        }
    }

    public var preview: String {
        switch content {
        case .text(let text): return String(text.prefix(160))
        case .image: return "Clipboard image"
        }
    }
}

/// Bounded and memory-only. Copy consumes exactly the item the user tapped,
/// and only for its original pairing, even if another item arrived meanwhile.
public struct ClipboardOffers {
    public private(set) var items: [ClipboardOffer] = []

    mutating func add(_ offer: ClipboardOffer, now: Date = Date()) {
        prune(now: now)
        let bytes = offer.content.bytes
        let limit = 16 << 20
        guard offer.expires > now, bytes > 0, bytes <= limit else { return }
        var total = items.reduce(bytes) { $0 + $1.content.bytes }
        while items.count >= 32 || total > limit {
            total -= items.removeFirst().content.bytes
        }
        items.append(offer)
    }

    mutating func prune(now: Date) { items.removeAll { $0.expires <= now } }
    mutating func clear(device: String) { items.removeAll { $0.deviceID == device } }
    mutating func dismiss(_ id: UUID) { items.removeAll { $0.id == id } }

    mutating func take(_ id: UUID, now: Date = Date(), paired: (ClipboardOffer) -> Bool) -> ClipboardOffer? {
        guard let index = items.firstIndex(where: { $0.id == id }) else { return nil }
        let offer = items.remove(at: index)
        return offer.expires > now && paired(offer) ? offer : nil
    }
}

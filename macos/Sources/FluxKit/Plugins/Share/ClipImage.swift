import Crypto
import Foundation
import ImageIO
#if os(iOS)
import UIKit
#else
import AppKit
#endif
import UniformTypeIdentifiers

/// Images on the clipboard: flux.clipboard.image, like in Flux for Android.
/// The payload is a PNG, JPEG, GIF, or WebP image, and the body names its
/// MIME type: {"mime": "image/png"}.
public enum ClipImage {
    /// The largest image that Flux syncs. fluxd and Android use the same limit.
    public static let maxBytes: Int64 = 16 << 20

    /// The image types that Flux syncs.
    public static let types = ["image/png", "image/jpeg", "image/gif", "image/webp"]

    /// The tunnel error for an image that this device does not take.
    static let rejected = "the phone does not accept this clipboard image"

    /// The packet that offers an image on a payload port. A `manual` image,
    /// which the user sent, goes on the clipboard of the computer also while
    /// its automatic sync is off.
    public static func packet(mime: String, size: Int64, port: Int, id: Int64 = Packet.now(), manual: Bool = false) -> Packet {
        let body: [String: Any?] = manual ? ["mime": mime, "manual": true] : ["mime": mime]
        return Packet(PacketType.fluxClipboardImage, body, id: id, payloadSize: size, payloadPort: port)
    }

    /// Reports whether the packet carries an image that Flux takes: a
    /// payload of 1 byte up to `maxBytes`.
    static func accepts(_ p: Packet) -> Bool {
        p.hasPayload && p.payloadSize > 0 && p.payloadSize <= maxBytes
    }

    /// A phone offers a port. A desktop gives us a tunnel token instead.
    static func accepts(_ p: Packet, direct: Bool) -> Bool {
        guard accepts(p) else { return false }
        if !direct { return p.payloadTunnel != nil && p.payloadPort == 0 }
        return p.payloadTunnel == nil && payloadPorts.contains(p.payloadPort) && types.contains(p.string("mime") ?? "")
    }

    /// Check the type without decoding the pixels of an untrusted image.
    static func matches(_ data: Data, mime: String) -> Bool {
        guard let source = CGImageSourceCreateWithData(data as CFData, nil),
              let type = CGImageSourceGetType(source) else { return false }
        return type as String == pasteboardType(mime) && CGImageSourceGetCount(source) > 0
    }

    /// The type of the image in the packet. An unknown type is PNG, like on Android.
    static func mime(of p: Packet) -> String {
        p.string("mime").flatMap { types.contains($0) ? $0 : nil } ?? "image/png"
    }

    /// The pasteboard type of an image type.
    static func pasteboardType(_ mime: String) -> String {
        UTType(mimeType: mime, conformingTo: .image)?.identifier ?? UTType.png.identifier
    }

    /// The chat uses the same choice as automatic sync, including GIF and WebP.
    public static func hasImage(_ types: [String]) -> Bool {
        pick(types) != nil
    }

    /// What goes out for the types of the first pasteboard item.
    enum Pick: Equatable {
        /// The data of the pasteboard type goes out as is.
        case data(type: String, mime: String)
        /// An image in another format goes out as a PNG.
        case convert
    }

    /// Picks the image to send from the types of the first pasteboard item.
    /// Text wins over an image, like on Android, where an item with text is
    /// text. A type that the computer reads wins over one that it does not.
    static func pick(_ pasteboardTypes: [String]) -> Pick? {
        // Finder copies file references, which can also carry a preview.
        guard !pasteboardTypes.contains(UTType.fileURL.identifier) else { return nil }
        let list = pasteboardTypes.compactMap { UTType($0) }
        if list.contains(where: { $0.conforms(to: .text) }) { return nil }
        for type in list {
            if let mime = type.preferredMIMEType, types.contains(mime) { return .data(type: type.identifier, mime: mime) }
        }
        return list.contains { $0.conforms(to: .image) } ? .convert : nil
    }
}

/// The image of the general pasteboard.
enum ClipboardImage {
    /// An image that the pasteboard holds.
    struct Image {
        let data: Data
        let mime: String
    }

    #if os(macOS)
    @MainActor
    static func pick(_ pb: NSPasteboard) -> ClipImage.Pick? {
        let types = pb.pasteboardItems?.first?.types ?? []
        return ClipImage.pick(types.map(\.rawValue))
    }

    @MainActor
    static func read(from pb: NSPasteboard) -> Image? {
        guard let pick = pick(pb), let item = pb.pasteboardItems?.first else { return nil }
        switch pick {
        case .data(let type, let mime):
            return item.data(forType: .init(type)).map { Image(data: $0, mime: mime) }
        case .convert:
            guard let data = item.data(forType: .tiff), let bitmap = NSBitmapImageRep(data: data),
                  let png = bitmap.representation(using: .png, properties: [:]) else { return nil }
            return Image(data: png, mime: "image/png")
        }
    }

    @MainActor
    static func write(_ data: Data, mime: String, to pb: NSPasteboard) {
        pb.clearContents()
        pb.setData(data, forType: .init(ClipImage.pasteboardType(mime)))
    }
    #else
    /// Reports whether the pasteboard holds an image, without reading it,
    /// so without the paste prompt of iOS.
    @MainActor
    static var available: Bool {
        let pb = UIPasteboard.general
        return pb.hasImages && ClipImage.pick(pb.types) != nil
    }

    /// Reads the image on the pasteboard, or nil when it holds text or no image.
    @MainActor
    static func read() -> Image? {
        let pb = UIPasteboard.general
        guard pb.hasImages, let pick = ClipImage.pick(pb.types) else { return nil }
        switch pick {
        case .data(let type, let mime):
            return pb.data(forPasteboardType: type).map { Image(data: $0, mime: mime) }
        case .convert:
            return pb.image?.pngData().map { Image(data: $0, mime: "image/png") }
        }
    }

    /// Puts an image from a computer on the pasteboard in its own format.
    /// It stays on this iPhone, like the text.
    @MainActor
    static func write(_ data: Data, mime: String) {
        UIPasteboard.general.setItems([[ClipImage.pasteboardType(mime): data]], options: [.localOnly: true])
    }

    #endif

    /// Identifies an image, so that an image from a computer does not go back.
    static func digest(_ data: Data) -> Data { Data(SHA256.hash(data: data)) }
}

/// Moves clipboard images between this device and a computer.
enum ClipImageTransfer {
    /// Receives an image through a desktop tunnel or directly from Android.
    /// `register` keeps the stream, so that an unpair ends it. It returns
    /// false when the computer is no longer paired.
    static func receive(_ p: Packet, directAddress: String?, tls: FluxTLS, cert: [UInt8], register: (TLSStream) -> Bool,
                        announce: @escaping @Sendable (Packet) -> Void) async throws -> Data {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("flux-clip-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let file = dir.appendingPathComponent("image")
        guard FileManager.default.createFile(atPath: file.path, contents: nil) else { throw FluxError("cannot create \(file.path)") }
        let handle = try FileHandle(forWritingTo: file)
        do {
            let stream: TLSStream
            if let address = directAddress, p.payloadTunnel == nil {
                stream = try await PayloadServer.connect(tls: tls, expected: cert, address: address, port: p.payloadPort)
            } else if directAddress == nil, let token = p.payloadTunnel {
                stream = try await Tunnel.accept(tls: tls, expected: cert, token: token, announce: announce)
            } else {
                throw FluxError("invalid clipboard image offer")
            }
            guard register(stream) else {
                await stream.discard()
                throw FluxError("the computer is not paired")
            }
            let channel = stream.channel.channel
            let timeout = channel.eventLoop.scheduleTask(in: .seconds(30)) { channel.close(promise: nil) }
            defer { timeout.cancel() }
            try await stream.receive(into: handle, size: p.payloadSize)
            try handle.close()
        } catch {
            try? handle.close()
            throw error
        }
        let data = try Data(contentsOf: file)
        guard Int64(data.count) == p.payloadSize else { throw FluxError("received \(data.count) of \(p.payloadSize) bytes") }
        guard ClipImage.matches(data, mime: ClipImage.mime(of: p)) else { throw FluxError("invalid clipboard image") }
        return data
    }

    /// Offers the image to 1 computer on a payload port and streams it
    /// when the computer connects with its paired certificate.
    static func send(_ file: URL, size: Int64, mime: String, to deviceId: String, cert: [UInt8], core: FluxCore, manual: Bool = false) async throws {
        let handle = try FileHandle(forReadingFrom: file)
        defer { try? handle.close() }
        let server = try await PayloadServer.open(tls: core.tls, expected: cert)
        let offer = ClipImage.packet(mime: mime, size: size, port: server.port, manual: manual)
        let link = core.withDevice(deviceId) { device -> Link? in
            guard device.certificate == cert, device.accepts(offer.type), device.send(offer) else { return nil }
            return device.link
        } ?? nil
        guard let link else {
            server.close()
            throw FluxError("Not connected")
        }
        let stream = try await server.accept(timeout: .seconds(30))
        guard manual || core.plugin(ClipboardPlugin.self)?.sync == true,
              core.withDevice(deviceId, { $0.paired && $0.link === link && $0.certificate == cert }) == true else {
            await stream.discard()
            throw FluxError("clipboard transfer cancelled")
        }
        try await stream.send(from: handle, size: size)
    }
}

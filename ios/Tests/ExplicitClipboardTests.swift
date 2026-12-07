import FluxKit
import UIKit
import XCTest

@MainActor
final class ExplicitClipboardTests: XCTestCase {
    /// Exercise both receiver routes in the foreground, where an accidental
    /// fallback to ordinary clipboard sync would write to the pasteboard.
    func testManualPacketsOfferSeparateItemsWithoutCopying() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        let suite = "org.omarchy.flux.test." + UUID().uuidString
        defer {
            try? FileManager.default.removeItem(at: dir)
            UserDefaults().removePersistentDomain(forName: suite)
        }
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let trusted = #"[{"id":"desk","name":"Test desk","type":"desktop","certificate":"AQ==","isFlux":true}]"#
        try Data(trusted.utf8).write(to: dir.appendingPathComponent("trusted.json"))
        let clipboard = ClipboardPlugin(images: true), share = SharePlugin()
        let core = try FluxCore(paths: FluxPaths(data: dir, suite: suite), plugins: [clipboard, share])
        let device = try XCTUnwrap(core.withDevice("desk") { $0 })
        clipboard.setActive(true)
        let before = UIPasteboard.general.changeCount
        clipboard.handle(Packet(PacketType.clipboard, ["content": "first", "manual": true]), from: device)
        share.handle(Packet(PacketType.share, ["text": "second", "manual": true]), from: device)
        // The handlers post their UI changes on the main queue, in packet order.
        await flushMainQueue()
        XCTAssertEqual(clipboard.model.offers.items.map(\.preview), ["first", "second"])
        XCTAssertEqual(UIPasteboard.general.changeCount, before)
        let first = try XCTUnwrap(clipboard.model.offers.items.first)
        core.unpair("desk")
        clipboard.copyOffer(first.id)
        await flushMainQueue()
        XCTAssertTrue(clipboard.model.offers.items.isEmpty)
        XCTAssertEqual(UIPasteboard.general.changeCount, before, "a stale Copy button after unpair must never write")
    }

    private func flushMainQueue() async {
        await withCheckedContinuation { continuation in
            DispatchQueue.main.async { continuation.resume() }
        }
    }
}

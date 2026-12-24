#if os(macOS)
import AppKit
import XCTest
@testable import FluxKit

/// Run with scripts/test-direct-clipboard.sh. The peer is the Android JVM test.
final class ClipboardInteropTests: XCTestCase {
    @MainActor
    func testKotlin() async throws {
        guard let path = ProcessInfo.processInfo.environment["FLUX_CLIPBOARD_TEST_DIR"] else {
            throw XCTSkip("requires the Android JVM peer")
        }
        let dir = URL(fileURLWithPath: path)
        let suite = "org.omarchy.flux.test." + UUID().uuidString
        let plugin = ClipboardPlugin(images: true)
        let pb = NSPasteboard.withUniqueName()
        defer { pb.releaseGlobally() }
        plugin.clipboard.board = pb

        func waitFor(_ message: String, _ check: () -> Bool) async throws {
            let deadline = ContinuousClock.now + .seconds(30)
            while !check() {
                if ContinuousClock.now > deadline { throw FluxError(message) }
                try await Task.sleep(for: .milliseconds(25))
            }
        }
        let port = dir.appendingPathComponent("udp")
        try await waitFor("JVM") { FileManager.default.fileExists(atPath: port.path) }
        var config = LanConfig()
        config.loopbackOnly = true
        config.udpPort = 0
        config.peerUDPPort = try XCTUnwrap(Int(String(contentsOf: port, encoding: .utf8)))
        config.tcpPorts = 0...0
        let core = try FluxCore(paths: FluxPaths(data: dir, suite: suite), lanConfig: config, plugins: [plugin])
        defer {
            core.stop()
            UserDefaults().removePersistentDomain(forName: suite)
        }
        core.start()
        try await waitFor("phone request") { core.state.devices.first?.pairState == .incoming }
        let d = try XCTUnwrap(core.state.devices.first)
        let key = try String(contentsOf: dir.appendingPathComponent("key"), encoding: .utf8)
        guard d.ip == "127.0.0.1", d.clipboardOnly, d.pairKey == key else { throw FluxError("key or role mismatch") }
        core.acceptPair(d.id)
        try await waitFor("phone text") { pb.string(forType: .string) == "Kotlin 📋" }
        plugin.clipboard.write("Swift 📋")
        try await waitFor("phone image") { plugin.clipboard.readImage() != nil }
        let png = try XCTUnwrap(plugin.clipboard.readImage())
        plugin.clipboard.writeImage(png.data, mime: png.mime)
        try await waitFor("unpair") { core.trust.get(d.id) == nil }
    }
}
#endif

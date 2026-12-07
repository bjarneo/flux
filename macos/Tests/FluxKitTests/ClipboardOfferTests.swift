import XCTest
@testable import FluxKit

final class ClipboardOfferTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 100)

    private func offer(_ text: String, device: String = "desk") -> ClipboardOffer {
        ClipboardOffer(deviceID: device, certificate: [1], content: .text(text), expires: now.addingTimeInterval(10))
    }

    func testCopyConsumesOnlyTheSelectedItemOnce() throws {
        var inbox = ClipboardOffers()
        let first = offer("first"), second = offer("second"), other = offer("another pairing", device: "other")
        for item in [first, second, other] { inbox.add(item, now: now) }
        let picked = try XCTUnwrap(inbox.take(first.id, now: now, paired: { $0.deviceID == "desk" && $0.certificate == [1] }))
        guard case .text("first") = picked.content else { return XCTFail("Copy used the latest text instead of the selected item") }
        XCTAssertNil(inbox.take(first.id, now: now, paired: { _ in true }), "a duplicate tap cannot copy twice")
        inbox.dismiss(second.id)
        XCTAssertNil(inbox.take(second.id, now: now, paired: { _ in true }), "a dismissed item cannot be copied")
        XCTAssertEqual(inbox.items.map(\.id), [other.id])
    }

    func testStaleActionsCannotCopyAfterExpiryOrChangeOfPairing() {
        var inbox = ClipboardOffers()
        let expired = offer("expired"), replaced = offer("changed pin"), unpaired = offer("unpaired")
        for item in [expired, replaced, unpaired] { inbox.add(item, now: now) }
        XCTAssertNil(inbox.take(expired.id, now: expired.expires, paired: { _ in true }))
        XCTAssertNil(inbox.take(replaced.id, now: now, paired: { $0.certificate == [2] }))
        inbox.clear(device: "desk")
        XCTAssertNil(inbox.take(unpaired.id, now: now, paired: { _ in true }))
    }
}

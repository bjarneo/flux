import FluxKit
import XCTest
@testable import Flux

final class WakeRegistrationTests: XCTestCase {
    func testOptOutAndSystemDenialNeverForwardAnExistingToken() throws {
        for (enabled, permitted) in [(false, true), (true, false)] {
            let packet = try XCTUnwrap(WakeAlerts.registration(enabled: enabled, permitted: permitted, token: "old",
                                                               agentInput: true, agentDone: true))
            XCTAssertEqual(packet.body, ["token": .string("")])
        }
    }

    func testAnOptedInPhoneDoesNotPurgeQueuedWorkWhileAppleResponds() {
        XCTAssertNil(WakeAlerts.registration(enabled: true, permitted: nil, token: "old", agentInput: false, agentDone: false))
        XCTAssertNil(WakeAlerts.registration(enabled: true, permitted: true, token: nil, agentInput: false, agentDone: false))
    }

    func testFreshRegistrationPreservesIndependentAgentAlertChoices() throws {
        let packet = try XCTUnwrap(WakeAlerts.registration(enabled: true, permitted: true, token: "current",
                                                           agentInput: false, agentDone: true))
        XCTAssertEqual(packet.body, ["token": .string("current"), "agentInput": .bool(false), "agentDone": .bool(true)])
    }
}

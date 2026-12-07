import XCTest

final class WakeSettingsTests: XCTestCase {
    @MainActor
    func testPairedComputerWakeConsent() throws {
        continueAfterFailure = false
        let app = XCUIApplication()
        app.launchArguments = ["-FLUX_DEMO", "1", "-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        app.tabBars.buttons["Computers"].tap()
        let laptop = app.buttons.matching(NSPredicate(format: "label CONTAINS[c] %@", "omarchy")).firstMatch
        XCTAssertTrue(laptop.waitForExistence(timeout: 5))
        laptop.press(forDuration: 1)
        app.buttons["Details and approvals"].tap()

        let wake = app.switches["Wake alerts"]
        XCTAssertTrue(wake.waitForExistence(timeout: 5))
        XCTAssertEqual(wake.value as? String, "0", "A paired computer is not by itself consent to APNs")
        XCTAssertFalse(wake.isEnabled, "Opening a sample computer cannot register a token")
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "Content and approvals stay on the paired connection")).firstMatch.exists)
        let image = XCTAttachment(screenshot: app.screenshot())
        image.name = "Paired computer wake consent"
        image.lifetime = .keepAlways
        add(image)
    }
}

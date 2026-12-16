import XCTest

/// Live UI test: drives the real pairing flow on the Simulator against a sandboxed bridge.
/// Requires /tmp/hh (see README "Live testing"); a host-side watcher enrolls the keys the app prints.
final class LiveUITests: XCTestCase {
    let dir = "/tmp/hh"

    private func shot(_ name: String) {
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: "\(dir)/\(name).png"))
    }

    private func posts() -> Int {
        ((try? String(contentsOfFile: "\(dir)/.config/herdr-bridge/audit.log", encoding: .utf8)) ?? "").components(separatedBy: "\n").filter { $0.contains("\"POST\"") && $0.contains("\"status\":200") }.count
    }

    func testPairAndApprove() throws {
        let app = XCUIApplication()
        app.launchArguments = ["-appLock", "NO"]
        app.launch()

        app.buttons["Pair manually (advanced)"].tap()
        let url = app.textFields["https://my-mac.tailnet.ts.net"]
        XCTAssertTrue(url.waitForExistence(timeout: 10))
        shot("01-setup-empty")
        url.tap()
        if let cur = url.value as? String, cur != url.placeholderValue, !cur.isEmpty {
            url.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: cur.count))
        }
        url.typeText("http://127.0.0.1:7777")
        app.buttons["Create keys"].tap()
        let ret = app.keyboards.buttons.matching(NSPredicate(format: "label ==[c] 'return'")).firstMatch
        if ret.exists { ret.tap() }
        let any = { (p: String) in app.descendants(matching: .any).matching(NSPredicate(format: p)) }
        let found = any("label BEGINSWITH 'herdr-bridge devices add' OR value BEGINSWITH 'herdr-bridge devices add'").firstMatch.waitForExistence(timeout: 5)
        if !found { try? app.debugDescription.write(toFile: "\(dir)/tree.txt", atomically: true, encoding: .utf8) }
        XCTAssertTrue(found)
        shot("setup")

        var cmds: [String] = []
        for _ in 0..<3 {
            for e in any("label BEGINSWITH 'herdr-bridge devices add' OR value BEGINSWITH 'herdr-bridge devices add'").allElementsBoundByIndex {
                let c = e.label.hasPrefix("herdr-bridge") ? e.label : ((e.value as? String) ?? e.label)
                if !cmds.contains(c) { cmds.append(c) }
            }
            if cmds.count == 2 { break }
            app.swipeUp()
        }
        try? cmds.joined(separator: "\n---\n").write(toFile: "\(dir)/cmds-debug.txt", atomically: true, encoding: .utf8)
        if cmds.count != 2 { try? app.debugDescription.write(toFile: "\(dir)/tree2.txt", atomically: true, encoding: .utf8) }
        XCTAssertEqual(cmds.count, 2, "expected the read and write pairing commands")
        shot("02-setup-keys")
        guard cmds.count == 2 else { return }
        try cmds.joined(separator: "\n").write(toFile: "\(dir)/pair.txt", atomically: true, encoding: .utf8)
        let deadline = Date().addingTimeInterval(60)
        while !FileManager.default.fileExists(atPath: "\(dir)/enrolled"), Date() < deadline { Thread.sleep(forTimeInterval: 0.5) }
        XCTAssertTrue(FileManager.default.fileExists(atPath: "\(dir)/enrolled"), "host did not enroll keys")

        app.swipeUp()
        app.buttons["Connect"].tap()
        let row = app.staticTexts["claude"].firstMatch
        let ok = row.waitForExistence(timeout: 15)
        if !ok { try? app.debugDescription.write(toFile: "\(dir)/tree3.txt", atomically: true, encoding: .utf8) }
        XCTAssertTrue(ok, "agent list should load")
        shot("03-agent-list")
        row.tap()

        let yes = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Yes'")).firstMatch
        XCTAssertTrue(yes.waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS 'wants to run'")).firstMatch.waitForExistence(timeout: 10))
        XCTAssertFalse(app.staticTexts.containing(NSPredicate(format: "label CONTAINS 'sk-abcdef'")).firstMatch.exists, "secret must be redacted")
        shot("04-agent-detail")
        let before = posts()
        yes.tap()
        Thread.sleep(forTimeInterval: 2)
        app.buttons["More keys"].tap()
        let retBtn = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Return'")).firstMatch
        XCTAssertTrue(retBtn.waitForExistence(timeout: 10))
        retBtn.tap() // the stub reads lines; real agents take the single key
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS 'got:[y]'")).firstMatch.waitForExistence(timeout: 15), "approval must reach the agent")
        shot("05-after-yes")
        XCTAssertEqual(posts(), before + 2, "exactly two writes: y, return")

        let field = app.textFields["Message the agent"]
        if field.exists { field.tap(); field.typeText("hello from sim"); shot("06-keyboard") }

        app.terminate()
        app.launchArguments = ["-appLock", "NO", "-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXL"]
        app.launch()
        XCTAssertTrue(app.staticTexts["claude"].firstMatch.waitForExistence(timeout: 15))
        shot("09-list-large-text")
        app.staticTexts["claude"].firstMatch.tap(); Thread.sleep(forTimeInterval: 3)
        shot("10-detail-large-text")
    }

    /// QR flow minus the camera (the Simulator has none): the host writes `herdr-bridge pair --text` output to /tmp/hh/pair-code.txt.
    func testPairWithCode() throws {
        let app = XCUIApplication()
        app.launchArguments = ["-appLock", "NO"]
        app.launch()
        let code = try String(contentsOfFile: "\(dir)/pair-code.txt", encoding: .utf8).trimmingCharacters(in: .whitespacesAndNewlines)
        let field = app.textFields["pairingCode"]
        XCTAssertTrue(field.waitForExistence(timeout: 10))
        shot("11-pair-setup")
        field.tap()
        field.typeText(code)
        shot("12-pair-code-typed")
        app.buttons["Continue"].tap()
        let pair = app.buttons["Pair"]
        XCTAssertTrue(pair.waitForExistence(timeout: 5), "confirmation must name the host before pairing")
        shot("13-pair-confirm")
        pair.tap()
        XCTAssertTrue(field.waitForNonExistence(timeout: 20), "setup should give way to the agent list")
        shot("14-paired")
    }

    /// Pairs by pasted code, then captures the main screens. Output names are prefixed with the env var SHOT_PREFIX (default "ui").
    func testScreens() throws {
        let app = XCUIApplication()
        app.launchArguments = ["-appLock", "NO"]
        app.launch()
        let prefix = ProcessInfo.processInfo.environment["SHOT_PREFIX"] ?? "ui"
        let code = try String(contentsOfFile: "\(dir)/pair-code.txt", encoding: .utf8).trimmingCharacters(in: .whitespacesAndNewlines)
        let field = app.textFields["pairingCode"]
        if field.waitForExistence(timeout: 8) {
            shot("\(prefix)-setup")
            field.tap(); field.typeText(code)
            app.buttons["Continue"].tap()
            let pair = app.buttons["Pair"]
            XCTAssertTrue(pair.waitForExistence(timeout: 5))
            pair.tap()
            XCTAssertTrue(field.waitForNonExistence(timeout: 20))
        }
        XCTAssertTrue(app.staticTexts["payments-api"].firstMatch.waitForExistence(timeout: 15))
        Thread.sleep(forTimeInterval: 3)
        shot("\(prefix)-list")
        app.staticTexts["payments-api"].firstMatch.tap(); Thread.sleep(forTimeInterval: 3)
        shot("\(prefix)-detail-blocked")
        app.navigationBars.buttons.element(boundBy: 0).tap()
        app.staticTexts["infra-tf"].firstMatch.tap(); Thread.sleep(forTimeInterval: 3)
        shot("\(prefix)-detail-working")
        app.navigationBars.buttons.element(boundBy: 0).tap()
        app.staticTexts["docs-site"].firstMatch.tap(); Thread.sleep(forTimeInterval: 3)
        shot("\(prefix)-detail-idle")
        app.navigationBars.buttons.element(boundBy: 0).tap()
        app.buttons["Settings"].tap(); Thread.sleep(forTimeInterval: 1)
        shot("\(prefix)-settings")
    }

    /// Run after testPairAndApprove (keys persist) with `xcrun simctl ui <udid> appearance dark`.
    func testDarkScreens() {
        let app = XCUIApplication()
        app.launchArguments = ["-appLock", "NO"]
        app.launch()
        XCTAssertTrue(app.staticTexts["claude"].firstMatch.waitForExistence(timeout: 15))
        shot("07-list-dark")
        app.staticTexts["claude"].firstMatch.tap(); Thread.sleep(forTimeInterval: 3)
        shot("08-detail-dark")
    }
}

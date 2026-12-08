import UIKit
import XCTest

@MainActor
final class RoleProbeUITests: XCTestCase {
    private static let client = URL(filePath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
    private static let fixtures = client.appending(path: "CompanionKit/Tests/CompanionKitTests/Fixtures").path()
    private static let roles = client.deletingLastPathComponent().appending(path: "design/system/tokens/roles.json")
    private static let pairLink = "clubmate://pair?v=1&c=ABCDEF&h=100.101.1.2&p=47622&id=mac-mock&n=Mac%20Studio&e=4000000000"

    private struct Stop {
        let name: String
        let target: String
        var extra: [String] = []
        let card: String?
        var selected: String?
        var search: String?
        var tap: String?
    }

    private struct Probe {
        let role: String
        let rect: CGRect
        let want: [Int]
        let got: [Int]

        var drift: Bool {
            got.count != 3 || zip(want, got).contains { abs($0 - $1) > 3 }
        }
    }

    override func setUpWithError() throws {
        continueAfterFailure = true
        XCUIDevice.shared.orientation = UIDevice.current.userInterfaceIdiom == .pad ? .landscapeLeft : .portrait
    }

    override func tearDown() {
        XCUIDevice.shared.orientation = .portrait
    }

    func testListColumnsPaintTheirRolesInLight() throws {
        try probe(dark: false)
    }

    func testListColumnsPaintTheirRolesInDark() throws {
        try probe(dark: true)
    }

    func testAccentColourIsTheAccentRole() {
        let app = launchAccentProbe(tinted: false)
        expectSwatches(["accentColor", "bar"], equal: "accent", at: "content", in: app)
    }

    func testAccentColourFollowsARootTintInContentSheetAndBar() {
        let app = launchAccentProbe(tinted: true)
        expectSwatches(["accentColor", "bar"], equal: "tint", at: "content", in: app)
        app.buttons["Open sheet"].firstMatch.tap()
        expectSwatches(["accentColor", "bar"], equal: "tint", at: "sheet", in: app)
    }

    func testBehindASheetTheAccentWashDimsAndTheSteadyWashDoesNot() {
        let app = launchAccentProbe(tinted: false, halfSheet: true)
        let swatches = ["tint", "accentWash", "accentWashSteady"].map { app.descendants(matching: .any)["probe.content.\($0)"].firstMatch }
        XCTAssertTrue(wait(timeout: 20) { swatches.allSatisfy { $0.exists && $0.isHittable } })
        var rects = swatches.map { $0.frame.insetBy(dx: 6, dy: 4) }
        rects.append(rects[0].offsetBy(dx: swatches[0].frame.width * 2, dy: 0))
        var read: [[Int]] = []
        func still(_ matches: @escaping (_ tint: [Int], _ wash: [Int], _ steady: [Int], _ ground: [Int]) -> Bool) -> Bool {
            wait(timeout: 20) {
                let image = self.upright(XCUIScreen.main.screenshot())
                let next = rects.map { self.mode($0, in: image) }
                defer { read = next }
                return next == read && next.allSatisfy { $0.count == 3 } && matches(next[0], next[1], next[2], next[3])
            }
        }
        XCTAssertTrue(still { _, wash, steady, ground in !self.differs(wash, steady) && self.differs(wash, ground) }, "before the sheet: \(read.map(hex))")
        app.buttons["Open sheet"].firstMatch.tap()
        XCTAssertTrue(app.descendants(matching: .any)["probe.sheet.accentWash"].firstMatch.waitForExistence(timeout: 10))
        let dimmed = still { tint, wash, steady, ground in !self.differs(steady, self.blend(tint, 0.18, over: ground)) && self.differs(wash, steady) }
        XCTAssertTrue(dimmed, "behind the sheet, tint, wash, steady, ground: \(read.map(hex))")
    }

    func testRowChevronInkFollowsTheRowItSitsInInLight() throws {
        try probeChevrons(dark: false)
    }

    func testRowChevronInkFollowsTheRowItSitsInInDark() throws {
        try probeChevrons(dark: true)
    }

    private func probeChevrons(dark: Bool) throws {
        let rowFaint = try rowFaintAmount()
        let traits = UITraitCollection(userInterfaceStyle: dark ? .dark : .light)
        let pad = UIDevice.current.userInterfaceIdiom == .pad
        if pad { XCUIDevice.shared.orientation = .portrait }
        let stops: [(stop: Stop, rows: [(key: String, inRow: Bool)])] = pad ? [
            (Stop(name: "Cron", target: "more/cron", card: nil), [("Poll CI for main", true), ("Weekly backlog review", false)]),
        ] : [
            (Stop(name: "Wiki", target: "tab:wiki", extra: ["-wiki", "YES"], card: nil), [("Checkout flow", false)]),
            (Stop(name: "Agents", target: "tab:agents", card: nil), [("row.agt_0000000000000006", true)]),
        ]
        for (stop, rows) in stops {
            let app = launch(stop, dark: dark)
            for row in rows {
                let element = cell(row.key, in: app)
                var got: [Int] = []
                var want: [Int] = []
                let matched = wait(timeout: 20) {
                    guard element.exists, element.isHittable else { return false }
                    let frame = element.frame
                    let area = CGRect(x: frame.maxX - 40, y: frame.minY + 4, width: 32, height: frame.height - 8)
                    let read = self.inkAndGround(area, in: self.upright(XCUIScreen.main.screenshot()))
                    guard let ink = read.ink else { return false }
                    got = ink
                    let source = self.parts((row.inRow ? UIColor.label : UIColor.tertiaryLabel).resolvedColor(with: traits))
                    want = self.blend(source.rgb, row.inRow ? rowFaint : source.alpha, over: read.ground)
                    return !self.differs(got, want)
                }
                let tag = "chevron-\(dark ? "dark" : "light")"
                if !matched { keep(tag, stop, settled: false) }
                XCTAssertTrue(matched, "\(tag) \(stop.name) \(row.key): want \(hex(want)), got \(hex(got))")
            }
            app.terminate()
        }
    }

    func testRowFaintIsTheTertiaryOfAListRowButton() {
        let app = launchAccentProbe(tinted: false)
        let rows = ["tertiaryInRow", "rowFaint"].map { app.buttons["probe.content.\($0)"].firstMatch }
        XCTAssertTrue(rows.allSatisfy { $0.waitForExistence(timeout: 20) })
        var read: [[Int]] = []
        let equal = wait {
            let image = self.upright(XCUIScreen.main.screenshot())
            read = rows.map { self.mode($0.frame.insetBy(dx: 40, dy: 8), in: image) }
            return read[0].count == 3 && read[0] != [255, 255, 255] && !self.differs(read[0], read[1])
        }
        XCTAssertTrue(equal, "tertiary \(hex(read.first ?? [])), rowFaint \(hex(read.last ?? [])) at \(rows.map(\.frame))")
    }

    private func launchAccentProbe(tinted: Bool, halfSheet: Bool = false) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-accentProbe", "YES", "-probeTint", tinted ? "YES" : "NO", "-probeHalfSheet", halfSheet ? "YES" : "NO"]
        app.launch()
        return app
    }

    private func expectSwatches(_ keys: [String], equal reference: String, at place: String, in app: XCUIApplication) {
        var read: [String: [Int]] = [:]
        let settled = wait(timeout: 20) {
            let swatches = (keys + [reference, "accent"]).map { ($0, app.descendants(matching: .any)["probe.\(place).\($0)"].firstMatch) }
            guard swatches.allSatisfy({ $0.1.exists && $0.1.isHittable }) else { return false }
            let image = self.upright(XCUIScreen.main.screenshot())
            read = Dictionary(swatches.map { ($0.0, self.mode($0.1.frame.insetBy(dx: 6, dy: 4), in: image)) }, uniquingKeysWith: { first, _ in first })
            guard let want = read[reference], let accent = read["accent"], want.count == 3, accent.count == 3 else { return false }
            let distinct = reference == "accent" || self.differs(want, accent)
            return distinct && keys.allSatisfy { !self.differs(read[$0] ?? [], want) }
        }
        XCTAssertTrue(settled, "\(place): \(read.mapValues { $0.isEmpty ? "nothing" : hex($0) })")
    }

    private func differs(_ a: [Int], _ b: [Int]) -> Bool {
        a.count != 3 || zip(a, b).contains { abs($0 - $1) > 3 }
    }

    private var stops: [Stop] {
        if UIDevice.current.userInterfaceIdiom == .pad {
            return [
                Stop(name: "Agents", target: "agents/agt_0000000000000006", card: "row.agt_0000000000000004", selected: "row.agt_0000000000000006"),
                Stop(name: "Backlog", target: "backlog/7", card: "Split checkout.go", selected: "Retry the charge step on 502"),
                Stop(name: "Inbox", target: "inbox", card: "Should I add retries"),
                Stop(name: "Wiki", target: "tab:wiki", extra: ["-wiki", "YES"], card: "Retry notes", selected: "Checkout flow", tap: "Checkout flow"),
                Stop(name: "Search", target: "agents/agt_0000000000000004", card: nil, selected: "row.agt_0000000000000004", search: "stock"),
                Stop(name: "More", target: "more/cron", card: "Processes", selected: "Cron"),
            ]
        }
        return [
            Stop(name: "Agents", target: "tab:agents", card: "row.agt_0000000000000006"),
            Stop(name: "Backlog", target: "tab:backlog", card: "Retry the charge step on 502"),
            Stop(name: "Inbox", target: "inbox", card: "Should I add retries"),
            Stop(name: "Wiki", target: "tab:wiki", extra: ["-wiki", "YES"], card: "Checkout flow"),
            Stop(name: "Search", target: "tab:agents", card: "row.agt_0000000000000004", search: "stock"),
            Stop(name: "More", target: "tab:more", card: "Processes"),
        ]
    }

    private func probe(dark: Bool) throws {
        let roles = try phoneRoles()
        let tag = "\(UIDevice.current.userInterfaceIdiom == .pad ? "ipad" : "iphone")-\(dark ? "dark" : "light")"
        for stop in stops {
            let app = launch(stop, dark: dark)
            let anchor = try XCTUnwrap(stop.selected ?? stop.card)
            guard let list = open(stop, anchor: anchor, in: app) else {
                keep(tag, stop, settled: false)
                XCTFail("\(tag) \(stop.name): \(anchor) never showed")
                app.terminate()
                continue
            }
            var probes: [Probe] = []
            let settled = wait {
                let next = self.sample(stop, list: list, roles: roles, dark: dark, in: app)
                guard next.allSatisfy({ $0.got.count == 3 }) else { return false }
                probes = next
                return probes.allSatisfy { !$0.drift }
            }
            keep(tag, stop, settled: settled)
            if probes.isEmpty {
                XCTFail("\(tag) \(stop.name): no sample read a colour")
            }
            for probe in probes where probe.drift {
                XCTFail("\(tag) \(stop.name) \(probe.role): want \(hex(probe.want)), got \(probe.got.isEmpty ? "nothing" : hex(probe.got)) at \(probe.rect)")
            }
            app.terminate()
        }
    }

    private func keep(_ tag: String, _ stop: Stop, settled: Bool) {
        let shot = XCTAttachment(image: upright(XCUIScreen.main.screenshot()))
        shot.name = "role-probe-\(tag)-\(stop.name.lowercased())"
        shot.lifetime = settled ? .deleteOnSuccess : .keepAlways
        add(shot)
    }

    private func upright(_ shot: XCUIScreenshot) -> UIImage {
        let format = UIGraphicsImageRendererFormat()
        format.scale = shot.image.scale
        format.preferredRange = .standard
        return UIGraphicsImageRenderer(size: shot.image.size, format: format).image { _ in shot.image.draw(at: .zero) }
    }

    private func open(_ stop: Stop, anchor: String, in app: XCUIApplication) -> CGRect? {
        if let tap = stop.tap {
            let row = cell(tap, in: app)
            guard row.waitForExistence(timeout: 20) else { return nil }
            row.tap()
            _ = app.navigationBars[tap].waitForExistence(timeout: 10)
        }
        if let query = stop.search {
            let field = app.searchFields["Search sessions"]
            if !field.waitForExistence(timeout: 15) { app.swipeDown() }
            guard field.waitForExistence(timeout: 5) else { return nil }
            field.tap()
            field.typeText(query)
        }
        let row = cell(anchor, in: app)
        guard wait(timeout: 20, { row.exists && row.isHittable && !row.frame.isEmpty }) else { return nil }
        return app.collectionViews.allElementsBoundByIndex.first { $0.frame.contains(row.frame) }?.frame
    }

    private func sample(_ stop: Stop, list: CGRect, roles: [String: [Bool: [Int]]], dark: Bool, in app: XCUIApplication) -> [Probe] {
        let image = upright(XCUIScreen.main.screenshot())
        let anchor = cell(stop.selected ?? stop.card ?? "", in: app).frame
        let gutter = CGRect(x: list.minX + 2, y: anchor.minY + 4, width: 6, height: max(anchor.height - 8, 1))
        var probes = [probe("listGround", gutter, roles: roles, dark: dark, in: image)]
        if let card = stop.card {
            probes.append(probe("surface1", inner(cell(card, in: app).frame), roles: roles, dark: dark, in: image))
        }
        if let selected = stop.selected {
            probes.append(probe("selectedRow", inner(cell(selected, in: app).frame), roles: roles, dark: dark, in: image))
        }
        return probes
    }

    private func probe(_ role: String, _ rect: CGRect, roles: [String: [Bool: [Int]]], dark: Bool, in image: UIImage) -> Probe {
        Probe(role: role, rect: rect, want: roles[role]?[dark] ?? [], got: mode(rect, in: image))
    }

    private func inner(_ frame: CGRect) -> CGRect {
        frame.insetBy(dx: min(24, frame.width / 4), dy: min(6, frame.height / 4))
    }

    private func cell(_ key: String, in app: XCUIApplication) -> XCUIElement {
        app.cells.containing(NSPredicate(format: "identifier == %@ OR label CONTAINS %@", key, key)).firstMatch
    }

    private func mode(_ rect: CGRect, in image: UIImage) -> [Int] {
        colours(rect, in: image).max { $0.value < $1.value }.map { channels($0.key) } ?? []
    }

    private func inkAndGround(_ rect: CGRect, in image: UIImage) -> (ink: [Int]?, ground: [Int]) {
        let counts = colours(rect, in: image)
        guard let top = counts.max(by: { $0.value < $1.value }) else { return (nil, []) }
        let ground = channels(top.key)
        let ink = counts.filter { entry in zip(channels(entry.key), ground).contains { abs($0 - $1) > 20 } }.max { $0.value < $1.value }
        return (ink.map { channels($0.key) }, ground)
    }

    private func channels(_ value: UInt32) -> [Int] {
        [Int(value >> 16 & 0xFF), Int(value >> 8 & 0xFF), Int(value & 0xFF)]
    }

    private func blend(_ top: [Int], _ amount: Double, over bottom: [Int]) -> [Int] {
        zip(top, bottom).map { Int((Double($0) * amount + Double($1) * (1 - amount)).rounded()) }
    }

    private func parts(_ color: UIColor) -> (rgb: [Int], alpha: Double) {
        var r: CGFloat = 0, g: CGFloat = 0, b: CGFloat = 0, a: CGFloat = 0
        color.getRed(&r, green: &g, blue: &b, alpha: &a)
        return ([r, g, b].map { Int(($0 * 255).rounded()) }, a)
    }

    private func rowFaintAmount() throws -> Double {
        let json = try JSONSerialization.jsonObject(with: Data(contentsOf: Self.roles)) as? [String: Any]
        let role = (json?["phone"] as? [String: Any])?["rowFaint"] as? [String: Any]
        return try XCTUnwrap((role?["alpha"] as? [Any])?.last as? Double)
    }

    private func colours(_ rect: CGRect, in image: UIImage) -> [UInt32: Int] {
        guard let cg = image.cgImage, let space = CGColorSpace(name: CGColorSpace.sRGB) else { return [:] }
        let scale = image.scale
        let box = CGRect(x: rect.minX * scale, y: rect.minY * scale, width: rect.width * scale, height: rect.height * scale).integral
            .intersection(CGRect(x: 0, y: 0, width: cg.width, height: cg.height))
        guard !box.isEmpty, let crop = cg.cropping(to: box) else { return [:] }
        let width = crop.width, height = crop.height
        var pixels = [UInt8](repeating: 0, count: width * height * 4)
        let drawn = pixels.withUnsafeMutableBytes { buffer -> Bool in
            guard let context = CGContext(data: buffer.baseAddress, width: width, height: height, bitsPerComponent: 8, bytesPerRow: width * 4, space: space, bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue) else { return false }
            context.draw(crop, in: CGRect(x: 0, y: 0, width: width, height: height))
            return true
        }
        guard drawn else { return [:] }
        var counts: [UInt32: Int] = [:]
        for index in stride(from: 0, to: pixels.count, by: 4) {
            counts[UInt32(pixels[index]) << 16 | UInt32(pixels[index + 1]) << 8 | UInt32(pixels[index + 2]), default: 0] += 1
        }
        return counts
    }

    private func phoneRoles() throws -> [String: [Bool: [Int]]] {
        let json = try JSONSerialization.jsonObject(with: Data(contentsOf: Self.roles)) as? [String: Any]
        let phone = try XCTUnwrap(json?["phone"] as? [String: Any])
        var out: [String: [Bool: [Int]]] = [:]
        for role in ["listGround", "surface1", "selectedRow"] {
            let pair = try XCTUnwrap(phone[role] as? [String: String], role)
            out[role] = [false: try rgb(XCTUnwrap(pair["light"])), true: try rgb(XCTUnwrap(pair["dark"]))]
        }
        return out
    }

    private func rgb(_ text: String) throws -> [Int] {
        let value = try XCTUnwrap(Int(text.dropFirst(), radix: 16), text)
        return [value >> 16 & 0xFF, value >> 8 & 0xFF, value & 0xFF]
    }

    private func hex(_ rgb: [Int]) -> String {
        "#" + rgb.map { String(format: "%02X", $0) }.joined()
    }

    private func wait(timeout: TimeInterval = 8, _ condition: @escaping () -> Bool) -> Bool {
        XCTWaiter().wait(for: [XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in condition() }, object: nil)], timeout: timeout) == .completed
    }

    private func launch(_ stop: Stop, dark: Bool) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-fixtures", Self.fixtures, "-autoConfirmPairing", "YES", "-pair", Self.pairLink, "-open", stop.target, "-appearance", dark ? "dark" : "light"] + stop.extra
        app.launch()
        let window = app.windows.firstMatch
        let landscape = XCUIDevice.shared.orientation.isLandscape
        XCTAssertTrue(wait(timeout: 10) { window.exists && (window.frame.width > window.frame.height) == landscape }, "the app did not turn to the device orientation")
        return app
    }
}

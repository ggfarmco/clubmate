import SwiftUI
import UIKit
import XCTest

import ClubmateDocument

@testable import Companion

final class MonoFontTests: XCTestCase {
    func testBundledMonoResolvesAndStylesInlineCode() throws {
        let font = UIFont(descriptor: UIFontDescriptor(fontAttributes: [.family: BundledFonts.mono]), size: 12)
        XCTAssertEqual(font.familyName, BundledFonts.mono)
        let text = try AttributedString(markdown: "run `go test` now").monoCode()
        let code = try XCTUnwrap(text.runs.first { $0.inlinePresentationIntent?.contains(.code) == true })
        XCTAssertEqual(code.font, .mono(.body))
        XCTAssertNil(text.runs.first { $0.inlinePresentationIntent == nil }?.font)
    }
}

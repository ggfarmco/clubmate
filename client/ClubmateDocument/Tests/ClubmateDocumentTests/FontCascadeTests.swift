import CoreText
import Foundation
import XCTest

@testable import ClubmateDocument

final class FontCascadeTests: XCTestCase {
    override func setUp() {
        XCTAssertTrue(BundledFonts.register())
    }

    func testLettersTheFamilyLacksComeFromTheFallbackInTheSameWeight() throws {
        for bold in [false, true] {
            let font = try XCTUnwrap(FontCascade.font(family: BundledFonts.atkinson, fallback: "", size: 13, bold: bold))
            let runs = Self.runs("Build Сборка", font)
            XCTAssertEqual(runs.map(\.family), [BundledFonts.atkinson, BundledFonts.mono])
            for run in runs {
                XCTAssertEqual(run.weight > 0.2, bold, "\(run.family) bold \(bold): weight \(run.weight)")
            }
        }
    }

    func testChosenFallbackGoesFirstAndAMissingOneIsSkipped() throws {
        XCTAssertEqual(FontCascade.chain(family: BundledFonts.atkinson, fallback: "Menlo"), ["Menlo", BundledFonts.mono])
        XCTAssertEqual(FontCascade.chain(family: BundledFonts.atkinson, fallback: "No Such Font 7"), [BundledFonts.mono])
        XCTAssertEqual(FontCascade.chain(family: BundledFonts.mono, fallback: ""), [])
        XCTAssertNil(FontCascade.font(family: "No Such Font 7", fallback: "", size: 13, bold: false))
        let font = try XCTUnwrap(FontCascade.font(family: BundledFonts.atkinson, fallback: "Menlo", size: 13, bold: false))
        XCTAssertEqual(Self.runs("Build Сборка", font).map(\.family), [BundledFonts.atkinson, "Menlo"])
        XCTAssertEqual(
            FontCascade.css(BundledFonts.atkinson, fallback: "No Such Font 7", generic: "monospace"),
            "\"\(BundledFonts.atkinson)\", \"\(BundledFonts.mono)\", monospace"
        )
    }

    private static func runs(_ text: String, _ font: CTFont) -> [(family: String, weight: Double)] {
        let string = NSAttributedString(string: text, attributes: [NSAttributedString.Key(kCTFontAttributeName as String): font])
        let runs = CTLineGetGlyphRuns(CTLineCreateWithAttributedString(string)) as? [CTRun] ?? []
        return runs.compactMap { run in
            let attributes = CTRunGetAttributes(run) as NSDictionary
            guard let value = attributes[kCTFontAttributeName as String] else { return nil }
            let runFont = value as! CTFont
            let traits = CTFontCopyTraits(runFont) as NSDictionary
            let weight = (traits[kCTFontWeightTrait as String] as? NSNumber)?.doubleValue ?? 0
            return (CTFontCopyFamilyName(runFont) as String, weight)
        }
    }
}

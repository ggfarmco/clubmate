import Foundation
import XCTest

import CompanionKit

final class ColumnStepTests: XCTestCase {

    func testSavedThreeStepStateReadsAsListAndDetail() throws {
        let steps = try JSONDecoder().decode([ColumnStep].self, from: Data(#"["all","detail","listDetail"]"#.utf8))
        XCTAssertEqual(steps, [.listDetail, .detail, .listDetail])
    }
}

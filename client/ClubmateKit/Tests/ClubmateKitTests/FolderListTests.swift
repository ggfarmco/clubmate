import XCTest

import ClubmateKit

final class FolderListTests: XCTestCase {
    private func list(tone: String? = nil) throws -> FolderList? {
        let mark = tone.map { #","tone":"\#($0)""# } ?? ""
        let json = #"""
        {"type":"stack","props":{"direction":"vertical"},"children":[
          {"type":"text","id":"foldersTitle","props":{"text":"acme · 2 folders"\#(mark)}},
          {"type":"tree","id":"folders","props":{"items":[
            {"id":"wt:/acme","label":"acme","detail":"1","mirrorOf":"wt:/acme/web","hasChildren":true,"expanded":true,"children":[
              {"id":"wt:/acme/api","label":"api","menu":[{"action":"folder.reveal","label":"Reveal in Finder"}]}]},
            {"id":"add","label":"Add a folder to acme…","action":true,"menu":[{"action":"folder.addFolder","label":"Add","clientAction":"addFolder"}]}]}}]}
        """#
        return FolderList(try JSONDecoder().decode(SDUINode.self, from: Data(json.utf8)))
    }

    func testRowsAreFlatWithTheirDepthAndChooseWhatTheyOpen() throws {
        let list = try XCTUnwrap(list())

        XCTAssertEqual(list.title, "acme · 2 folders")
        XCTAssertEqual(list.rows.map(\.depth), [0, 1, 0])
        XCTAssertEqual(FolderList.choice(list.rows[0]), .show("wt:/acme/web"))
        XCTAssertEqual(FolderList.choice(list.rows[1]), .menu)
        XCTAssertEqual(FolderList.choice(list.rows[2]), .run(list.rows[2].item.item.menu[0]))
    }

    func testMarkComesFromTheTitleTone() throws {
        XCTAssertNil(try list()?.mark)
        XCTAssertEqual(try list(tone: "neutral")?.mark, .new)
        XCTAssertEqual(try list(tone: "warning")?.mark, .missing)
    }
}

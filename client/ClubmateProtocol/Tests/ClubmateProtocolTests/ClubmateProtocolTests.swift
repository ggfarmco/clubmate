import Foundation
import XCTest

import ClubmateProtocol

final class ClubmateProtocolTests: XCTestCase {
    func testHandoffTitleTakesTheFirstTextLine() {
        XCTAssertEqual(Handoff.title(to: "Reviewer, Tester", text: "\n## Report\nmore"), "→ Reviewer, Tester · Report")
        XCTAssertEqual(Handoff.title(to: "", text: " "), "→ next node")
    }

    func testLongMessagePreview() throws {
        XCTAssertNil(LongMessage(String(repeating: "line\n", count: 39)))

        let pasted = try XCTUnwrap(LongMessage((1...922).map { "line \($0)" }.joined(separator: "\n") + "\n"))
        XCTAssertEqual(pasted.lines, 922)
        XCTAssertEqual(pasted.preview, (1...12).map { "line \($0)" }.joined(separator: "\n"))

        let oneLine = try XCTUnwrap(LongMessage(String(repeating: "x", count: 5000)))
        XCTAssertEqual(oneLine.lines, 1)
        XCTAssertEqual(oneLine.preview.count, 1200)
    }

    func testPlanFoldHidesDoneStepsOnlyWhileStepsRemain() {
        let going = PlanFold([.completed, .inProgress, .pending])
        XCTAssertEqual(going.done, 1)
        XCTAssertEqual([PlanStatus.completed, .inProgress, .pending].filter { going.shows($0, showingDone: false) }, [.inProgress, .pending])
        XCTAssertTrue(going.shows(.completed, showingDone: true))
        XCTAssertFalse(PlanFold([.completed, .completed]).folds)
    }

    func testMarkdownBlocks() {
        let source = "# Title\n\nSome *text*\nmore\n- one\n  - two\n3. third\n> quoted\n> twice\nafter quote\n\n```go\nfunc main() {\n\n}\n```\nafter"

        XCTAssertEqual(Markdown.blocks(source), [
            .heading(level: 1, text: "Title"),
            .paragraph("Some *text*\nmore"),
            .list([
                MarkdownListItem(marker: "•", depth: 0, text: "one"),
                MarkdownListItem(marker: "•", depth: 1, text: "two"),
                MarkdownListItem(marker: "3.", depth: 0, text: "third"),
            ]),
            .quote("quoted\ntwice"),
            .paragraph("after quote"),
            .code(language: "go", text: "func main() {\n\n}"),
            .paragraph("after"),
        ])
        XCTAssertEqual(Markdown.blocks("```\nstreaming"), [.code(language: "", text: "streaming")])
        XCTAssertEqual(Markdown.blocks("```mermaid\ngraph TD\n  A-->B\n```"), [.mermaid("graph TD\n  A-->B")])
        XCTAssertEqual(Markdown.blocks("```mermaid\ngraph TD"), [.code(language: "mermaid", text: "graph TD")])
    }

    func testALongerFenceHoldsShorterOnes() {
        let body = "diff\n ```\n```swift\n~~~"
        XCTAssertEqual(Markdown.blocks("`````diff\n ```\n```swift\n~~~\n`````\nafter").first, .code(language: "diff", text: String(body.dropFirst(5))))
        XCTAssertEqual(Markdown.blocks("```\ncode\n```swift\n```").first, .code(language: "", text: "code\n```swift"))
    }

    func testMarkdownTables() {
        let source = "- item\n| Day | `a|b` | N |\n|---|:-:|--:|\n| Mon | x \\| y |\n| Tue | z | 2 | extra |\nafter"

        XCTAssertEqual(Markdown.blocks(source), [
            .list([MarkdownListItem(marker: "•", depth: 0, text: "item")]),
            .table(header: ["Day", "`a|b`", "N"], align: [.none, .center, .right], rows: [["Mon", "x | y", ""], ["Tue", "z", "2"]]),
            .paragraph("after"),
        ])
        XCTAssertEqual(Markdown.blocks("| a | b |\n| streaming"), [.paragraph("| a | b |\n| streaming")])
    }

    func testMarkdownLinksOnlyOpenWebAndMail() throws {
        for allowed in ["https://example.com", "HTTP://example.com/a", "mailto:a@b.c"] {
            XCTAssertTrue(MarkdownLinkPolicy.allows(try XCTUnwrap(URL(string: allowed))), allowed)
        }
        for denied in ["file:///etc/passwd", "x-callback-url://run", "clubmate://open", "javascript:alert(1)", "relative/path"] {
            XCTAssertFalse(MarkdownLinkPolicy.allows(try XCTUnwrap(URL(string: denied))), denied)
        }
    }

    func testInlineLinksKeepDocsAndWebDropOthers() {
        let text = "See [the plan](docs/plan.md#goals), `my plan.md`, [web](https://x.dev/a.md), [run](shortcuts://run), [rel](notes.md), `shots/a b.png` and `other.md`."
        let content = Markdown.inline(text, docLinks: ["docs/plan.md#goals": "/w/docs/plan.md#goals", "my plan.md": "/w/my plan.md"], imageLinks: ["shots/a b.png": "/w/shots/a b.png"])
        let links = content.runs.compactMap { run in run.link.map { (String(content[run.range].characters), MarkdownDocLink.target($0) ?? MarkdownImageLink.target($0).map { "image:" + $0 }) } }
        XCTAssertEqual(links.map(\.0), ["the plan", "my plan.md", "web", "shots/a b.png"])
        XCTAssertEqual(links.map(\.1), ["/w/docs/plan.md#goals", "/w/my plan.md", nil, "image:/w/shots/a b.png"])
    }

    func testInlineCodeLinksOpenAFileAtALine() {
        let y = CodeLink(path: "/w/plugins/x/y.go", line: 12, col: 5)
        let main = CodeLink(path: "/w/main.go", line: 4)
        let spaced = CodeLink(path: "/w/src/a b.go", line: 7)
        let node = SDUINode(type: "message", props: ["codeLinks": .object([
            "plugins/x/y.go:12:5": .object(["path": .string(y.path), "line": .number(12), "col": .number(5)]),
            "main.go:4": .object(["path": .string(main.path), "line": .number(4)]),
            "src/a%20b.go#L7": .object(["path": .string(spaced.path), "line": .number(7)]),
            "bad": .object(["path": .string("/w/b.go")]),
        ])])
        XCTAssertEqual(node.codeLinks, ["plugins/x/y.go:12:5": y, "main.go:4": main, "src/a%20b.go#L7": spaced])
        let content = Markdown.inline("In `plugins/x/y.go:12:5`, [m](main.go:4), [z](src/a%20b.go#L7) and `other.go:3`.", docLinks: [:], codeLinks: node.codeLinks)
        let links = content.runs.compactMap { run in run.link.map { (String(content[run.range].characters), MarkdownCodeLink.target($0)) } }
        XCTAssertEqual(links.map(\.0), ["plugins/x/y.go:12:5", "m", "z"])
        XCTAssertEqual(links.map(\.1), [y, main, spaced])
    }

    func testInlineLinksOnlyListedTaskTokensInProse() {
        let text = "Filed #601 and **#601**, PR #3, a#601, /#601, #6010, `#601`, [#601](https://x.dev) and #601."
        let content = Markdown.inline(text, docLinks: [:], taskLinks: ["601": "Number search", "6010": "Other"])
        let links = content.runs.compactMap { run in run.link.map { (String(content[run.range].characters), MarkdownDocLink.target($0).flatMap(MarkdownTaskLink.id)) } }
        XCTAssertEqual(links.map(\.0), ["#601", "#601", "#6010", "#601", "#601"])
        XCTAssertEqual(links.map(\.1), [601, 601, 6010, nil, 601])
        XCTAssertEqual(String(content.characters), "Filed #601 and #601, PR #3, a#601, /#601, #6010, #601, #601 and #601.")
    }

    func testInlineKeepsReturnArrowsAsText() {
        XCTAssertEqual(String(Markdown.inline("⌘↩ sends, ↩\u{FE0F} stays, `↪`").characters), "⌘↩\u{FE0E} sends, ↩\u{FE0F} stays, ↪\u{FE0E}")
    }

    func testMessageDocCardsDecodeWithTheirKindWords() throws {
        let json = #"{"type":"message","props":{"role":"agent","text":"x","docCards":[{"path":"/w/docs/plan.md","kind":"markdown","title":"Plan","rel":"docs/plan.md"},{"path":"/w/flow.mmd","kind":"mermaid","title":"flow","rel":"flow.mmd"},{"path":"/tmp/r.html","kind":"artifact","title":"Report","rel":"/tmp/r.html","presented":true},{"kind":"markdown"}]}}"#
        let node = try JSONDecoder().decode(SDUINode.self, from: Data(json.utf8))
        XCTAssertEqual(node.docCards.map(\.title), ["Plan", "flow", "Report"])
        XCTAssertEqual(node.docCards.map(\.subtitle), ["Document · docs/plan.md", "Diagram · flow.mmd", "Artifact · /tmp/r.html"])
        XCTAssertEqual(node.docCards.map(\.kind.symbol), ["doc.richtext", "flowchart", "chart.bar.doc.horizontal"])
        XCTAssertEqual(node.docCards.map(\.presented), [false, false, true])
    }

    func testMentionedDocCardsFoldIntoOnePlate() {
        let card = { (rel: String, presented: Bool) in DocCard(path: "/w/" + rel, kind: .markdown, title: rel, rel: rel, presented: presented) }
        let mixed = DocCardGroups([card("spec.md", true), card("docs/voice.md", false), card("docs/shortcuts.md", false)])
        XCTAssertEqual(mixed.presented.map(\.rel), ["spec.md"])
        XCTAssertEqual(mixed.mentioned.map(\.rel), ["docs/voice.md", "docs/shortcuts.md"])
        XCTAssertEqual(mixed.plate, "2 docs mentioned")
        XCTAssertEqual(DocCardGroups([card("docs/voice.md", false)]).plate, "voice.md")
        XCTAssertNil(DocCardGroups([card("spec.md", true)]).plate)
    }

    func testMessageImagesDecodeWithNameAndAspect() throws {
        let json = #"{"type":"message","props":{"role":"agent","text":"x","images":[{"path":"/w/shots/a.png","rel":"shots/a.png","width":300,"height":200},{"path":"/tmp/b.jpg","rel":""},{"rel":"x"}]}}"#
        let node = try JSONDecoder().decode(SDUINode.self, from: Data(json.utf8))
        XCTAssertEqual(node.images, [ImageRef(path: "/w/shots/a.png", rel: "shots/a.png", width: 300, height: 200), ImageRef(path: "/tmp/b.jpg", rel: "/tmp/b.jpg")])
        XCTAssertEqual(node.images.map(\.name), ["a.png", "b.jpg"])
        XCTAssertEqual(node.images.map(\.aspect), [1.5, nil])
    }

    func testDiffLineKinds() {
        let text = "--- a/x\n+++ b/x\n@@ -1 +1 @@\n-old\n+new\n ctx\n\n"
        XCTAssertEqual(DiffLine.parse(text), [
            DiffLine(text: "--- a/x", kind: .context),
            DiffLine(text: "+++ b/x", kind: .context),
            DiffLine(text: "@@ -1 +1 @@", kind: .hunk),
            DiffLine(text: "-old", kind: .removed),
            DiffLine(text: "+new", kind: .added),
            DiffLine(text: " ctx", kind: .context),
            DiffLine(text: "", kind: .context),
        ])
    }

    func testAgentSessionDecodesSessionInfoAndBareRecord() throws {
        let info = #"{"id":"agt_1","workspace":"prj_1","worktree":"/src/shop","agent":"claude","agentSessionId":"c-1","parentSession":"agt_0","title":"Fix","titleSet":true,"status":"waiting","mode":"plan","finish":"merge","afk":true,"createdAt":"2026-10-30T09:41:00.123456789Z","updatedAt":"2026-10-30T09:42:00Z","asks":true,"notify":"muted","error":"boom","pending":["permission-1"],"notifyEffective":"needs-input","childStatus":"running"}"#
        let session = try JSONDecoder().decode(AgentSession.self, from: Data(info.utf8))
        XCTAssertEqual(session, AgentSession(
            id: "agt_1", workspace: "prj_1", worktree: "/src/shop", agent: "claude", agentSessionId: "c-1", parentSession: "agt_0",
            title: "Fix", titleSet: true, status: .waiting, mode: "plan", finish: .merge, afk: true,
            createdAt: try XCTUnwrap(Date.parseRFC3339("2026-10-30T09:41:00.123Z")), updatedAt: try XCTUnwrap(Date.parseRFC3339("2026-10-30T09:42:00Z")),
            asks: true, notify: .muted, error: "boom", pending: ["permission-1"], notifyEffective: .needsInput, childStatus: .running
        ))
        XCTAssertEqual(try JSONDecoder().decode(AgentSession.self, from: JSONEncoder().encode(session)), session)

        let bare = try JSONDecoder().decode(AgentSession.self, from: Data(#"{"id":"agt_2","createdAt":"2026-10-30T09:41:00Z","error":""}"#.utf8))
        XCTAssertEqual(bare, AgentSession(id: "agt_2", createdAt: try XCTUnwrap(Date.parseRFC3339("2026-10-30T09:41:00Z"))))
        XCTAssertEqual(bare.finish, .ask)
        XCTAssertEqual(bare.notifyEffective, .all)
    }

    func testSharedDecoderReadsCoreTimestamps() throws {
        struct Stamp: Decodable { let at: Date }
        let shapes = [
            "2026-10-30T09:41:00Z": 0.0,
            "2026-10-30T09:41:00.5Z": 0.5,
            "2026-10-30T09:41:00.123456789Z": 0.123,
            "2026-10-30T12:41:00.123456789+03:00": 0.123,
        ]
        let base = try XCTUnwrap(Date.parseRFC3339("2026-10-30T09:41:00Z"))
        for (text, offset) in shapes {
            let value = JSONValue.object(["at": .string(text)])
            XCTAssertEqual(try value.decode(Stamp.self).at.timeIntervalSince(base), offset, accuracy: 0.0005, text)
        }
        XCTAssertThrowsError(try JSONValue.object(["at": .string("yesterday")]).decode(Stamp.self))
    }

    func testEnumsDecodeKnownValuesAndFallBackOnUnknown() throws {
        struct Wire: Decodable, Equatable {
            let session: AgentSessionStatus
            let kind: ToolKind
            let status: ToolStatus
            let plan: PlanStatus
            let role: MessageRole
            let permission: PermissionKind
            let outcome: PermissionOutcomeKind
            let entry: TranscriptEntryKind
            let finish: AgentFinish
            let notify: NotificationPolicy
            let pending: PendingSummary.Kind
            let phase: VoiceState.Phase
        }
        let decode = { (json: String) in try JSONDecoder().decode([Wire].self, from: Data(json.utf8)) }

        XCTAssertEqual(try decode(#"[{"session":"waiting","kind":"switch_mode","status":"in_progress","plan":"completed","role":"thought","permission":"allow_once","outcome":"cancelled","entry":"permission","finish":"merge","notify":"muted","pending":"askDoc","phase":"confirm"},{"session":"zombie","kind":"teleport","status":42,"plan":"blocked","role":"system","permission":"maybe","outcome":"timeout","entry":"diff","finish":"pr","notify":"loud","pending":"review","phase":"transcribing"}]"#), [
            Wire(session: .waiting, kind: .switchMode, status: .inProgress, plan: .completed, role: .thought, permission: .allowOnce, outcome: .cancelled, entry: .permission, finish: .merge, notify: .muted, pending: .askDoc, phase: .confirm),
            Wire(session: .other, kind: .other, status: .other, plan: .pending, role: .agent, permission: .other, outcome: .other, entry: .other, finish: .ask, notify: .all, pending: .other, phase: .other),
        ])
    }

    func testBusEventDecodesCoreAndRemoteEnvelopes() throws {
        let decode = { (json: String) in try JSONDecoder().decode(BusEvent.self, from: Data(json.utf8)) }

        XCTAssertEqual(try decode(#"{"seq":7,"topic":"worktree.changed","source":"plugin:git","time":"2026-10-31T10:00:00Z","payload":{"workspace":"w1"}}"#),
                       BusEvent(seq: 7, topic: "worktree.changed", source: "plugin:git", workspace: "w1", payload: .object(["workspace": .string("w1")])))
        XCTAssertEqual(try decode(#"{"seq":3,"topic":"notify.posted","workspace":"w2","payload":{"workspace":"other"}}"#),
                       BusEvent(seq: 3, topic: "notify.posted", workspace: "w2", payload: .object(["workspace": .string("other")])))
        XCTAssertEqual(try decode(#"{"seq":4,"topic":"plugin.changed"}"#), BusEvent(seq: 4, topic: "plugin.changed", payload: .null))
    }

    func testDiffFileSplitsFilesAndNumbersLines() {
        let text = "--- a/q.sql\n+++ b/q.sql\n@@ -14,3 +14,3 @@ select\n a\n--- old\n+-- new\n b\n--- /dev/null\n+++ b/new.go\n@@ -0,0 +1,1 @@\n+package x\n"
        let files = DiffFile.parse(text)

        XCTAssertEqual(files.map(\.path), ["q.sql", "new.go"])
        XCTAssertEqual(files[0].lines.map(\.number), [nil, 14, 15, 15, 16])
        XCTAssertEqual(files[0].lines.map(\.text), ["@@ -14,3 +14,3 @@ select", "a", "-- old", "-- new", "b"])
        XCTAssertEqual(files[0].lines.map(\.kind), [.hunk, .context, .removed, .added, .context])
        XCTAssertEqual([files[0].added, files[0].removed, files[1].added, files[1].removed], [1, 1, 1, 0])
    }

    func testDiffFileClampsHugeHunkNumbers() {
        let text = "--- a/x\n+++ b/x\n@@ -9223372036854775807,9223372036854775807 +9223372036854775807 @@\n a\n-b\n+c\n"
        let files = DiffFile.parse(text)

        XCTAssertEqual(files[0].lines.map(\.number), [nil, 10_000_000, 10_000_001, 10_000_001])
    }
}

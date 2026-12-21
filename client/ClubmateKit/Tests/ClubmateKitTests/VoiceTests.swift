import Foundation
import XCTest

import ClubmateKit

@MainActor
final class VoiceTests: XCTestCase {
    func testPartialFromAudioResponse() async throws {
        let core = FakeVoiceCore()
        let voice = core.controller()

        voice.begin()
        try await waitUntil { core.source.started }
        core.source.emit(Data(count: 640))

        try await waitUntil { voice.partial == "при" }
        let audio = try XCTUnwrap(core.calls.first { $0.id == "voice.audio" })
        XCTAssertEqual(audio.args["utterance"]?.stringValue, "vu_1")
        XCTAssertEqual(audio.args["pcm"]?.stringValue, Data(count: 640).base64EncodedString())
        let start = try XCTUnwrap(core.calls.first { $0.id == "voice.start" })
        XCTAssertEqual(start.args["pointer"]?["section"]?.stringValue, "agents")
        XCTAssertEqual(start.args["pointer"]?["selection"]?["session"]?.stringValue, "agt_x")
    }

    func testDictationInsertsCleanedTextOnceIntoFocusedComposer() async throws {
        let core = FakeVoiceCore()
        core.composer = "agt_x/composer"
        core.states = [
            #"{"utterance":"vu_1","mode":"dictation","phase":"listening","rev":1}"#,
            #"{"utterance":"vu_1","mode":"dictation","phase":"done","heard":"ну сделай мерж","text":"Сделай merge.","rev":3}"#,
        ]
        let voice = core.controller()

        voice.press(at: 0)
        try await waitUntil { voice.state?.phase == .listening }
        XCTAssertEqual(voice.title, "Dictation")
        XCTAssertEqual(core.calls.first { $0.id == "voice.start" }?.args["mode"], .string("dictation"))
        voice.release(at: 1)
        try await waitUntil { voice.phase == .done }
        voice.busEvent(BusEvent(seq: 1, topic: VoiceController.changedTopic, payload: .object(["utterance": .string("vu_1"), "rev": .number(4)])))
        try await waitUntil { core.calls.filter { $0.id == "voice.state" }.count >= 3 }

        XCTAssertEqual(core.inserted.map { "\($0.0) \($0.1) \($0.2)" }, ["agt_x/composer Сделай merge. false"])
        XCTAssertFalse(voice.visible)
    }

    func testDictationThatTheMacSendsAsksTheComposerToSend() async throws {
        let core = FakeVoiceCore()
        core.composer = "agt_x/composer"
        core.states = [
            #"{"utterance":"vu_1","mode":"dictation","phase":"listening","send":true,"rev":1}"#,
            #"{"utterance":"vu_1","mode":"dictation","phase":"done","text":"Сделай merge.","send":true,"rev":3}"#,
        ]
        let voice = core.controller()

        voice.press(at: 0)
        try await waitUntil { voice.state?.phase == .listening }
        XCTAssertEqual(voice.sendHint, "Release to send")
        voice.release(at: 1)
        try await waitUntil { voice.phase == .done }

        XCTAssertEqual(core.inserted.map { "\($0.0) \($0.1) \($0.2)" }, ["agt_x/composer Сделай merge. true"])
        XCTAssertEqual(voice.status, "Sent")
    }

    func testReleaseBeforeStartStillEnds() async throws {
        let core = FakeVoiceCore()
        core.holdStart = true
        let voice = core.controller()

        voice.begin()
        try await waitUntil { core.calls.contains { $0.id == "voice.start" } }
        voice.finish()
        core.releaseStart()

        try await waitUntil { core.calls.contains { $0.id == "voice.end" } }
        XCTAssertEqual(core.calls.first { $0.id == "voice.end" }?.args["utterance"]?.stringValue, "vu_1")
        XCTAssertTrue(core.source.stopped)
        XCTAssertFalse(voice.active)
    }

    func testAudioFailureStopsCapture() async throws {
        let core = FakeVoiceCore()
        core.failing = ["voice.audio", "voice.state"]
        let voice = core.controller()

        voice.begin()
        try await waitUntil { core.source.started }
        core.source.emit(Data(count: 640))
        core.source.emit(Data(count: 640))
        core.source.emit(Data(count: 640))

        try await waitUntil { voice.phase == .error }
        XCTAssertEqual(voice.error, "core is not running")
        XCTAssertFalse(voice.active)
        XCTAssertTrue(core.source.stopped)
        XCTAssertEqual(core.calls.filter { $0.id == "voice.audio" }.count, 1)
    }

    func testConfirmKeysOnlyWhileConfirming() async throws {
        let core = FakeVoiceCore()
        core.states = [
            #"{"utterance":"vu_1","phase":"thinking","heard":"удали ворктри","rev":2}"#,
            #"{"utterance":"vu_1","phase":"confirm","confirm":{"id":7,"title":"Удалить worktree old","command":"git.worktree-remove","args":{"name":"old"}},"rev":3}"#,
        ]
        let voice = core.controller()
        voice.begin()
        try await waitUntil { voice.phase == .thinking }

        XCTAssertFalse(voice.acceptsConfirmKeys)
        voice.confirm(true)
        voice.busEvent(BusEvent(seq: 1, topic: VoiceController.changedTopic, payload: .object(["utterance": .string("vu_1"), "rev": .number(3)])))
        try await waitUntil { voice.phase == .confirm }
        XCTAssertTrue(voice.acceptsConfirmKeys)
        XCTAssertEqual(voice.state?.confirm?.line, #"git.worktree-remove name="old""#)
        voice.confirm(true)

        try await waitUntil { core.calls.contains { $0.id == "voice.confirm" } }
        XCTAssertEqual(core.calls.filter { $0.id == "voice.confirm" }.map { $0.args["approve"] }, [.bool(true)])
        XCTAssertEqual(core.calls.first { $0.id == "voice.confirm" }?.args["confirm"], .number(7))
        XCTAssertFalse(voice.acceptsConfirmKeys)
    }

    func testReturnIgnoredRightAfterConfirmShows() async throws {
        let core = FakeVoiceCore()
        core.states = [
            #"{"utterance":"vu_1","phase":"confirm","confirm":{"title":"Отправить в терминал","command":"session.send","args":{"text":"ls\nrm -rf ~"}},"rev":2}"#,
            #"{"utterance":"vu_1","phase":"confirm","confirm":{"title":"Закрыть","command":"terminals.close","args":{"count":1e300,"a\nb":1}},"rev":3}"#,
        ]
        core.now = 100
        let voice = core.controller()
        voice.begin()
        try await waitUntil { voice.phase == .confirm }

        voice.confirmKey(true, at: 100.2)
        XCTAssertTrue(voice.acceptsConfirmKeys)
        XCTAssertEqual(voice.state?.confirm?.line, #"session.send text="ls\nrm -rf ~""#)
        core.now = 101
        voice.busEvent(BusEvent(seq: 1, topic: VoiceController.changedTopic, payload: .object(["utterance": .string("vu_1"), "rev": .number(3)])))
        try await waitUntil { voice.state?.rev == 3 }
        XCTAssertEqual(voice.state?.confirm?.line, #"terminals.close "a\nb"=1 count=1e+300"#)
        voice.confirmKey(true, at: 101.2)
        XCTAssertFalse(core.calls.contains { $0.id == "voice.confirm" })
        voice.confirmKey(true, at: 102)

        try await waitUntil { core.calls.contains { $0.id == "voice.confirm" } }
        XCTAssertEqual(core.calls.filter { $0.id == "voice.confirm" }.count, 1)
    }

    func testStateRefetchOnVoiceChanged() async throws {
        let core = FakeVoiceCore()
        core.states = [
            #"{"utterance":"vu_1","phase":"listening","rev":1}"#,
            #"{"utterance":"vu_1","phase":"done","heard":"второй вариант","plan":"→ ответ «Pick»: вариант 2","result":"отправлено","session":"agt_v","rev":5}"#,
        ]
        let voice = core.controller()
        voice.begin()
        try await waitUntil { voice.state?.phase == .listening }

        voice.busEvent(BusEvent(seq: 1, topic: VoiceController.changedTopic, payload: .object(["utterance": .string("vu_other"), "rev": .number(9)])))
        voice.busEvent(BusEvent(seq: 2, topic: VoiceController.changedTopic, payload: .object(["utterance": .string("vu_1"), "rev": .number(5)])))

        try await waitUntil { voice.phase == .done }
        XCTAssertEqual(voice.state?.plan, "→ ответ «Pick»: вариант 2")
        XCTAssertEqual(voice.state?.session, "agt_v")
        XCTAssertEqual(core.calls.filter { $0.id == "voice.state" }.count, 2)
        XCTAssertFalse(voice.active)
        XCTAssertTrue(core.source.stopped)
    }

    func testSendingTakesEscToCancel() async throws {
        let core = FakeVoiceCore()
        let sendAt = Date(timeIntervalSince1970: 1_793_613_601.5)
        core.states = [#"{"utterance":"vu_1","phase":"sending","heard":"смержи","sendAt":"2026-11-02T10:00:01.500Z","rev":3}"#]
        let voice = core.controller()
        voice.begin()
        try await waitUntil { voice.phase == .sending }

        XCTAssertTrue(voice.acceptsCancelKey)
        XCTAssertTrue(voice.closeCancels)
        XCTAssertEqual(voice.sendRemaining(at: sendAt.addingTimeInterval(-0.25)), 0.25, accuracy: 0.001)
        voice.confirmKey(true, at: 10)
        voice.confirmKey(false, at: 10)

        try await waitUntil { core.calls.contains { $0.id == "voice.cancel" } }
        XCTAssertFalse(core.calls.contains { $0.id == "voice.confirm" })
        XCTAssertFalse(voice.visible)
    }

    func testPressWhileSendingCancelsIt() async throws {
        let core = FakeVoiceCore()
        core.states = [#"{"utterance":"vu_1","phase":"sending","heard":"смержи","sendAt":"2026-11-02T10:00:01.500Z","rev":3}"#]
        let voice = core.controller()
        voice.begin()
        try await waitUntil { voice.phase == .sending }

        voice.press(at: 10)
        voice.release(at: 11)

        try await waitUntil { core.calls.contains { $0.id == "voice.cancel" } }
        XCTAssertEqual(core.calls.first { $0.id == "voice.cancel" }?.args["utterance"]?.stringValue, "vu_1")
        XCTAssertEqual(core.calls.filter { $0.id == "voice.start" }.count, 1)
        XCTAssertFalse(voice.active)
    }

    func testReleaseDuringPermissionPromptCancels() async throws {
        let core = FakeVoiceCore()
        core.source.holdPermission = true
        let voice = core.controller()

        voice.press(at: 0)
        try await waitUntil { core.source.asked }
        voice.release(at: 3)
        core.source.grant()

        try await waitUntil { !voice.visible }
        XCTAssertFalse(core.source.started)
        XCTAssertFalse(core.calls.contains { $0.id == "voice.start" || $0.id == "voice.end" })
    }

    func testSpeakingPullsAudioUntilDoneThenSpoken() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"speaking","speech":{"id":"sp_1","text":"Готово"},"chime":0,"rev":1}"#
        core.speech = [
            #"{"pcm":"AQIDBA==","next":4,"done":false}"#,
            #"{"pcm":"","next":4,"done":true}"#,
        ]
        let voice = core.controller()

        await voice.loadConversation()

        try await waitUntil { core.calls.contains { $0.id == "voice.spoken" } }
        XCTAssertEqual(core.sink.played, [Data([1, 2, 3, 4])])
        XCTAssertEqual(core.calls.filter { $0.id == "voice.speech" }.map { $0.args["offset"] }, [.number(0), .number(4)])
        XCTAssertEqual(core.calls.first { $0.id == "voice.spoken" }?.args, .object(["speech": .string("sp_1"), "positionMs": .number(0)]))
    }

    func testOffDuringPlaybackStopsSinkAndSendsNothing() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"speaking","speech":{"id":"sp_1","text":"Готово"},"chime":0,"rev":1}"#
        core.holdSpeech = true
        let voice = core.controller()
        await voice.loadConversation()
        try await waitUntil { core.speechHeld }

        core.conversation = #"{"phase":"off","chime":0,"rev":2}"#
        await voice.loadConversation()
        core.releaseSpeech()

        try await waitUntil { core.speechReleased }
        XCTAssertTrue(core.sink.stopped)
        XCTAssertFalse(core.calls.contains { $0.id == "voice.spoken" })
        XCTAssertEqual(core.calls.filter { $0.id == "voice.speech" }.count, 1)
    }

    func testListeningStartsConversationUtteranceAndRetriesAfterBusy() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","chime":0,"rev":1}"#
        core.busyStarts = 1
        let voice = core.controller()

        await voice.loadConversation()
        try await waitUntil { core.calls.contains { $0.id == "voice.start" } && !voice.active }
        voice.busEvent(BusEvent(seq: 1, topic: VoiceController.changedTopic, payload: .object(["utterance": .string("vu_phone"), "rev": .number(3)])))

        try await waitUntil { voice.state?.phase == .listening }
        let starts = core.calls.filter { $0.id == "voice.start" }
        XCTAssertEqual(starts.map { $0.args["mode"] }, [.string("conversation"), .string("conversation")])
        XCTAssertTrue(voice.active)
    }

    func testPressOverConversationConfirmStartsNothing() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"waiting","chime":0,"rev":1}"#
        core.states = [#"{"utterance":"vu_1","mode":"conversation","phase":"confirm","confirm":{"id":7,"title":"Разрешить","command":"agents.permission"},"rev":3}"#]
        let voice = core.controller()
        await voice.loadConversation()
        voice.press(at: 0)
        try await waitUntil { voice.state?.phase == .confirm && !voice.active }

        voice.press(at: 1)

        XCTAssertFalse(voice.active)
        XCTAssertEqual(voice.state?.phase, .confirm)
        XCTAssertTrue(voice.visible)
        XCTAssertEqual(core.calls.filter { $0.id == "voice.start" }.count, 1)
    }

    func testPausedStopsPlaybackAndResumeListens() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"speaking","speech":{"id":"sp_1","text":"Готово"},"chime":0,"rev":1}"#
        core.holdSpeech = true
        let voice = core.controller()
        await voice.loadConversation()
        try await waitUntil { core.speechHeld && core.calls.contains { $0.id == "voice.conversation-active" } }

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","paused":true,"chime":0,"rev":2}"#
        await voice.loadConversation()

        XCTAssertTrue(core.sink.stopped)
        XCTAssertFalse(voice.active)
        XCTAssertFalse(core.calls.contains { $0.id == "voice.start" })

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","chime":0,"rev":3}"#
        await voice.loadConversation()

        try await waitUntil { core.calls.contains { $0.id == "voice.start" } }
        XCTAssertEqual(core.calls.first { $0.id == "voice.conversation-active" }?.args, .object(["active": .bool(true)]))
        core.releaseSpeech()
    }

    func testUndoWindowKeepsStreamingToTheSameUtterance() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","utterance":"vu_1","turn":1,"chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation()
        try await waitUntil { core.source.started && voice.state?.phase == .listening }

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"sending","sendAt":"2026-12-15T10:00:01.500Z","utterance":"vu_1","turn":1,"end":"auto","chime":0,"rev":2}"#
        core.states = [#"{"utterance":"vu_1","mode":"conversation","phase":"sending","heard":"смержи","sendAt":"2026-12-15T10:00:01.500Z","rev":2}"#]
        await voice.loadConversation()
        voice.busEvent(BusEvent(seq: 1, topic: VoiceController.changedTopic, payload: .object(["utterance": .string("vu_1"), "rev": .number(2)])))
        try await waitUntil { voice.state?.phase == .sending }
        core.source.emit(Data(count: 640))

        try await waitUntil { core.calls.contains { $0.id == "voice.audio" } }
        XCTAssertTrue(voice.active)
        XCTAssertFalse(core.source.stopped)
        XCTAssertEqual(core.calls.filter { $0.id == "voice.audio" }.map { $0.args["utterance"]?.stringValue }, ["vu_1"])
        XCTAssertEqual(core.calls.filter { $0.id == "voice.start" }.count, 1)

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"sending","utterance":"vu_1","turn":1,"end":"auto","chime":0,"rev":3}"#
        await voice.loadConversation()

        try await waitUntil { core.source.stopped }
        XCTAssertFalse(voice.active)
    }

    func testSentRisePlaysTinkButNotOnFirstRead() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"waiting","mic":false,"sent":3,"chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation()
        XCTAssertEqual(core.sounds, [])

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"waiting","mic":false,"sent":4,"chime":0,"rev":2}"#
        await voice.loadConversation()

        XCTAssertEqual(core.sounds, [.sent])
    }

    func testMicOpensInWaitingAndReopensAfterCancelOnlyWhenTheUtteranceIsGone() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":true,"chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation()
        try await waitUntil { core.source.started && voice.active }
        XCTAssertEqual(core.calls.first { $0.id == "voice.start" }?.args["mode"], .string("conversation"))

        voice.cancel()
        try await waitUntil { core.calls.contains { $0.id == "voice.cancel" } }
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":true,"utterance":"vu_1","chime":0,"rev":2}"#
        await voice.loadConversation()
        XCTAssertFalse(voice.active)
        XCTAssertEqual(core.calls.filter { $0.id == "voice.start" }.count, 1)

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"waiting","mic":true,"chime":0,"rev":3}"#
        await voice.loadConversation()

        try await waitUntil { core.calls.filter { $0.id == "voice.start" }.count == 2 }
    }

    func testHoldPausesAndReportsPositionThenResumesAndANewSpeechDropsIt() async throws {
        let core = FakeVoiceCore()
        core.holdSpeech = true
        core.sink.positionMs = 1250
        let speaking = #"{"workspace":"ws","session":"agt_x","phase":"speaking","barge":true,"speech":{"id":"sp_1","text":"Готово"},"chime":0,"rev":1}"#
        core.conversation = speaking
        let voice = core.controller()
        await voice.loadConversation()
        try await waitUntil { core.speechHeld }

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"speaking","barge":true,"hold":true,"speech":{"id":"sp_1","text":"Готово"},"chime":0,"rev":2}"#
        await voice.loadConversation()
        await voice.loadConversation()
        try await waitUntil { core.calls.contains { $0.id == "voice.spoken" } }
        XCTAssertEqual(core.sink.events, ["hold"])
        XCTAssertEqual(core.calls.filter { $0.id == "voice.spoken" }.map(\.args), [.object(["speech": .string("sp_1"), "positionMs": .number(1250), "held": .bool(true)])])

        core.conversation = speaking
        await voice.loadConversation()
        XCTAssertEqual(core.sink.events, ["hold", "resume"])

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"speaking","barge":true,"hold":true,"speech":{"id":"sp_1","text":"Готово"},"chime":0,"rev":4}"#
        await voice.loadConversation()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","barge":true,"chime":0,"rev":5}"#
        await voice.loadConversation()
        core.releaseSpeech()

        try await waitUntil { core.speechReleased }
        XCTAssertTrue(core.sink.stopped)
        XCTAssertEqual(core.calls.filter { $0.id == "voice.spoken" }.count, 2)
    }

    func testRouteReportedOnFirstReadOnChangeAndAfterARestart() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"waiting","mic":false,"chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation()
        await voice.loadConversation()

        core.devices.wearing = true
        core.devices.change()
        core.devices.change()

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"waiting","mic":false,"route":"headphones","chime":0,"rev":2}"#
        await voice.loadConversation()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"waiting","mic":false,"chime":0,"rev":3}"#
        await voice.loadConversation()
        await voice.loadConversation(connect: true)

        try await waitUntil { core.calls.filter { $0.id == "voice.conversation-route" }.count == 4 }
        XCTAssertEqual(core.calls.filter { $0.id == "voice.conversation-route" }.map { $0.args["headphones"] }, [.bool(false), .bool(true), .bool(true), .bool(true)])
        XCTAssertEqual(core.calls.filter { $0.id == "voice.conversation-mic" }.count, 3)
    }

    func testMicrophonesAreReportedAndThePickedOneIsUsedOnceItConnects() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":true,"microphone":"usb","chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation(connect: true)
        try await waitUntil { core.source.started && voice.active }
        try await waitUntil { core.calls.contains { $0.id == "voice.microphones" } }
        XCTAssertEqual(core.source.microphone, "usb")
        XCTAssertFalse(core.source.stopped)

        core.devices.plug(VoiceMicrophone(id: "usb", name: "USB", headset: false, isDefault: false))

        try await waitUntil { core.source.starts == 2 }
        let reports = core.calls.filter { $0.id == "voice.microphones" }.map { $0.args["devices"]?.arrayValue?.count }
        XCTAssertEqual(reports, [1, 2])
    }

    func testMicrophonesThatDidNotReachThePluginAreReportedAgain() async throws {
        let core = FakeVoiceCore()
        core.failing = ["voice.microphones"]
        let voice = core.controller()
        let reports = { core.calls.filter { $0.id == "voice.microphones" }.count }
        await voice.loadConversation(connect: true)
        try await waitUntil { reports() == 1 }
        core.failing = []

        try await waitUntil {
            await voice.loadConversation()
            return reports() == 2
        }
    }

    func testEchoCancellationIsAskedForWhenWantedAndReportedOnTheRoute() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":true,"route":"speaker","cancelEcho":true,"chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation()
        try await waitUntil { core.source.started && voice.active }

        XCTAssertTrue(core.source.echoAllowed)
        try await waitUntil { core.calls.filter { $0.id == "voice.conversation-route" }.last?.args["echo"] == .bool(true) }
    }

    func testEchoCancellationIsReportedBeforeTheMicrophoneOpens() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"speaking","speech":{"id":"sp_0","text":"x"},"paused":true,"route":"speaker","cancelEcho":true,"chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation()

        try await waitUntil { core.calls.filter { $0.id == "voice.conversation-route" }.last?.args["echo"] == .bool(true) }
        XCTAssertFalse(core.source.started)
    }

    func testEscDropsThePhraseAndOpensTheMicAgainAtOnce() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":true,"chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation()
        try await waitUntil { core.source.started && voice.active }

        XCTAssertTrue(voice.escape())

        try await waitUntil { core.calls.filter { $0.id == "voice.start" }.count == 2 }
        XCTAssertEqual(core.calls.filter { $0.id == "voice.cancel" }.count, 1)
        let order = core.calls.map(\.id).filter { $0 == "voice.start" || $0 == "voice.cancel" }
        XCTAssertEqual(order, ["voice.start", "voice.cancel", "voice.start"])
    }

    func testSoundsFollowTheSettingAndNeverPlayOverSpeech() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"waiting","mic":false,"sent":1,"chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation()

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"waiting","mic":false,"sent":2,"chime":1,"error":"speech engine failed","rev":2}"#
        await voice.loadConversation()
        XCTAssertEqual(core.sounds, [.replyReady, .sent, .error])

        core.soundsOn = false
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"waiting","mic":false,"sent":3,"chime":2,"error":"speech engine failed","rev":3}"#
        await voice.loadConversation()
        XCTAssertEqual(core.sounds, [.replyReady, .sent, .error])

        core.soundsOn = true
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"speaking","speech":{"id":"sp_1","text":"готово"},"mic":false,"sent":4,"chime":3,"error":"speech engine failed","rev":4}"#
        await voice.loadConversation()
        XCTAssertEqual(core.sounds, [.replyReady, .sent, .error])
    }

    func testLogKeepsBothSidesAndTheFirstRunCardGoesWithTheFirstPhrase() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"waiting","mic":false,"sent":0,"firstRun":true,"chime":0,"rev":1}"#
        core.states = [#"{"utterance":"vu_1","mode":"conversation","phase":"sending","heard":"закоммить","sendAt":"2026-12-15T10:00:01.500Z","rev":2}"#]
        let voice = core.controller()
        await voice.loadConversation()
        XCTAssertTrue(voice.firstRunCard)

        voice.begin(mode: VoiceConversation.mode)
        try await waitUntil { voice.state?.heard == "закоммить" }
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"speaking","speech":{"id":"sp_1","text":"Готово."},"mic":false,"sent":1,"firstRun":true,"chime":0,"rev":2}"#
        await voice.loadConversation()

        XCTAssertEqual(voice.log.map(\.text), ["закоммить", "Готово."])
        XCTAssertEqual(voice.log.map(\.side), [.user, .claude])
        XCTAssertFalse(voice.firstRunCard)
    }

    func testASentPhraseReachesTheLogFromTheStateAlsoWhenPaused() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"waiting","mic":false,"sent":1,"working":true,"chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation()

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"waiting","mic":false,"sent":2,"said":"ещё одна фраза","paused":true,"working":true,"chime":0,"rev":2}"#
        await voice.loadConversation()

        XCTAssertEqual(voice.log.map(\.text), ["ещё одна фраза"])
        XCTAssertEqual(voice.log.map(\.side), [.user])
    }

    func testAPhoneOwnedModeStopsTheMacCapture() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","utterance":"vu_1","chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation()
        try await waitUntil { core.source.started }

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":true,"owner":"phone","ownerDevice":"dev","chime":0,"rev":2}"#
        await voice.loadConversation()

        try await waitUntil { core.source.stopped }
        XCTAssertFalse(voice.ownsConversation)
        XCTAssertEqual(voice.face, .onPhone)
    }

    func testTakingTheModeBackFromThePhoneReportsActivityAgain() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":true,"owner":"phone","ownerDevice":"dev","chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation()
        XCTAssertFalse(core.calls.contains { $0.id == "voice.conversation-active" })

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":true,"owner":"mac","chime":0,"rev":2}"#
        await voice.loadConversation()

        try await waitUntil { core.calls.contains { $0.id == "voice.conversation-active" } }
    }

    func testAsleepStopsCaptureAndOptionSpaceWakesIt() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","utterance":"vu_1","chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation()
        try await waitUntil { core.source.started }

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"asleep","chime":0,"rev":2}"#
        await voice.loadConversation()
        try await waitUntil { core.source.stopped }
        XCTAssertFalse(voice.active)
        XCTAssertEqual(core.sounds, [.asleep])

        voice.press(at: 10)

        try await waitUntil { core.calls.filter { $0.id == "voice.start" }.count == 2 }
        XCTAssertEqual(core.calls.last { $0.id == "voice.start" }?.args["mode"], .string("conversation"))
    }

    func testMuteClosesTheMicAndOptionSpaceOpensItAgain() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":true,"utterance":"vu_1","chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation()
        try await waitUntil { core.source.started && voice.active }

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":false,"muted":true,"chime":0,"rev":2}"#
        XCTAssertTrue(voice.toggleMute())
        try await waitUntil { core.source.stopped && voice.muted }
        XCTAssertFalse(voice.active)
        XCTAssertEqual(core.mutes, [true])

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":true,"chime":0,"rev":3}"#
        voice.press(at: 10)

        try await waitUntil { voice.active }
        XCTAssertFalse(voice.muted)
        XCTAssertEqual(core.mutes, [true, false])
    }

    func testUndoCountdownUsesTheWindowLengthOfTheState() async throws {
        let sendAt = Date(timeIntervalSince1970: 1_800_000_000)
        let stamp = sendAt.formatted(Date.ISO8601FormatStyle(includingFractionalSeconds: true))
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"sending","sendAt":"\#(stamp)","undoMs":500,"chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation()
        XCTAssertEqual(voice.undoRemaining(at: sendAt.addingTimeInterval(-0.25)), 0.5, accuracy: 0.001)

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"sending","sendAt":"\#(stamp)","chime":0,"rev":2}"#
        await voice.loadConversation()
        XCTAssertEqual(voice.undoRemaining(at: sendAt.addingTimeInterval(-0.75)), 0.5, accuracy: 0.001)
    }

    func testToggleQuietSendsTheNewValueAndFollowsTheState() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":true,"utterance":"vu_1","chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation()
        XCTAssertFalse(voice.quiet)

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":true,"utterance":"vu_1","quiet":true,"chime":0,"rev":2}"#
        XCTAssertTrue(voice.toggleQuiet())
        try await waitUntil { voice.quiet }
        XCTAssertEqual(core.quiets, [true])

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":true,"utterance":"vu_1","chime":0,"rev":3}"#
        XCTAssertTrue(voice.toggleQuiet())
        try await waitUntil { !voice.quiet }
        XCTAssertEqual(core.quiets, [true, false])
    }

    func testCallQuietShowsOnlyWhenTheUserDidNotChooseTextOnly() async throws {
        let core = FakeVoiceCore()
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":true,"callQuiet":true,"chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation()
        XCTAssertTrue(voice.callQuiet)

        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":true,"callQuiet":true,"quiet":true,"chime":0,"rev":2}"#
        await voice.loadConversation()
        XCTAssertFalse(voice.callQuiet)
    }

    func testUnmuteDuringASpeechOnTheSpeakersStopsItBeforeTheMicOpens() async throws {
        let core = FakeVoiceCore()
        core.holdSpeech = true
        let speaking = #""workspace":"ws","session":"agt_x","phase":"speaking","route":"speaker","cancelEcho":true,"speech":{"id":"sp_1","text":"Готово"},"chime":0"#
        core.conversation = "{\(speaking),\"mic\":false,\"muted\":true,\"rev\":1}"
        let voice = core.controller()
        await voice.loadConversation()
        try await waitUntil { core.speechHeld }

        core.conversation = "{\(speaking),\"mic\":true,\"rev\":2}"
        voice.setMuted(false)

        try await waitUntil { core.source.started }
        XCTAssertTrue(core.sink.stopped)
        try await waitUntil { core.calls.last { $0.id == "voice.spoken" }?.args["stopped"] == .bool(true) }
        core.releaseSpeech()
    }

    func testAStartThatMeetsAMuteIsNotAFailure() async throws {
        let core = FakeVoiceCore()
        core.mutedStart = true
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":true,"chime":0,"rev":1}"#
        let voice = core.controller()

        await voice.loadConversation()

        try await waitUntil { core.source.started && core.source.stopped && !voice.active }
        XCTAssertNil(voice.failure)
    }

    private static let listening = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":true,"chime":0,"rev":1}"#
    private static let mac = VoiceMicrophone(id: "mac", name: "Mac", headset: false, isDefault: true)
    private static let usb = VoiceMicrophone(id: "usb", name: "USB", headset: false, isDefault: true)

    private func conversing(_ core: FakeVoiceCore) async throws -> VoiceController {
        core.conversation = Self.listening
        let voice = core.controller()
        await voice.loadConversation(connect: true)
        try await waitUntil { core.source.starts == 1 && voice.state?.phase == .listening }
        return voice
    }

    private func settle(_ voice: VoiceController) async throws {
        await voice.loadConversation()
        try await Task.sleep(for: .milliseconds(100))
    }

    func testADeadMicrophoneOpensOnceAndAgainOnlyForAnotherMicrophone() async throws {
        let core = FakeVoiceCore()
        let voice = try await conversing(core)

        core.source.end(.lost)
        try await waitUntil { core.ends == [.bool(true)] }
        try await settle(voice)
        XCTAssertEqual(core.source.starts, 1)

        core.devices.set([Self.usb])
        try await waitUntil { core.source.starts == 2 }
        core.source.end(.lost)
        try await waitUntil { core.ends.count == 2 }
        try await settle(voice)
        XCTAssertEqual(core.source.starts, 2)

        core.devices.set([])
        core.devices.set([Self.usb])
        try await waitUntil { core.source.starts == 3 }
        try await settle(voice)
        XCTAssertEqual(core.source.starts, 3)
    }

    func testAPressAfterADeadMicrophoneMakesTheModeListenAgain() async throws {
        let core = FakeVoiceCore()
        let voice = try await conversing(core)
        core.source.end(.lost)
        try await waitUntil { core.ends.count == 1 }
        try await settle(voice)

        voice.press(at: 1)
        try await waitUntil { core.source.starts == 2 && voice.state?.phase == .listening }
        core.source.emit(Data(count: 640))
        try await settle(voice)
        voice.press(at: 5)
        try await waitUntil { core.ends.count == 2 }
        try await settle(voice)
        try await waitUntil { core.source.starts == 3 }
    }

    func testANewMicrophoneDoesNotOpenAMutedMode() async throws {
        let core = FakeVoiceCore()
        let voice = try await conversing(core)
        core.source.end(.lost)
        try await waitUntil { core.ends.count == 1 }
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"listening","mic":false,"muted":true,"chime":0,"rev":2}"#
        await voice.loadConversation()

        core.devices.set([Self.usb])

        try await settle(voice)
        XCTAssertEqual(core.source.starts, 1)
    }

    func testAMicrophoneThatGoesAwayMovesTheModeOnceInBothOrders() async throws {
        for listFirst in [true, false] {
            let core = FakeVoiceCore()
            let voice = try await conversing(core)

            if listFirst {
                core.devices.set([Self.usb])
                core.source.end(.gone)
            } else {
                core.devices.list = [Self.usb]
                core.source.end(.gone)
                core.devices.set([Self.usb])
            }

            try await waitUntil { core.source.starts == 2 }
            try await settle(voice)
            XCTAssertEqual(core.source.starts, 2)
            XCTAssertTrue(voice.active)
            XCTAssertEqual(core.ends, [])
        }
    }

    func testTheOnlyMicrophoneGoingAwayEndsThePhraseOnceTheLimitPasses() async throws {
        let core = FakeVoiceCore()
        let voice = try await conversing(core)
        core.devices.list = []

        core.source.end(.gone)
        try await settle(voice)
        XCTAssertTrue(voice.active)
        core.source.end(.lost)
        core.source.end(.lost)

        try await waitUntil { !core.ends.isEmpty }
        try await settle(voice)
        XCTAssertEqual(core.ends, [.bool(true)])
        XCTAssertEqual(core.source.starts, 1)
    }

    func testACaptureThatDiesBeforeTheStartReplyStillEndsItsUtterance() async throws {
        let core = FakeVoiceCore()
        core.holdStart = true
        core.conversation = #"{"workspace":"ws","session":"agt_x","phase":"waiting","mic":true,"chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation(connect: true)
        try await waitUntil { core.calls.contains { $0.id == "voice.start" } }

        core.source.end(.lost)
        core.conversation = Self.listening
        await voice.loadConversation()
        core.releaseStart()

        try await waitUntil { core.source.starts == 2 }
        XCTAssertEqual(core.ends, [.bool(true)])
        core.source.end(.lost)
        try await waitUntil { core.ends.count == 2 }
        try await settle(voice)
        XCTAssertEqual(core.source.starts, 2)
    }

    func testAPhraseThatEndsHoldsTheNextOneUntilItIsSent() async throws {
        let core = FakeVoiceCore()
        let voice = try await conversing(core)
        core.holdEnd = true
        voice.press(at: 0)
        try await waitUntil { core.ends.count == 1 }

        voice.press(at: 1)
        try await settle(voice)
        XCTAssertEqual(core.source.starts, 1)
        core.releaseEnd()

        try await waitUntil { core.source.starts == 2 }
        try await settle(voice)
        XCTAssertEqual(core.source.starts, 2)
    }

    func testCancelWhileAPhraseEndsLetsTheNextOneOpen() async throws {
        let core = FakeVoiceCore()
        let voice = try await conversing(core)
        core.holdEnd = true
        voice.press(at: 0)
        try await waitUntil { core.ends.count == 1 }

        voice.cancel()
        voice.press(at: 1)
        core.releaseEnd()

        try await waitUntil { core.source.starts == 2 }
        XCTAssertTrue(voice.active)
    }

    func testDictationMovesToAnotherMicrophoneOnlyBeforeTheFirstSound() async throws {
        let core = FakeVoiceCore()
        core.composer = "agt_x/composer"
        core.conversation = #"{"phase":"off","cancelEcho":true,"chime":0,"rev":1}"#
        let voice = core.controller()
        await voice.loadConversation(connect: true)
        voice.press(at: 0)
        try await waitUntil { voice.state?.phase == .listening }

        core.devices.list = [Self.usb]
        core.source.end(.gone)
        try await waitUntil { core.source.starts == 2 }
        XCTAssertTrue(voice.active)
        XCTAssertFalse(core.source.echoAllowed)

        core.source.emit(Data(count: 640))
        core.devices.list = [Self.mac]
        core.source.end(.gone)
        core.source.end(.lost)

        try await waitUntil { !core.ends.isEmpty }
        XCTAssertEqual(core.ends, [.bool(true)])
        XCTAssertEqual(core.source.starts, 2)
    }

    func testOpeningShowsWhileNoSoundComesAndGoesWithTheSound() async throws {
        let core = FakeVoiceCore()
        let voice = core.controller()
        voice.begin()
        try await waitUntil { voice.state?.phase == .listening }
        XCTAssertEqual(voice.status, "Listening")

        core.now = 1
        try await waitUntil { voice.micOpening }
        XCTAssertEqual(voice.status, VoiceController.openingMessage)
        core.source.emit(Data(count: 640))
        XCTAssertFalse(voice.micOpening)
        core.now = 2
        try await waitUntil { voice.micOpening }

        voice.finish()
        try await waitUntil { core.source.stopped }
        XCTAssertFalse(voice.micOpening)
        XCTAssertEqual(core.ends, [.null])
    }
}

@MainActor
private final class FakeVoiceSink: VoiceAudioSink {
    var played: [Data] = []
    var stopped = false
    var positionMs = 0
    var events: [String] = []

    func start(rate: Int) {}

    func play(_ pcm: Data) {
        played.append(pcm)
    }

    func finish(onEnd: @escaping @MainActor () -> Void) {
        onEnd()
    }

    func hold() {
        events.append("hold")
    }

    func resume() {
        events.append("resume")
    }

    func stop() {
        stopped = true
    }
}

@MainActor
private final class FakeVoiceDevices: VoiceDevices {
    var wearing = false
    private var onChange: (@MainActor () -> Void)?

    func headphones() -> Bool { wearing }

    func micBusy() -> Bool { false }

    var list = [VoiceMicrophone(id: "mac", name: "Mac", headset: false, isDefault: true)]
    private var onList: (@MainActor () -> Void)?

    func microphones() -> [VoiceMicrophone] { list }

    func watchMicrophones(onChange: @escaping @MainActor () -> Void) {
        onList = onChange
    }

    func plug(_ microphone: VoiceMicrophone) {
        set(list + [microphone])
    }

    func set(_ next: [VoiceMicrophone]) {
        list = next
        onList?()
    }

    func watch(onChange: @escaping @MainActor () -> Void) {
        self.onChange = onChange
    }

    func unwatch() {
        onChange = nil
    }

    func change() {
        onChange?()
    }
}

@MainActor
private final class FakeVoiceSource: VoiceAudioSource {
    var allowed = true
    var started = false
    var stopped = false
    var holdPermission = false
    var asked = false
    var starts = 0
    private var onChunk: (@MainActor (Data) -> Void)?
    private var onEnd: (@MainActor (VoiceCaptureEnd) -> Void)?
    private var permissionGate: CheckedContinuation<Void, Never>?

    var echoAllowed = false
    private(set) var echoActive = false
    var echoReady: Bool { true }

    var permissionPrompts: Bool { holdPermission }

    var microphone = ""

    func select(_ microphone: String) {
        self.microphone = microphone
    }

    func allowEchoCancellation(_ on: Bool) {
        echoAllowed = on
    }

    func permission() async -> Bool {
        asked = true
        if holdPermission { await withCheckedContinuation { permissionGate = $0 } }
        return allowed
    }

    func grant() {
        holdPermission = false
        permissionGate?.resume()
        permissionGate = nil
    }

    func start(onChunk: @escaping @MainActor (Data) -> Void, onEnd: @escaping @MainActor (VoiceCaptureEnd) -> Void) throws {
        started = true
        starts += 1
        self.onEnd = onEnd
        echoActive = echoAllowed
        self.onChunk = onChunk
    }

    func stop() async {
        stopped = true
        echoActive = false
        onChunk = nil
    }

    func emit(_ pcm: Data) {
        onChunk?(pcm)
    }

    func end(_ how: VoiceCaptureEnd) {
        onEnd?(how)
    }
}

@MainActor
private final class FakeVoiceCore {
    let source = FakeVoiceSource()
    let sink = FakeVoiceSink()
    let devices = FakeVoiceDevices()
    var sounds: [VoiceSound] = []
    var soundsOn = true
    var conversation = #"{"phase":"off","chime":0,"rev":0}"#
    var speech: [String] = [#"{"pcm":"","next":0,"done":true}"#]
    var busyStarts = 0
    var mutedStart = false
    var mutes: [Bool] {
        calls.filter { $0.id == "voice.conversation-mic" }.compactMap { if case .bool(let muted) = $0.args["muted"] { muted } else { nil } }
    }
    var quiets: [Bool] {
        calls.filter { $0.id == "voice.conversation-quiet" }.compactMap { if case .bool(let quiet) = $0.args["quiet"] { quiet } else { nil } }
    }
    var holdSpeech = false
    var speechHeld = false
    var speechReleased = false
    private var speechGate: CheckedContinuation<Void, Never>?
    var calls: [CommandInvocation] = []
    var states: [String] = [#"{"utterance":"vu_1","phase":"listening","rev":1}"#]
    var failing: Set<String> = []
    var holdStart = false
    var holdEnd = false
    private var endGate: CheckedContinuation<Void, Never>?
    var ends: [JSONValue] {
        calls.filter { $0.id == "voice.end" }.map { $0.args["micEnded"] ?? .null }
    }
    var now: TimeInterval = 0
    var composer: String?
    var inserted: [(String, String, Bool)] = []
    private var startGate: CheckedContinuation<Void, Never>?

    func controller() -> VoiceController {
        VoiceController(
            run: { invocation in await self.run(invocation) },
            source: source,
            workspace: "ws",
            sink: sink,
            devices: devices,
            sound: { [unowned self] in self.sounds.append($0) },
            soundsOn: { [unowned self] in self.soundsOn },
            uptime: { [unowned self] in self.now },
            focusedComposer: { [unowned self] in self.composer },
            insert: { [unowned self] in self.inserted.append(($0, $1, $2)) },
            pointer: { VoicePointer(section: "agents", selection: .init(session: "agt_x")) }
        )
    }

    func releaseSpeech() {
        holdSpeech = false
        speechGate?.resume()
        speechGate = nil
    }

    func releaseStart() {
        holdStart = false
        startGate?.resume()
        startGate = nil
    }

    func releaseEnd() {
        holdEnd = false
        endGate?.resume()
        endGate = nil
    }

    private func run(_ invocation: CommandInvocation) async -> Result<JSONValue, ClubmateError> {
        calls.append(invocation)
        if failing.contains(invocation.id) { return .failure(.notRunning) }
        switch invocation.id {
        case "voice.start":
            if holdStart { await withCheckedContinuation { startGate = $0 } }
            if mutedStart { return .failure(.rpc(code: 1, message: "plugin voice command.run: voice mode is muted")) }
            if busyStarts > 0 {
                busyStarts -= 1
                return .success(.object(["busy": .bool(true)]))
            }
            return .success(.object(["utterance": .string("vu_1")]))
        case "voice.audio":
            return .success(.object(["partial": .string("при")]))
        case "voice.end":
            if holdEnd { await withCheckedContinuation { endGate = $0 } }
            return .success(.object(["heard": .string("привет")]))
        case "voice.state":
            let raw = states.count > 1 ? states.removeFirst() : states[0]
            return .success(decode(raw))
        case "voice.conversation", "voice.conversation-active":
            return .success(decode(conversation))
        case "voice.conversation-mic" where invocation.args["muted"] != nil, "voice.conversation-quiet":
            return .success(decode(conversation))
        case "voice.speech":
            if holdSpeech {
                speechHeld = true
                await withCheckedContinuation { speechGate = $0 }
                speechReleased = true
                return .success(decode(#"{"pcm":"AQI=","next":2,"done":false}"#))
            }
            return .success(decode(speech.count > 1 ? speech.removeFirst() : speech[0]))
        default:
            return .success(.null)
        }
    }

    private func decode(_ raw: String) -> JSONValue {
        try! JSONDecoder().decode(JSONValue.self, from: Data(raw.utf8))
    }
}

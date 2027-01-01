import PhotosUI
import SwiftUI

import CompanionKit

struct ComposerInstead {
    let label: String
    let run: () -> Void
}

extension Color {
    /// The ink of an empty field's hint, the same as a system prompt.
    static var hint: Color { Color(uiColor: .placeholderText) }
}

/// The heights that the field and its rows may take: `full` leaves all free, `most` only what must stay in view. Two lines of text may go over `full`.
struct FieldRoom: Equatable {
    let full: CGFloat
    let most: CGFloat
}

/// Offers the field its room. The rows around the text take their height first and the text gets the rest, so nothing here follows from a measured height.
private struct FieldFit: Layout {
    let room: FieldRoom?
    let line: CGFloat

    private func offer(_ width: CGFloat?, _ subviews: Subviews) -> ProposedViewSize {
        guard let room, let field = subviews.first else { return .init(width: width, height: nil) }
        let twoLines = field.sizeThatFits(.init(width: width, height: 0)).height + line
        return .init(width: width, height: max(0, max(room.full, min(room.most, twoLines))))
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        subviews.first?.sizeThatFits(offer(proposal.width, subviews)) ?? .zero
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, proposal: offer(bounds.width, subviews))
    }
}

private extension View {
    func fits(_ room: FieldRoom?) -> some View {
        FieldFit(room: room, line: UIFont.preferredFont(forTextStyle: .body).lineHeight) { self }
    }
}

/// The menu left of the field. On the iPhone it also starts voice mode, so that the text gets the room of a second button.
private struct ComposerAttach: View {
    let session: String?
    let phone: Bool
    let photos: () -> Void
    let files: () -> Void

    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation
    @Environment(VoiceMode.self) private var mode

    private var call: (target: VoiceTarget, session: String)? {
        guard phone, let session, let target = navigation.voiceModeTarget(model, mode) else { return nil }
        return (target, session)
    }

    var body: some View {
        let call = call
        let label = call == nil ? "Attach" : "Attach, Start voice mode"
        Menu {
            Button("Photos or Videos", systemImage: "photo.on.rectangle", action: photos)
            Button("Files", systemImage: "folder", action: files)
            if let call {
                Divider()
                Button("Start voice mode", systemImage: "waveform") { navigation.startVoiceMode(mode, at: call.target, session: call.session) }
                    .accessibilityIdentifier("voice.mode.start")
            }
        } label: {
            Label(label, systemImage: phone ? "plus" : "photo")
                .labelStyle(.iconOnly)
                .font(.body.weight(.semibold))
                .frame(width: 30, height: 30)
        }
        // iOS turns the entries around when the menu opens upwards.
        .menuOrder(phone ? .fixed : .automatic)
        .buttonStyle(.glass)
        .buttonBorderShape(.circle)
        .accessibilityLabel(label)
    }
}

struct ComposerView: View {
    @Binding var draft: String
    let dictation: String
    @Binding var attachments: [ComposerAttachment]
    @Binding var focused: Bool
    let caret: ComposerCaret
    let session: AgentSession?
    var liveSession: String?
    var sendTitle: String?
    var hasFiles = false
    let enabled: Bool
    var blocked: String? = nil
    var note: String? = nil
    var instead: ComposerInstead? = nil
    var canSend = true
    let sending: Bool
    var wide = false
    /// The space beside the row on a narrow screen, when the view around it has none.
    var edge: CGFloat = 12
    /// The height that the whole composer may take before its text scrolls. In a chat the chat gives it.
    var room: FieldRoom?
    var hint: String?
    var ask: AskComposer?
    var askChipClose: (String) -> Void = { _ in }
    var trailing: String?
    var reopen: (FailureAction) -> Void = { _ in }
    var continued: HandoffNext?
    var offline = false
    var openNext: (String) -> Void = { _ in }
    var escape: (() -> Void)?
    var go: ((PaneArrow) -> Void)?
    let send: () -> Void
    @State private var picked: [PhotosPickerItem] = []
    @State private var importing = 0
    @State private var choosingPhotos = false
    @State private var choosingFiles = false
    @State private var tooLarge: [String] = []
    @State private var unreadable: [String] = []
    @Environment(AppNavigation.self) private var navigation
    @Environment(\.chatSeat) private var seat
    @Environment(\.ownerTab) private var tab

    private var field: ComposerFocus.Field? {
        guard let page = seat?.drawn?.ref, let liveSession else { return nil }
        return .init(page: page, tab: tab, id: liveSession)
    }

    @Environment(VoiceSession.self) private var voice
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.verticalSizeClass) private var height

    @Environment(\.objectQueue) private var queue
    @Environment(\.chatFieldGrowth) private var growth
    @Environment(\.chatFieldRoom) private var chatRoom
    private var compactInput: Bool {
        height == .compact || (room == nil && horizontalSizeClass == .compact && typeSize.isAccessibilitySize && focused && !queue.isEmpty)
    }

    private var phone: Bool { PadLayout.phoneRow(navigation.layout) }
    private var sessionID: String? { liveSession ?? session?.id }

    private var attachedBytes: Int {
        attachments.reduce(0) { $0 + $1.bytes }
    }

    private var empty: Bool {
        draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && attachments.isEmpty && !hasFiles
    }

    private func closedLabel(short: Bool) -> some View {
        Text(short ? "Closed" : session?.autoClosed == true ? "Closed after it finished" : "This session is closed")
            .font(.subheadline)
            .foregroundStyle(Color.captionInk)
            .lineLimit(1)
    }

    private func closedRow(short: Bool) -> some View {
        HStack(spacing: 10) {
            closedLabel(short: short)
            Spacer(minLength: 8)
            ComposerMic()
            reopenButton
        }
    }

    private var closedFooter: some View {
        VStack(spacing: 0) {
            Color.border.frame(height: 1)
            ViewThatFits(in: .horizontal) {
                closedRow(short: false)
                closedRow(short: true)
            }
            .frame(minHeight: 44)
            .padding(.vertical, 10)
            .padding(.horizontal, PadLayout.on(horizontalSizeClass) ? 0 : 16)
        }
        .padding(.horizontal, PadLayout.on(horizontalSizeClass) ? PadLayout.margin : 0)
        .chatColumn()
        .background(Color.ground)
    }

    @ViewBuilder
    private var reopenButton: some View {
        if let action = session?.reopen {
            Button { reopen(action) } label: {
                Text(action.label)
                    .font(.subheadline.weight(.semibold))
                    .lineLimit(1)
                    .padding(.horizontal, 15)
                    .frame(minHeight: 44)
                    .background(Color.surface2, in: .capsule)
                    .contentShape(.capsule)
            }
            .buttonStyle(.plain)
            .disabled(!enabled || blocked != nil)
            .opacity(!enabled || blocked != nil ? 0.5 : 1)
        }
    }

    private func captionRow(@ViewBuilder _ content: () -> some View) -> some View {
        let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 8)) : AnyLayout(HStackLayout(alignment: .firstTextBaseline, spacing: 12))
        return layout { content() }
    }

    private func continuedCaption(_ next: HandoffNext) -> some View {
        Text(next.caption(offline: offline))
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            .multilineTextAlignment(.center)
            .lineLimit(2)
            .accessibilityIdentifier("handoff.caption")
    }

    @ViewBuilder
    private func openNextButton(_ id: String, plain: Bool, wide: Bool) -> some View {
        let button = Button { openNext(id) } label: {
            let label = Label("Open new session", systemImage: "arrow.turn.down.right")
            Group { if plain { label } else { label.prominentInk() } }
                .lineLimit(wide ? nil : 1)
                .frame(maxWidth: wide ? .infinity : nil, minHeight: 30)
        }
        .font(.callout.weight(.semibold))
        .controlSize(.regular)
        .accessibilityIdentifier("handoff.open")
        if plain {
            button.buttonStyle(.glass)
        } else {
            button.buttonStyle(.glassProminent)
        }
    }

    private func continuedFooter(_ next: HandoffNext) -> some View {
        VStack(spacing: 10) {
            continuedCaption(next)
            if let id = next.session {
                ViewThatFits(in: .horizontal) {
                    HStack(spacing: 10) { ComposerMic(); openNextButton(id, plain: next.plain, wide: false) }
                    VStack(spacing: 10) { openNextButton(id, plain: next.plain, wide: true); ComposerMic() }
                }
            } else {
                closedLabel(short: false)
            }
        }
        .padding(.horizontal, 16)
        .padding(.bottom, 8)
    }

    private var placeholder: String {
        hint ?? session?.composerPlaceholder ?? "What should the agent do?"
    }

    private var fieldRoom: FieldRoom? { chatRoom ?? room }

    /// The circles do not grow with the text, so at the largest text their glyphs stop too.
    private var glyphs: ClosedRange<DynamicTypeSize> { .xSmall ... (phone ? .xxxLarge : .accessibility5) }

    /// "with your answers" stays together, so a narrow field breaks the hint before "with".
    private var hintWords: String {
        placeholder.replacingOccurrences(of: "with your answers", with: "with\u{a0}your\u{a0}answers")
    }

    /// A hint sizes the empty field, so under a limit one that is too tall gives its place to shorter words.
    @ViewBuilder private var emptyHint: some View {
        if fieldRoom == nil {
            Text(hintWords).wholeText()
        } else {
            ViewThatFits(in: .vertical) {
                if !compactInput {
                    Text(hintWords).wholeText()
                    Text(hint == nil ? "Describe the task" : "Message").wholeText()
                }
                Text("Message").lineLimit(1).minimumScaleFactor(0.5)
            }
        }
    }

    var body: some View {
        if session?.isClosed == true, let continued {
            continuedFooter(continued)
        } else if session?.isClosed == true {
            closedFooter
        } else {
            GlassEffectContainer(spacing: 10) {
                VStack(alignment: .leading, spacing: 8) {
                    if let hint = session?.composerHint {
                        Text(hint)
                            .font(.caption)
                            .foregroundStyle(Color.captionInk)
                            .wholeText()
                            .padding(.leading, 4)
                            .accessibilityIdentifier("composer.hint")
                    }
                    if !attachments.isEmpty || importing > 0 {
                        AttachmentsRow(attachments: $attachments, importing: importing)
                            .disabled(!enabled || sending)
                    }
                    HStack(alignment: compactInput ? .center : .bottom, spacing: 10) {
                        ComposerMic(into: dictation, still: phone).dynamicTypeSize(glyphs)
                        if !phone, let sessionID { VoiceModeEntry(session: sessionID) }
                        ComposerAttach(session: sessionID, phone: phone, photos: { choosingPhotos = true }, files: { choosingFiles = true })
                            .dynamicTypeSize(glyphs)
                            .disabled(!enabled)
                            .photosPicker(isPresented: $choosingPhotos, selection: $picked, maxSelectionCount: 4, matching: .any(of: [.images, .videos]))
                            .fileImporter(isPresented: $choosingFiles, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
                                if case .success(let urls) = result { addFiles(urls) }
                            }
                        VStack(alignment: .leading, spacing: 6) {
                            if let ask, let chip = ask.chip {
                                AskComposerChip(text: chip) { askChipClose(ask.request) }
                            }
                            // The empty hint sizes the field, so a long one is read whole; a tap under its first line still focuses the editor.
                            ZStack(alignment: .topLeading) {
                                ComposerTextView(text: $draft, caret: caret, focused: $focused, placeholder: placeholder, enabled: enabled, pasteImage: paste, escape: escape, go: go, singleLineHeight: compactInput, fits: fieldRoom != nil, field: field)
                                if draft.isEmpty {
                                    HStack(spacing: 6) {
                                        emptyHint.foregroundStyle(Color.hint)
                                        if let trailing { Text(trailing).font(.caption).hidden() }
                                    }
                                    .allowsHitTesting(false)
                                    .accessibilityHidden(true)
                                }
                            }
                            .onGeometryChange(for: CGFloat.self) { [growth] in growth == nil ? 0 : $0.size.height } action: {
                                growth?.wrappedValue = max(0, $0 - ceil(UIFont.preferredFont(forTextStyle: .body).lineHeight))
                            }
                            .background { Color.clear.contentShape(.rect).onTapGesture { focused = true } }
                            .overlay(alignment: .trailing) {
                                if let trailing, draft.isEmpty {
                                    Text(trailing)
                                        .font(.caption)
                                        .foregroundStyle(Color.captionInk)
                                        .allowsHitTesting(false)
                                }
                            }
                        }
                            .padding(.horizontal, 16)
                            .padding(.vertical, compactInput ? 4 : 11)
                            .glassEffect(.regular, in: .rect(cornerRadius: 22))
                            .disabled(!enabled)
                        if !(wide && empty && !sending) {
                            sendButton
                                .dynamicTypeSize(glyphs)
                                .disabled(!enabled)
                        }
                    }
                    if let suggestion = session?.suggestion, draft.isEmpty, attachments.isEmpty, blocked == nil {
                        SuggestedPrompt(text: suggestion) { draft = suggestion }
                    }
                    if let caption = fileCaption ?? ask?.caption ?? session?.composerCaption ?? note {
                        captionRow {
                            Text(caption)
                                .font(.caption)
                                .foregroundStyle(Color.captionInk)
                                .wholeText()
                                .frame(maxWidth: instead == nil ? nil : .infinity, alignment: .leading)
                                .accessibilityIdentifier("composer.caption")
                            if let instead {
                                Button(instead.label, action: instead.run)
                                    .font(.subheadline.weight(.semibold))
                                    .fixedSize()
                                    .buttonStyle(.borderless)
                                    .tint(Color.accent)
                                    .contentShape(.rect.inset(by: -12))
                                    .accessibilityIdentifier("composer.instead")
                            }
                        }
                        .padding(.horizontal, 4)
                    }
                }
            }
            .onChange(of: picked) { _, items in
                guard !items.isEmpty else { return }
                picked = []
                importing += items.count
                Task {
                    for item in items {
                        if let attachment = await ComposerMedia.load(item) {
                            attachments.append(attachment)
                        }
                        importing -= 1
                    }
                }
            }
            .onAppear {
                if let field, let selection = navigation.composerFocus.take(field, text: draft) {
                    caret.requested = selection
                    focused = true
                }
                if session == nil && liveSession == nil { focused = true }
            }
            .onChange(of: voice.dictated, initial: true) { old, new in insertDictation(shown: old == new) }
            // The field and its buttons have 4 pt of their own.
            .padding(.horizontal, PadLayout.on(horizontalSizeClass) ? PadLayout.margin - 4 : edge)
            .padding(.bottom, 8)
            .chatColumn()
            .fits(fieldRoom)
        }
    }

    @Environment(\.chatKeyboard) private var keyboard

    private var sendable: Bool {
        enabled && canSend && !empty && !sending && importing == 0 && attachedBytes <= ComposerAttachment.maxBytes
    }

    private var sendButton: some View {
        Button(action: submit) {
            Group {
                if sending {
                    ProgressView()
                } else {
                    Image(systemName: "arrow.up").font(.body.weight(.bold))
                }
            }
            .prominentInk()
            .frame(width: 30, height: 30)
        }
        .buttonStyle(.glassProminent)
        .buttonBorderShape(.circle)
        .disabled(!sendable)
        .keyboardShortcut(keyboard == nil ? KeyboardShortcut(.return, modifiers: .command) : nil)
        .onChange(of: sendable ? (sendTitle ?? "Send") : nil, initial: true) { _, label in keyboard?.sendLabel = label }
        .onChange(of: keyboard?.submission) { if sendable { submit() } }
        .onDisappear { keyboard?.sendLabel = nil }
        .accessibilityLabel(sendTitle ?? ask?.send ?? session?.sendLabel ?? "Send")
    }

    private func insertDictation(shown: Bool) {
        guard let dictated = voice.take(dictation) else { return }
        let inserted = Dictation.insert(dictated.text, into: draft, at: caret.offset)
        caret.requested = ComposerTextView.range(at: inserted.caret, in: inserted.text)
        draft = inserted.text
        guard dictated.send, !shown, enabled, canSend, !sending, importing == 0, attachedBytes <= ComposerAttachment.maxBytes else { return }
        submit()
    }

    private func submit() {
        focused = false
        tooLarge = []
        unreadable = []
        send()
    }

    private var fileCaption: String? {
        var lines = [blocked].compactMap(\.self) + unreadable.map { "\($0): The file can't be read." }
        if !tooLarge.isEmpty || attachedBytes > ComposerAttachment.maxBytes {
            let limit = "Attachments are limited to \(ByteCountFormatter.string(fromByteCount: Int64(ComposerAttachment.maxBytes), countStyle: .file)) per message"
            lines += tooLarge.isEmpty ? [limit] : tooLarge.map { "\($0): \(limit)" }
        }
        return lines.isEmpty ? nil : lines.joined(separator: "\n")
    }

    private func addFiles(_ urls: [URL]) {
        tooLarge = []
        unreadable = []
        for url in urls {
            let scoped = url.startAccessingSecurityScopedResource()
            defer { if scoped { url.stopAccessingSecurityScopedResource() } }
            let size = (try? url.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0
            guard attachedBytes + size <= ComposerAttachment.maxBytes else {
                tooLarge.append(url.lastPathComponent)
                continue
            }
            guard let data = try? Data(contentsOf: url) else {
                unreadable.append(url.lastPathComponent)
                continue
            }
            attachments.append(.file(name: url.lastPathComponent, data: data))
        }
    }

    private func paste(_ data: Data) {
        if let jpeg = PhotoEncoder.jpeg(data) { attachments.append(.photo(jpeg)) }
    }
}

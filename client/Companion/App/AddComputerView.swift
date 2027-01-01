import SwiftUI
import VisionKit

import CompanionKit

struct AddComputerView: View {
    static let macDownload = URL(string: "https://github.com/ggfarmco/clubmate")!

    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation
    @Environment(PairingFlow.self) private var pairing
    @Environment(\.dismiss) private var dismiss
    @State private var scanning = false

    var body: some View {
        NavigationStack {
            Form {
                if let trouble = pairing.trouble {
                    Section {
                        VStack(alignment: .leading, spacing: 4) {
                            Text(trouble.title).font(.headline)
                            Text(trouble.detail).foregroundStyle(Color.captionInk)
                        }
                        .accessibilityElement(children: .combine)
                        .accessibilityIdentifier("pair.trouble")
                    }
                }
                if let review = pairing.review {
                    InvitationSections(review: review)
                } else if let offer = pairing.offer {
                    JoinSections(offer: offer)
                } else if let wait {
                    WaitSections(wait: wait) { pairing.closed() }
                } else if pairing.isWorking {
                    ProgressView("Reading the invitation").frame(maxWidth: .infinity)
                } else {
                    if !model.joining.waits.isEmpty {
                        Section("Waiting") {
                            ForEach(model.joining.waits) { wait in
                                Button { pairing.show(wait) } label: { WaitRow(wait: wait) }
                                    .foregroundStyle(Color.primary)
                            }
                        }
                    }
                    entry
                    damaged
                }
            }
            .navigationTitle(wait.map { $0.failure == nil ? InvitationWords.waiting($0.from) : $0.workspace } ?? "Open invitation")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(pairing.isWorking ? "Stop" : "Cancel", systemImage: "xmark") { pairing.isWorking ? pairing.cancel() : dismiss() }
                }
            }
            .safeAreaInset(edge: .bottom) {
                if pairing.review != nil {
                    connect
                } else if let offer = pairing.offer {
                    action(pairing.isWorking ? "Requesting" : "Request access", id: "join.request") { pairing.join(offer, model: model) }
                } else if pairing.canRetry {
                    action("Try again", id: "join.again") { pairing.retry(model: model) }
                }
            }
            .fullScreenCover(isPresented: $scanning) {
                ScannerSheet { code in
                    scanning = false
                    open(code)
                }
            }
            .interactiveDismissDisabled(pairing.isWorking)
            .onDisappear { pairing.closed() }
            .onChange(of: wait) { old, now in
                // The answer came while the user looked at this request.
                guard now == nil, let old, pairing.waiting == old.id else { return }
                if model.store.computers.contains(where: { $0.id == old.computerID }) { pairing.joined(old.computerID, navigation: navigation) } else { pairing.closed() }
            }
            .task {
                guard navigation.scanOnPair else { return }
                navigation.scanOnPair = false
                scanning = QRScannerView.canScan
            }
        }
    }

    private var wait: JoinWait? { pairing.waiting.flatMap { id in model.joining.waits.first { $0.id == id } } }

    private var entry: some View {
        Section {
            Button("Scan QR code", systemImage: "qrcode.viewfinder") { scanning = true }
                .disabled(!QRScannerView.canScan)
                .accessibilityIdentifier("pair.scan")
            PasteButton(payloadType: String.self) { strings in strings.first.map(open) }
                .labelStyle(.titleAndIcon)
                .accessibilityIdentifier("pair.paste")
        } header: {
            Text("Link or QR code")
        } footer: {
            Text((QRScannerView.isAvailable ? "" : "The camera scanner isn't available here. Copy the link on the computer and paste it. ") + "On the computer, choose Clubmate › Pair iPhone or iPad. " + ConnectionWords.invitation)
        }
    }

    /// Their rows cannot be read, so they are not in the list of computers. Only a choice made here lets an invitation take the place of one.
    @ViewBuilder
    private var damaged: some View {
        let ids = model.store.damagedIDs.sorted(), lost = model.store.unidentifiedRows
        if !ids.isEmpty || lost > 0 {
            Section {
                ForEach(ids, id: \.self) { id in
                    Button {
                        pairing.recovering = pairing.recovering == id ? nil : id
                    } label: {
                        HStack {
                            Text(verbatim: id).font(.mono(.footnote)).lineLimit(1).truncationMode(.middle)
                            Spacer(minLength: 8)
                            if pairing.recovering == id { Image(systemName: "checkmark").fontWeight(.semibold) }
                        }
                        .contentShape(.rect)
                    }
                    .accessibilityAddTraits(pairing.recovering == id ? .isSelected : [])
                    .accessibilityIdentifier("pair.damaged." + id)
                }
            } header: {
                Text("Damaged pairings")
            } footer: {
                Text(ids.isEmpty ? "\(lost) saved pairings can't be read. Pair these computers again." : "Choose the computer, then open a new invitation from it. Its drafts stay here.")
            }
        }
    }

    private var connect: some View {
        action(pairing.isWorking ? "Connecting" : pairing.trouble == nil ? "Connect" : "Try again", id: "pair.connect") {
            pairing.connect(model: model, navigation: navigation)
        }
    }

    private func action(_ title: String, id: String, _ run: @escaping () -> Void) -> some View {
        Button(action: run) {
            HStack(spacing: 8) {
                if pairing.isWorking { ProgressView() }
                Text(title)
            }
            .prominentInk()
            .frame(maxWidth: .infinity, minHeight: 32)
        }
        .buttonStyle(.glassProminent)
        .disabled(pairing.isWorking)
        .padding(.horizontal, 20)
        .padding(.bottom, 12)
        .accessibilityIdentifier(id)
    }

    private func open(_ text: String) {
        pairing.received(text, model: model, navigation: navigation)
    }
}

/// A code from the original computer for a pairing that this device kept but cannot prove. The user came here from that computer's page.
struct VerifyComputerView: View {
    let computer: Computer
    let proof: CompanionModel.Proof
    @Environment(CompanionModel.self) private var model
    @Environment(ClientHost.self) private var host
    @Environment(\.dismiss) private var dismiss
    @State private var scanning = false
    @State private var isWorking = false
    @State private var trouble: String?

    var body: some View {
        NavigationStack {
            Form {
                if let trouble {
                    Section {
                        Label(trouble, systemImage: "exclamationmark.triangle.fill")
                            .foregroundStyle(Color.dangerInk)
                            .accessibilityIdentifier("verify.trouble")
                    }
                }
                Section {
                    LabeledContent("Computer", value: computer.name)
                    Button("Scan QR code", systemImage: "qrcode.viewfinder") { scanning = true }
                        .disabled(!QRScannerView.canScan)
                    PasteButton(payloadType: String.self) { strings in strings.first.map(verify) }
                        .labelStyle(.titleAndIcon)
                } footer: {
                    Text(proof == .witness
                         ? "\(computer.name) shows the code when it has to prove that it is the same computer. This \(ClientHost.device.name) confirms the key that it kept."
                         : "This \(ClientHost.device.name) has no key for \(computer.name). Scan the code on that computer only.")
                }
            }
            .disabled(isWorking)
            .navigationTitle(ConnectionWords.verify)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel", systemImage: "xmark") { dismiss() }
                }
            }
            .fullScreenCover(isPresented: $scanning) {
                ScannerSheet { code in
                    scanning = false
                    verify(code)
                }
            }
        }
    }

    private func verify(_ text: String) {
        trouble = nil
        isWorking = true
        Task {
            defer { isWorking = false }
            do {
                guard let url = URL(string: text.trimmingCharacters(in: .whitespacesAndNewlines)) else { throw PairingLink.Problem.notAPairingLink }
                try await model.verify(url, computer: computer.id)
                host.retry(computer.id)
                dismiss()
            } catch {
                trouble = switch error {
                case AdmissionProblem.unknownKey: ConnectionWords.unknownKey
                case is PairingLink.Problem: "This isn't a verification code of \(computer.name)."
                case is AdmissionProblem: "\(computer.name) didn't accept it. " + ConnectionWords.missingProof
                default: InvitationFailure(LinkFailure.from(error), computer: computer.name, device: ClientHost.device).detail
                }
            }
        }
    }
}

struct ScannerSheet: View {
    let found: (String) -> Void
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            QRScannerView(found: found)
                .task {
                    guard let code = QRScannerView.fixtureCode else { return }
                    try? await Task.sleep(for: .seconds(1))
                    found(code)
                }
                .ignoresSafeArea()
                .overlay(alignment: .bottom) {
                    Text("Point the camera at the code in Clubmate on the computer.")
                        .font(.callout)
                        .padding(.horizontal, 18)
                        .padding(.vertical, 12)
                        .glassEffect()
                        .padding(.bottom, 40)
                }
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("Cancel", systemImage: "xmark") { dismiss() }
                    }
                }
        }
    }
}

struct QRScannerView: UIViewControllerRepresentable {
    let found: (String) -> Void

    static var isAvailable: Bool {
        DataScannerViewController.isSupported && DataScannerViewController.isAvailable
    }

    static var canScan: Bool { isAvailable || fixtureCode != nil }

    static var fixtureCode: String? {
        #if DEBUG
        UserDefaults.standard.string(forKey: "scan").map(FixtureMac.invitation)
        #else
        nil
        #endif
    }

    func makeUIViewController(context: Context) -> DataScannerViewController {
        let scanner = DataScannerViewController(recognizedDataTypes: [.barcode(symbologies: [.qr])], qualityLevel: .balanced, isHighlightingEnabled: true)
        scanner.delegate = context.coordinator
        try? scanner.startScanning()
        return scanner
    }

    func updateUIViewController(_ controller: DataScannerViewController, context: Context) {}

    static func dismantleUIViewController(_ controller: DataScannerViewController, coordinator: Coordinator) {
        controller.stopScanning()
    }

    func makeCoordinator() -> Coordinator {
        Coordinator(found: found)
    }

    final class Coordinator: NSObject, DataScannerViewControllerDelegate {
        let found: (String) -> Void
        private var done = false

        init(found: @escaping (String) -> Void) {
            self.found = found
        }

        func dataScanner(_ scanner: DataScannerViewController, didAdd items: [RecognizedItem], allItems: [RecognizedItem]) {
            guard !done else { return }
            for item in items {
                if case .barcode(let code) = item, let value = code.payloadStringValue, value.hasPrefix(PairingLink.scheme + "://") {
                    done = true
                    scanner.stopScanning()
                    found(value)
                    return
                }
            }
        }
    }
}

import SwiftUI

import ClubmateProtocol

/// The QR code of an invitation for another person. The link comes in the answer to a press.
struct InvitationCode: View {
    private static let side: CGFloat = 260

    let link: String
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            VStack(spacing: 16) {
                if let code = QRCode.image(link, minSide: Int(Self.side) * 3) {
                    Image(decorative: code, scale: 1)
                        .interpolation(.none)
                        .resizable()
                        .frame(width: Self.side, height: Self.side)
                        .padding(12)
                        .background(.white, in: RoundedRectangle(cornerRadius: 16))
                        .accessibilityLabel("QR code of the invitation")
                } else {
                    Text("The QR code could not be made. Copy the invitation instead.")
                }
                Text("One use · 24 h. Only you can approve the request.")
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .multilineTextAlignment(.center)
            }
            .padding(16)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Color.ground)
            .navigationTitle("Scan with Clubmate")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
        }
    }
}

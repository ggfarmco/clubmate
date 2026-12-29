import CompanionKit

extension DocEntry {
    var symbol: String {
        isArtifact ? "chart.bar.doc.horizontal" : "doc.richtext"
    }
}

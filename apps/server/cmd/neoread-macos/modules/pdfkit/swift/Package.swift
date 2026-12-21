// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Pdfkit",
    platforms: [.macOS(.v13)],
    products: [.library(name: "Pdfkit", type: .dynamic, targets: ["Pdfkit"])],
    dependencies: [],
    targets: [
        .target(name: "Pdfkit"),
    ],
    swiftLanguageModes: [.v5]
)

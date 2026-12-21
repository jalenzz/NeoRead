import Foundation
import CoreGraphics
import CoreText
import PDFKit
#if canImport(AppKit)
import AppKit
#endif

enum TestFixtureGenerator {
    static func generateAll(in dir: String) throws -> TestPDFBundle {
        let fm = FileManager.default
        let dirURL = URL(fileURLWithPath: dir, isDirectory: true)
        try fm.createDirectory(at: dirURL, withIntermediateDirectories: true)

        let paperURL = dirURL.appendingPathComponent("paper.pdf")
        let scannedURL = dirURL.appendingPathComponent("scanned.pdf")
        let rotatedURL = dirURL.appendingPathComponent("rotated.pdf")
        let formURL = dirURL.appendingPathComponent("form-xobject.pdf")

        try generatePaperPDF(to: paperURL)
        try generateScannedPDF(to: scannedURL)
        try generateRotatedPDF(to: rotatedURL)
        try generateFormXObjectPDF(to: formURL)

        return TestPDFBundle(
            paperPDFPath: paperURL.path,
            scannedPDFPath: scannedURL.path,
            rotatedPDFPath: rotatedURL.path,
            formXObjectPDFPath: formURL.path
        )
    }

    private static func drawText(_ text: String, in rect: CGRect, fontSize: CGFloat, bold: Bool = false, context: CGContext) {
        let font = CTFontCreateWithName((bold ? "Helvetica-Bold" : "Helvetica") as CFString, fontSize, nil)
        let attrStr = NSAttributedString(string: text, attributes: [.font: font, .foregroundColor: CGColor(gray: 0.1, alpha: 1)])
        let frame = CTFramesetterCreateFrame(CTFramesetterCreateWithAttributedString(attrStr), CFRangeMake(0, attrStr.length), CGPath(rect: rect, transform: nil), nil)
        context.saveGState()
        context.textMatrix = .identity
        CTFrameDraw(frame, context)
        context.restoreGState()
    }

    private static func makeFigureBitmap(width: Int, height: Int) -> CGImage? {
        guard let ctx = CGContext(
            data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: width * 4,
            space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
        ) else { return nil }
        ctx.setFillColor(CGColor(red: 0.94, green: 0.96, blue: 0.99, alpha: 1))
        ctx.fill(CGRect(x: 0, y: 0, width: width, height: height))
        ctx.setFillColor(CGColor(red: 0.22, green: 0.48, blue: 0.88, alpha: 1))
        ctx.fill(CGRect(x: width / 6, y: 20, width: width / 3, height: height - 40))
        return ctx.makeImage()
    }

    private static func generatePaperPDF(to url: URL) throws {
        var box = CGRect(x: 0, y: 0, width: 612, height: 792)
        guard let ctx = CGContext(url as CFURL, mediaBox: &box, nil) else {
            throw NSError(domain: "TestFixtureGenerator", code: 1)
        }
        ctx.beginPDFPage(nil)
        ctx.setFillColor(CGColor(gray: 1, alpha: 1))
        ctx.fill(box)
        drawText("1. Introduction", in: CGRect(x: 54, y: 690, width: 240, height: 24), fontSize: 13, bold: true, context: ctx)
        drawText(
            "Local-first academic readers require precise text selection, responsive zooming, and stable normalized annotation geometry. In this prototype we evaluate Apple PDFKit against PDF.js across layout blocks, citations [1], and bilingual reading workflows. See Fig. 1 for latency benchmarks and Section 2 for coordinate mapping details.",
            in: CGRect(x: 54, y: 510, width: 240, height: 170), fontSize: 10.5, context: ctx
        )
        if let fig = makeFigureBitmap(width: 240, height: 130) {
            ctx.draw(fig, in: CGRect(x: 318, y: 520, width: 240, height: 130))
        }
        drawText("Fig. 1: Rendering latency chart.", in: CGRect(x: 318, y: 486, width: 240, height: 26), fontSize: 9.5, context: ctx)
        ctx.endPDFPage()

        ctx.beginPDFPage(nil)
        ctx.setFillColor(CGColor(gray: 1, alpha: 1))
        ctx.fill(box)
        drawText("[1] Apple Developer Documentation. PDFKit Framework Reference.", in: CGRect(x: 54, y: 680, width: 504, height: 50), fontSize: 11, context: ctx)
        ctx.endPDFPage()
        ctx.closePDF()
    }

    private static func generateScannedPDF(to url: URL) throws {
        let w = 612, h = 792
        guard let bctx = CGContext(
            data: nil, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4,
            space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
        ) else { throw NSError(domain: "TestFixtureGenerator", code: 2) }
        bctx.setFillColor(CGColor(red: 0.98, green: 0.97, blue: 0.95, alpha: 1))
        bctx.fill(CGRect(x: 0, y: 0, width: w, height: h))
        drawText("SCANNED BITMAP PAGE", in: CGRect(x: 60, y: 680, width: 480, height: 40), fontSize: 18, bold: true, context: bctx)
        guard let img = bctx.makeImage() else { throw NSError(domain: "TestFixtureGenerator", code: 3) }
        var box = CGRect(x: 0, y: 0, width: 612, height: 792)
        guard let ctx = CGContext(url as CFURL, mediaBox: &box, nil) else { throw NSError(domain: "TestFixtureGenerator", code: 4) }
        ctx.beginPDFPage(nil)
        ctx.draw(img, in: box)
        ctx.endPDFPage()
        ctx.closePDF()
    }

    private static func generateRotatedPDF(to url: URL) throws {
        var box = CGRect(x: 0, y: 0, width: 600, height: 800)
        guard let ctx = CGContext(url as CFURL, mediaBox: &box, nil) else { throw NSError(domain: "TestFixtureGenerator", code: 5) }
        for rot in [0, 90, 180, 270] {
            ctx.beginPDFPage(nil)
            ctx.setFillColor(CGColor(gray: 1, alpha: 1))
            ctx.fill(box)
            drawText("Rot \(rot)", in: CGRect(x: 100, y: 400, width: 200, height: 40), fontSize: 14, context: ctx)
            ctx.endPDFPage()
        }
        ctx.closePDF()
        if let doc = PDFDocument(url: url) {
            for (i, rot) in [0, 90, 180, 270].enumerated() {
                if let p = doc.page(at: i) {
                    p.rotation = rot
                    if i == 1 { p.setBounds(CGRect(x: 40, y: 60, width: 500, height: 680), for: .cropBox) }
                }
            }
            if let data = doc.dataRepresentation() { try data.write(to: url, options: .atomic) }
        }
    }

    /// Writes a minimal valid PDF whose embedded `/Subtype /Image` lives INSIDE a nested
    /// `/Subtype /Form` XObject (with a `/Matrix` offset) to verify recursive Form XObject scanning!
    private static func generateFormXObjectPDF(to url: URL) throws {
        // 2x2 solid bright blue RGB image (12 bytes raw)
        let imgBytes: [UInt8] = [
            235, 245, 255,  235, 245, 255,
            235, 245, 255,  235, 245, 255,
        ]
        // Form stream places /Im0 at [0, 0, 160, 100] inside the form
        let formContent = "q 160 0 0 100 0 0 cm /Im0 Do Q\n"
        // Page stream places /Fm0 at (200, 400) via CTM + form Matrix
        let pageContent = "q 1 0 0 1 1 1 1 rg 0 0 612 792 re f Q\nq 1 0 0 1 200 400 cm /Fm0 Do Q\n"

        var out = Data("%PDF-1.4\n".utf8)
        var offsets: [Int] = [0]
        func addObj(_ body: Data) {
            offsets.append(out.count)
            let num = offsets.count - 1
            out.append(contentsOf: "\(num) 0 obj\n".utf8)
            out.append(body)
            out.append(contentsOf: "\nendobj\n".utf8)
        }

        // 1: Catalog, 2: Pages, 3: Page, 4: Page Contents, 5: Form XObject, 6: Image XObject
        addObj(Data("<< /Type /Catalog /Pages 2 0 R >>".utf8))
        addObj(Data("<< /Type /Pages /Kids [3 0 R] /Count 1 >>".utf8))
        addObj(Data("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /XObject << /Fm0 5 0 R >> >> /Contents 4 0 R >>".utf8))
        addObj(Data("<< /Length \(pageContent.utf8.count) >>\nstream\n\(pageContent)endstream".utf8))
        addObj(Data("<< /Type /XObject /Subtype /Form /BBox [0 0 160 100] /Matrix [1 0 0 1 20 30] /Resources << /XObject << /Im0 6 0 R >> >> /Length \(formContent.utf8.count) >>\nstream\n\(formContent)endstream".utf8))

        var imgObj = Data("<< /Type /XObject /Subtype /Image /Width 2 /Height 2 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Length \(imgBytes.count) >>\nstream\n".utf8)
        imgObj.append(contentsOf: imgBytes)
        imgObj.append(contentsOf: "\nendstream".utf8)
        addObj(imgObj)

        let xrefOffset = out.count
        var xref = "xref\n0 \(offsets.count)\n0000000000 65535 f \n"
        for i in 1..<offsets.count {
            xref += String(format: "%010d 00000 n \n", offsets[i])
        }
        xref += "trailer\n<< /Size \(offsets.count) /Root 1 0 R >>\nstartxref\n\(xrefOffset)\n%%EOF\n"
        out.append(contentsOf: xref.utf8)
        try out.write(to: url, options: .atomic)
    }
}

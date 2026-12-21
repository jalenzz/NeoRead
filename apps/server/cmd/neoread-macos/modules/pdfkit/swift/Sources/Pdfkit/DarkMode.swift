import Foundation
import CoreGraphics
import CoreImage
import PDFKit
#if canImport(AppKit)
import AppKit
#endif

/// Thread-safe shared theme + figure-block state read by `ThemedPDFPage` during PDFKit rendering.
final class PDFThemeState: @unchecked Sendable {
    private let lock = NSLock()
    private var _theme = ThemeConfig(
        mode: "light",
        darkContrast: "soft",
        darkImageMode: "preserve",
        zoom: 1.0
    )
    private var _imageRectsCache: [ObjectIdentifier: [CGRect]] = [:]
    private var _imageBlocksByPage: [Int: [Rect]] = [:]

    var theme: ThemeConfig {
        get { lock.withLock { _theme } }
        set { lock.withLock { _theme = newValue } }
    }

    func setBlocks(_ blocks: [PDFBlock]) {
        var map: [Int: [Rect]] = [:]
        for b in blocks where b.isImage {
            map[b.page, default: []].append(b.bounds)
        }
        lock.withLock {
            _imageBlocksByPage = map
        }
    }

    func cachedImageRects(for page: PDFPage, pageNumber: Int) -> [CGRect] {
        let key = ObjectIdentifier(page)
        let scanned: [CGRect]
        if let cached = lock.withLock({ _imageRectsCache[key] }) {
            scanned = cached
        } else {
            let extracted = PDFImageRectExtractor.extractImageRects(on: page)
            lock.withLock { _imageRectsCache[key] = extracted }
            scanned = extracted
        }
        let blockNorms = lock.withLock { _imageBlocksByPage[pageNumber] ?? [] }
        if blockNorms.isEmpty { return scanned }
        let blockRects = blockNorms.map { PDFCoordinateMapper.normalizedToPageRect($0, on: page) }
        return PDFImageRectExtractor.mergeRects(scanned, blockRects)
    }

    func clearCache() {
        lock.withLock {
            _imageRectsCache.removeAll()
        }
    }
}

/// Scans a PDFPage's content stream with CoreGraphics CGPDFScanner to find
/// bounding boxes (in PDF user space) of embedded `/Subtype /Image` XObjects,
/// recursively descending into `/Subtype /Form` XObjects (carrying accumulated
/// CTM, form `/Matrix`, and nested `/Resources`).
enum PDFImageRectExtractor {
    private static let maxFormDepth = 8

    private final class ScanContext {
        var ctm: CGAffineTransform
        var stack: [CGAffineTransform] = []
        var resources: CGPDFDictionaryRef?
        var parentStream: CGPDFContentStreamRef
        var depth: Int
        var visitedStreams: Set<CGPDFStreamRef>
        var imageRects: [CGRect] = []

        init(
            ctm: CGAffineTransform,
            resources: CGPDFDictionaryRef?,
            parentStream: CGPDFContentStreamRef,
            depth: Int,
            visitedStreams: Set<CGPDFStreamRef>
        ) {
            self.ctm = ctm
            self.resources = resources
            self.parentStream = parentStream
            self.depth = depth
            self.visitedStreams = visitedStreams
        }
    }

    static func extractImageRects(on page: PDFPage) -> [CGRect] {
        guard let cgPage = page.pageRef, let pageDict = cgPage.dictionary else { return [] }
        var resources: CGPDFDictionaryRef?
        _ = CGPDFDictionaryGetDictionary(pageDict, "Resources", &resources)
        let contentStream = CGPDFContentStreamCreateWithPage(cgPage)
        defer { CGPDFContentStreamRelease(contentStream) }

        let ctx = ScanContext(
            ctm: .identity,
            resources: resources,
            parentStream: contentStream,
            depth: 0,
            visitedStreams: []
        )
        scan(contentStream: contentStream, context: ctx)
        return ctx.imageRects
    }

    static func mergeRects(_ a: [CGRect], _ b: [CGRect]) -> [CGRect] {
        var out = a
        for rect in b {
            let duplicate = out.contains { existing in
                let inter = existing.intersection(rect)
                guard !inter.isNull else { return false }
                let minArea = min(existing.width * existing.height, rect.width * rect.height)
                return minArea > 0 && (inter.width * inter.height) / minArea > 0.85
            }
            if !duplicate {
                out.append(rect)
            }
        }
        return out
    }

    private static func scan(contentStream: CGPDFContentStreamRef, context: ScanContext) {
        guard let table = CGPDFOperatorTableCreate() else { return }
        defer { CGPDFOperatorTableRelease(table) }

        CGPDFOperatorTableSetCallback(table, "q") { _, info in
            guard let info else { return }
            let st = Unmanaged<ScanContext>.fromOpaque(info).takeUnretainedValue()
            st.stack.append(st.ctm)
        }
        CGPDFOperatorTableSetCallback(table, "Q") { _, info in
            guard let info else { return }
            let st = Unmanaged<ScanContext>.fromOpaque(info).takeUnretainedValue()
            if let prev = st.stack.popLast() { st.ctm = prev }
        }
        CGPDFOperatorTableSetCallback(table, "cm") { scanner, info in
            guard let info else { return }
            var f: CGPDFReal = 0, e: CGPDFReal = 0, d: CGPDFReal = 0, c: CGPDFReal = 0, b: CGPDFReal = 0, a: CGPDFReal = 0
            guard CGPDFScannerPopNumber(scanner, &f),
                  CGPDFScannerPopNumber(scanner, &e),
                  CGPDFScannerPopNumber(scanner, &d),
                  CGPDFScannerPopNumber(scanner, &c),
                  CGPDFScannerPopNumber(scanner, &b),
                  CGPDFScannerPopNumber(scanner, &a) else { return }
            let st = Unmanaged<ScanContext>.fromOpaque(info).takeUnretainedValue()
            let m = CGAffineTransform(a: a, b: b, c: c, d: d, tx: e, ty: f)
            st.ctm = m.concatenating(st.ctm)
        }
        CGPDFOperatorTableSetCallback(table, "Do") { scanner, info in
            guard let info else { return }
            var namePtr: UnsafePointer<Int8>?
            guard CGPDFScannerPopName(scanner, &namePtr), let namePtr else { return }
            let st = Unmanaged<ScanContext>.fromOpaque(info).takeUnretainedValue()
            guard let res = st.resources else { return }
            var xobjs: CGPDFDictionaryRef?
            guard CGPDFDictionaryGetDictionary(res, "XObject", &xobjs), let xobjs else { return }
            var stream: CGPDFStreamRef?
            guard CGPDFDictionaryGetStream(xobjs, namePtr, &stream), let stream,
                  let dict = CGPDFStreamGetDictionary(stream) else { return }
            var subtypePtr: UnsafePointer<Int8>?
            guard CGPDFDictionaryGetName(dict, "Subtype", &subtypePtr), let subtypePtr else { return }
            let subtype = String(cString: subtypePtr)

            if subtype == "Image" {
                let rect = CGRect(x: 0, y: 0, width: 1, height: 1).applying(st.ctm).standardized
                if rect.width > 8 && rect.height > 8 {
                    st.imageRects.append(rect)
                }
                return
            }

            if subtype == "Form", st.depth < PDFImageRectExtractor.maxFormDepth {
                guard !st.visitedStreams.contains(stream) else { return }

                var formMatrix = CGAffineTransform.identity
                var matrixArray: CGPDFArrayRef?
                if CGPDFDictionaryGetArray(dict, "Matrix", &matrixArray), let matrixArray,
                   CGPDFArrayGetCount(matrixArray) == 6 {
                    var vals = [CGPDFReal](repeating: 0, count: 6)
                    var ok = true
                    for i in 0..<6 {
                        if !CGPDFArrayGetNumber(matrixArray, i, &vals[i]) {
                            ok = false
                            break
                        }
                    }
                    if ok {
                        formMatrix = CGAffineTransform(a: vals[0], b: vals[1], c: vals[2], d: vals[3], tx: vals[4], ty: vals[5])
                    }
                }

                var formResources: CGPDFDictionaryRef?
                if !CGPDFDictionaryGetDictionary(dict, "Resources", &formResources) {
                    formResources = st.resources
                }
                guard let resolvedResources = formResources else { return }

                let childStream = CGPDFContentStreamCreateWithStream(stream, resolvedResources, st.parentStream)
                defer { CGPDFContentStreamRelease(childStream) }

                var nextVisited = st.visitedStreams
                nextVisited.insert(stream)
                let childCtx = ScanContext(
                    ctm: formMatrix.concatenating(st.ctm),
                    resources: resolvedResources,
                    parentStream: childStream,
                    depth: st.depth + 1,
                    visitedStreams: nextVisited
                )
                PDFImageRectExtractor.scan(contentStream: childStream, context: childCtx)
                st.imageRects.append(contentsOf: childCtx.imageRects)
            }
        }

        let info = Unmanaged.passUnretained(context).toOpaque()
        let scanner = CGPDFScannerCreate(contentStream, table, info)
        CGPDFScannerScan(scanner)
        CGPDFScannerRelease(scanner)
    }
}

enum PDFDarkModeRenderer {
    private static let srgbSpace = CGColorSpace(name: CGColorSpace.sRGB) ?? CGColorSpaceCreateDeviceRGB()
    private static let ciContext = CIContext(options: [
        .useSoftwareRenderer: false,
        .workingColorSpace: srgbSpace,
        .outputColorSpace: srgbSpace,
    ])

    static func draw(
        page: PDFPage,
        box: PDFDisplayBox,
        in context: CGContext,
        theme: ThemeConfig,
        imageRects: [CGRect],
        baseDraw: () -> Void
    ) {
        let mode = theme.mode.lowercased()
        let bounds = page.bounds(for: box)
        guard bounds.width > 0, bounds.height > 0 else {
            baseDraw()
            return
        }

        if mode != "sepia" && mode != "dark" {
            baseDraw()
            return
        }

        if mode == "sepia" {
            context.saveGState()
            baseDraw()
            context.setBlendMode(.multiply)
            context.setFillColor(CGColor(red: 0.965, green: 0.941, blue: 0.878, alpha: 1.0))
            context.fill(bounds)
            context.restoreGState()
            return
        }

        let pageArea = bounds.width * bounds.height
        let hasFullPageImage = imageRects.contains { ($0.width * $0.height) >= pageArea * 0.72 }
        let hasNativeText = !(page.string?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ?? true)
        let isScannedPage = hasFullPageImage && !hasNativeText

        let imageMode = theme.darkImageMode.isEmpty ? "preserve" : theme.darkImageMode.lowercased()
        if isScannedPage && imageMode == "preserve" {
            baseDraw()
            return
        }

        let ctmScale = max(1.0, min(3.0, hypot(context.ctm.a, context.ctm.b)))
        let maxDim: CGFloat = 2400
        let rawW = bounds.width * ctmScale
        let rawH = bounds.height * ctmScale
        let clampRatio = min(1.0, maxDim / max(1, max(rawW, rawH)))
        let pxW = max(1, Int(ceil(rawW * clampRatio)))
        let pxH = max(1, Int(ceil(rawH * clampRatio)))

        let cs = CGColorSpaceCreateDeviceRGB()
        guard let off = CGContext(
            data: nil,
            width: pxW,
            height: pxH,
            bitsPerComponent: 8,
            bytesPerRow: pxW * 4,
            space: cs,
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
        ) else {
            baseDraw()
            return
        }
        off.setFillColor(CGColor(gray: 1.0, alpha: 1.0))
        off.fill(CGRect(x: 0, y: 0, width: pxW, height: pxH))
        off.scaleBy(x: CGFloat(pxW) / bounds.width, y: CGFloat(pxH) / bounds.height)
        off.translateBy(x: -bounds.minX, y: -bounds.minY)
        if let cgPage = page.pageRef {
            off.drawPDFPage(cgPage)
        } else {
            baseDraw()
        }

        guard let sourceCG = off.makeImage(),
              let darkCG = applyDarkColorPipeline(to: sourceCG, contrast: theme.darkContrast) else {
            baseDraw()
            return
        }

        context.saveGState()
        context.draw(darkCG, in: bounds)

        if !isScannedPage && (imageMode == "preserve" || imageMode == "adaptive") {
            let figureRects = imageRects.filter { ($0.width * $0.height) < pageArea * 0.72 }
            for figRect in figureRects {
                let clipped = figRect.intersection(bounds)
                guard !clipped.isNull, clipped.width > 8, clipped.height > 8 else { continue }
                context.saveGState()
                context.clip(to: clipped)
                context.setFillColor(CGColor(gray: 1.0, alpha: 1.0))
                context.fill(clipped)
                baseDraw()
                context.restoreGState()
            }
        }
        context.restoreGState()
    }

    private static func applyDarkColorPipeline(to cgImage: CGImage, contrast: String) -> CGImage? {
        let input = CIImage(cgImage: cgImage)
        guard let invert = CIFilter(name: "CIColorInvert") else { return nil }
        invert.setValue(input, forKey: kCIInputImageKey)
        guard var current = invert.outputImage else { return nil }

        if let hue = CIFilter(name: "CIHueAdjust") {
            hue.setValue(current, forKey: kCIInputImageKey)
            hue.setValue(Double.pi, forKey: kCIInputAngleKey)
            if let out = hue.outputImage { current = out }
        }

        let isSoft = contrast.lowercased() != "high"
        if isSoft, let matrix = CIFilter(name: "CIColorMatrix") {
            let pr = 47.0 / 255.0, pg = 44.0 / 255.0, pb = 47.0 / 255.0
            let ir = 220.0 / 255.0, ig = 215.0 / 255.0, ib = 210.0 / 255.0
            matrix.setValue(current, forKey: kCIInputImageKey)
            matrix.setValue(CIVector(x: ir - pr, y: 0, z: 0, w: 0), forKey: "inputRVector")
            matrix.setValue(CIVector(x: 0, y: ig - pg, z: 0, w: 0), forKey: "inputGVector")
            matrix.setValue(CIVector(x: 0, y: 0, z: ib - pb, w: 0), forKey: "inputBVector")
            matrix.setValue(CIVector(x: 0, y: 0, z: 0, w: 1), forKey: "inputAVector")
            matrix.setValue(CIVector(x: pr, y: pg, z: pb, w: 0), forKey: "inputBiasVector")
            if let out = matrix.outputImage { current = out }
        }
        return ciContext.createCGImage(current, from: input.extent)
    }

    static func probePaper(page: PDFPage, pageNumber: Int, theme: ThemeConfig, imageRects: [CGRect]) -> PaperProbeResult {
        let size = 16
        let cs = CGColorSpaceCreateDeviceRGB()
        var pixels = [UInt8](repeating: 255, count: size * size * 4)
        let bounds = page.bounds(for: .cropBox)

        if let ctx = CGContext(
            data: &pixels,
            width: size,
            height: size,
            bitsPerComponent: 8,
            bytesPerRow: size * 4,
            space: cs,
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
        ) {
            ctx.setFillColor(CGColor(gray: 1.0, alpha: 1.0))
            ctx.fill(CGRect(x: 0, y: 0, width: size, height: size))
            ctx.scaleBy(x: CGFloat(size) / max(1, bounds.width), y: CGFloat(size) / max(1, bounds.height))
            ctx.translateBy(x: -bounds.minX, y: -bounds.minY)
            draw(page: page, box: .cropBox, in: ctx, theme: theme, imageRects: imageRects) {
                if let cgPage = page.pageRef {
                    ctx.drawPDFPage(cgPage)
                }
            }
        }

        var lumSum = 0.0
        for i in stride(from: 0, to: pixels.count, by: 4) {
            let r = Double(pixels[i]) / 255.0
            let g = Double(pixels[i + 1]) / 255.0
            let b = Double(pixels[i + 2]) / 255.0
            lumSum += 0.2126 * r + 0.7152 * g + 0.0722 * b
        }
        let meanLum = lumSum / Double(size * size)
        let isLight = meanLum > 0.55
        return PaperProbeResult(
            page: pageNumber,
            isLightPaper: isLight,
            meanLuminance: meanLum,
            detectedImageRects: imageRects.count,
            recommendedBlendMode: isLight ? "multiply" : "screen"
        )
    }

    static func renderThemedPagePNG(page: PDFPage, pageNumber: Int, theme: ThemeConfig, blocks: [PDFBlock], width: Int) throws -> Data {
        let disp = PDFCoordinateMapper.displayedSize(of: page)
        let targetW = max(64, width > 0 ? width : Int(disp.width))
        let scale = CGFloat(targetW) / max(1, disp.width)
        let pxW = max(1, Int(ceil(disp.width * scale)))
        let pxH = max(1, Int(ceil(disp.height * scale)))
        let cs = CGColorSpaceCreateDeviceRGB()
        guard let ctx = CGContext(
            data: nil,
            width: pxW,
            height: pxH,
            bitsPerComponent: 8,
            bytesPerRow: pxW * 4,
            space: cs,
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
        ) else {
            throw NSError(domain: "PDFDarkModeRenderer", code: 1, userInfo: [NSLocalizedDescriptionKey: "Failed to allocate themed page bitmap"])
        }
        ctx.setFillColor(CGColor(gray: 1.0, alpha: 1.0))
        ctx.fill(CGRect(x: 0, y: 0, width: pxW, height: pxH))
        ctx.scaleBy(x: scale, y: scale)
        ctx.concatenate(page.transform(for: .cropBox))
        let scanned = PDFImageRectExtractor.extractImageRects(on: page)
        let blockRects = blocks.filter { $0.page == pageNumber && $0.isImage }.map {
            PDFCoordinateMapper.normalizedToPageRect($0.bounds, on: page)
        }
        let merged = PDFImageRectExtractor.mergeRects(scanned, blockRects)
        draw(page: page, box: .cropBox, in: ctx, theme: theme, imageRects: merged) {
            if let cgPage = page.pageRef {
                ctx.drawPDFPage(cgPage)
            }
        }
        guard let cgImg = ctx.makeImage() else {
            throw NSError(domain: "PDFDarkModeRenderer", code: 2, userInfo: [NSLocalizedDescriptionKey: "Failed to snapshot themed page"])
        }
        let rep = NSBitmapImageRep(cgImage: cgImg)
        guard let png = rep.representation(using: .png, properties: [:]) else {
            throw NSError(domain: "PDFDarkModeRenderer", code: 3, userInfo: [NSLocalizedDescriptionKey: "Failed to encode PNG"])
        }
        return png
    }
}

final class ThemedPDFPage: PDFPage {
    weak var themeState: PDFThemeState?
    var pageNumber1Based: Int = 1

    override func draw(with box: PDFDisplayBox, to context: CGContext) {
        guard let state = themeState else {
            super.draw(with: box, to: context)
            return
        }
        let theme = state.theme
        if theme.mode.isEmpty || theme.mode == "light" {
            super.draw(with: box, to: context)
            return
        }
        let imageRects = state.cachedImageRects(for: self, pageNumber: pageNumber1Based)
        PDFDarkModeRenderer.draw(page: self, box: box, in: context, theme: theme, imageRects: imageRects) {
            super.draw(with: box, to: context)
        }
    }
}

final class ThemedPDFDocumentDelegate: NSObject, PDFDocumentDelegate {
    let themeState: PDFThemeState

    init(themeState: PDFThemeState) {
        self.themeState = themeState
    }

    func classForPage() -> AnyClass {
        ThemedPDFPage.self
    }
}

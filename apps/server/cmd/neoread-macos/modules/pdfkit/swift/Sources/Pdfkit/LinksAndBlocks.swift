import Foundation
import CoreGraphics
import PDFKit
#if canImport(AppKit)
import AppKit
#endif

enum PDFVectorRenderer {
    static func renderCropPNG(
        page: PDFPage,
        pageNumber: Int,
        normBounds: Rect,
        targetWidth: Int,
        theme: ThemeConfig? = nil,
        blocks: [PDFBlock] = []
    ) throws -> (Data, Double) {
        let dispSize = PDFCoordinateMapper.displayedSize(of: page)
        let cropW = max(1.0, dispSize.width * max(0.01, normBounds.width))
        let cropH = max(1.0, dispSize.height * max(0.01, normBounds.height))

        let desiredWidth = targetWidth > 0 ? Double(targetWidth) : cropW * 2.0
        let areaAt1x = cropW * cropH
        let maxScaleByPixels = sqrt(8_000_000.0 / max(1.0, areaAt1x))
        let scale = max(0.5, min(6.0, min(maxScaleByPixels, desiredWidth / cropW)))

        let pixelW = max(1, Int(ceil(cropW * scale)))
        let pixelH = max(1, Int(ceil(cropH * scale)))
        let cs = CGColorSpaceCreateDeviceRGB()
        guard let ctx = CGContext(
            data: nil,
            width: pixelW,
            height: pixelH,
            bitsPerComponent: 8,
            bytesPerRow: pixelW * 4,
            space: cs,
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
        ) else {
            throw NSError(domain: "PDFVectorRenderer", code: 1, userInfo: [NSLocalizedDescriptionKey: "Failed to create bitmap context"])
        }

        ctx.setFillColor(CGColor(gray: 1.0, alpha: 1.0))
        ctx.fill(CGRect(x: 0, y: 0, width: pixelW, height: pixelH))

        let dispOriginX = normBounds.x * dispSize.width
        let dispOriginY = (1.0 - (normBounds.y + normBounds.height)) * dispSize.height

        ctx.saveGState()
        ctx.scaleBy(x: scale, y: scale)
        ctx.translateBy(x: -dispOriginX, y: -dispOriginY)
        ctx.concatenate(page.transform(for: .cropBox))
        if let theme, theme.mode == "dark" || theme.mode == "sepia" {
            let scanned = PDFImageRectExtractor.extractImageRects(on: page)
            let blockRects = blocks.filter { $0.page == pageNumber && $0.isImage }.map {
                PDFCoordinateMapper.normalizedToPageRect($0.bounds, on: page)
            }
            let merged = PDFImageRectExtractor.mergeRects(scanned, blockRects)
            PDFDarkModeRenderer.draw(page: page, box: .cropBox, in: ctx, theme: theme, imageRects: merged) {
                page.draw(with: .cropBox, to: ctx)
            }
        } else {
            page.draw(with: .cropBox, to: ctx)
        }
        ctx.restoreGState()

        guard let cgImg = ctx.makeImage() else {
            throw NSError(domain: "PDFVectorRenderer", code: 2, userInfo: [NSLocalizedDescriptionKey: "Failed to make CGImage"])
        }
        let rep = NSBitmapImageRep(cgImage: cgImg)
        guard let png = rep.representation(using: .png, properties: [:]) else {
            throw NSError(domain: "PDFVectorRenderer", code: 3, userInfo: [NSLocalizedDescriptionKey: "Failed to encode PNG"])
        }
        return (png, Double(pixelW) / Double(max(1, pixelH)))
    }

    static func renderLocationPreview(
        doc: PDFDocument,
        loc: Location,
        width: Int,
        label: String = "",
        theme: ThemeConfig? = nil,
        blocks: [PDFBlock] = []
    ) throws -> LinkPreview {
        let clamped = max(1, min(doc.pageCount, loc.page))
        guard let page = doc.page(at: clamped - 1) else {
            throw NSError(domain: "PDFVectorRenderer", code: 4, userInfo: [NSLocalizedDescriptionKey: "Invalid preview page"])
        }
        let cropNorm: Rect
        if !loc.rects.isEmpty {
            let minX = loc.rects.map(\.x).min() ?? 0
            let minY = loc.rects.map(\.y).min() ?? 0
            let maxX = loc.rects.map { $0.x + $0.width }.max() ?? 1
            let maxY = loc.rects.map { $0.y + $0.height }.max() ?? 1
            let padX = 0.04, padY = 0.03
            let x = max(0, minX - padX)
            let y = max(0, minY - padY)
            let w = min(1 - x, max(0.35, (maxX - minX) + padX * 2))
            let h = min(1 - y, max(0.18, (maxY - minY) + padY * 2))
            cropNorm = Rect(x: x, y: y, width: w, height: h)
        } else {
            let y = max(0, min(0.75, (loc.hasXY ? loc.y : 0.0) - 0.03))
            cropNorm = Rect(x: 0.04, y: y, width: 0.92, height: min(0.28, 1.0 - y))
        }
        let (png, ratio) = try renderCropPNG(
            page: page,
            pageNumber: clamped,
            normBounds: cropNorm,
            targetWidth: width > 0 ? width : 720,
            theme: theme,
            blocks: blocks
        )
        return LinkPreview(
            active: true,
            page: clamped,
            label: label.isEmpty ? "第 \(clamped) 页预览" : label,
            location: Location(page: clamped, x: loc.x, y: loc.y, hasXY: loc.hasXY, quote: loc.quote, rects: loc.rects),
            anchor: SelectionAnchor(x: 0, top: 0, bottom: 0, first: 0),
            imagePNG: png,
            ratio: ratio
        )
    }
}

enum PDFSentenceAligner {
    private static func normalizeWithOffsets(_ text: String) -> (String, [Int]) {
        var chars: [Character] = []
        var offsets: [Int] = []
        let ns = text as NSString
        var i = 0
        while i < ns.length {
            let r = ns.rangeOfComposedCharacterSequence(at: i)
            let s = ns.substring(with: r)
            if s != "\u{00AD}" && !s.unicodeScalars.allSatisfy({ CharacterSet.whitespacesAndNewlines.contains($0) }) {
                for ch in s.lowercased() {
                    chars.append(ch)
                    offsets.append(r.location)
                }
            }
            i = r.location + r.length
        }
        return (String(chars), offsets)
    }

    static func locateSentenceRects(on page: PDFPage, block: PDFBlock?, sentence: String) -> [Rect] {
        guard let pageStr = page.string, !pageStr.isEmpty else { return [] }
        let (normPage, offsets) = normalizeWithOffsets(pageStr)
        let (normNeedle, _) = normalizeWithOffsets(sentence)
        guard !normNeedle.isEmpty else { return [] }

        var searchStart = normPage.startIndex
        var candidates: [[Rect]] = []
        while let range = normPage.range(of: normNeedle, range: searchStart..<normPage.endIndex) {
            let startIdx = normPage.distance(from: normPage.startIndex, to: range.lowerBound)
            let endIdx = normPage.distance(from: normPage.startIndex, to: range.upperBound)
            if startIdx < offsets.count && endIdx - 1 < offsets.count {
                let utf16Start = offsets[startIdx]
                let utf16End = min((pageStr as NSString).length, offsets[endIdx - 1] + 1)
                let nsRange = NSRange(location: utf16Start, length: max(1, utf16End - utf16Start))
                if let sel = page.selection(for: nsRange) {
                    let parts = sel.selectionsByLine()
                    let rects = (parts.isEmpty ? [sel] : parts).compactMap { part -> Rect? in
                        let r = part.bounds(for: page)
                        guard r.width > 0.5, r.height > 0.5 else { return nil }
                        return PDFCoordinateMapper.pageRectToNormalized(r, on: page)
                    }
                    if !rects.isEmpty { candidates.append(rects) }
                }
            }
            searchStart = range.upperBound
        }

        if candidates.isEmpty { return [] }
        guard let block else { return candidates[0] }
        return candidates.max { a, b in
            overlapScore(rects: a, with: block.bounds) < overlapScore(rects: b, with: block.bounds)
        } ?? candidates[0]
    }

    static func matchSentences(on page: PDFPage, location: Location, block: PDFBlock?, sentences: [String]) -> [Int] {
        guard !location.rects.isEmpty else { return [] }
        var matched: [Int] = []
        for (idx, sent) in sentences.enumerated() {
            let sRects = locateSentenceRects(on: page, block: block, sentence: sent)
            if sRects.isEmpty { continue }
            var overlapArea = 0.0
            for lr in location.rects {
                for sr in sRects {
                    overlapArea += rectIntersectionArea(lr, sr)
                }
            }
            if overlapArea > 1e-6 { matched.append(idx) }
        }
        return matched
    }

    private static func overlapScore(rects: [Rect], with box: Rect) -> Double {
        rects.reduce(0.0) { $0 + rectIntersectionArea($1, box) }
    }

    static func rectIntersectionArea(_ a: Rect, _ b: Rect) -> Double {
        let x1 = max(a.x, b.x)
        let y1 = max(a.y, b.y)
        let x2 = min(a.x + a.width, b.x + b.width)
        let y2 = min(a.y + a.height, b.y + b.height)
        return max(0, x2 - x1) * max(0, y2 - y1)
    }
}

enum PDFCitationAndFigureResolver {
    static func findFigureLinks(on page: PDFPage, pageNum: Int, blocks: [PDFBlock]) -> [FigureLinkHit] {
        guard let text = page.string, !text.isEmpty else { return [] }
        let pattern = #"\b(?:Fig(?:ure)?\.?|Table)\s*(\d+)\b"#
        guard let regex = try? NSRegularExpression(pattern: pattern, options: [.caseInsensitive]) else { return [] }

        let ns = text as NSString
        let matches = regex.matches(in: text, range: NSRange(location: 0, length: ns.length))
        var hits: [FigureLinkHit] = []

        for m in matches {
            let fullLabel = ns.substring(with: m.range)
            let number = m.numberOfRanges > 1 ? ns.substring(with: m.range(at: 1)) : ""
            let isTable = fullLabel.lowercased().hasPrefix("table")
            guard let target = findTargetFigureBlock(isTable: isTable, number: number, in: blocks) else { continue }
            guard let sel = page.selection(for: m.range) else { continue }
            let bounds = sel.bounds(for: page)
            guard bounds.width > 0.5, bounds.height > 0.5 else { continue }
            let normRect = PDFCoordinateMapper.pageRectToNormalized(bounds, on: page)
            if target.page == pageNum && PDFSentenceAligner.rectIntersectionArea(normRect, target.bounds) > 0 { continue }
            hits.append(FigureLinkHit(label: fullLabel, targetBlockID: target.id, targetPage: target.page, page: pageNum, rect: normRect))
        }
        return hits
    }

    private static func findTargetFigureBlock(isTable: Bool, number: String, in blocks: [PDFBlock]) -> PDFBlock? {
        let prefixes = isTable
            ? ["table \(number)", "table. \(number)"]
            : ["fig. \(number)", "fig \(number)", "figure \(number)"]
        let expectedLabel = isTable ? "table" : "figure"
        return blocks.first { b in
            let combined = "\(b.caption) \(b.text)".lowercased()
            let matchesPrefix = prefixes.contains { combined.contains($0) }
            return matchesPrefix && (b.label.lowercased() == expectedLabel || b.isImage)
        } ?? blocks.first { b in
            let combined = "\(b.caption) \(b.text)".lowercased()
            return prefixes.contains { combined.contains($0) }
        }
    }

    static func resolveCitation(
        in doc: PDFDocument,
        blocks: [PDFBlock],
        blockID: String,
        label: String
    ) -> Location? {
        let cleaned = label.trimmingCharacters(in: CharacterSet(charactersIn: "[]() \t\n"))
        guard !cleaned.isEmpty else { return nil }

        if let srcBlock = blocks.first(where: { $0.id == blockID }),
           srcBlock.page >= 1, srcBlock.page <= doc.pageCount,
           let page = doc.page(at: srcBlock.page - 1) {
            let blockPageRect = PDFCoordinateMapper.normalizedToPageRect(srcBlock.bounds, on: page)
            for ann in page.annotations where ann.type == "Link" {
                guard ann.bounds.intersects(blockPageRect) else { continue }
                let dest = (ann.action as? PDFActionGoTo)?.destination ?? ann.destination
                if let dest, let destPage = dest.page {
                    let destPageNum = doc.index(for: destPage) + 1
                    if destPageNum >= srcBlock.page {
                        let loc = PDFOutlineReader.locationFromDestination(dest, in: doc)
                        if let text = destPage.string, text.contains("[\(cleaned)]") { return loc }
                    }
                }
            }
        }

        let token = "[\(cleaned)]"
        if let refBlock = blocks.first(where: { $0.text.trimmingCharacters(in: .whitespacesAndNewlines).hasPrefix(token) }) {
            return Location(page: refBlock.page, x: refBlock.bounds.x, y: refBlock.bounds.y, hasXY: true, quote: refBlock.text, rects: [refBlock.bounds])
        }

        for idx in stride(from: doc.pageCount - 1, through: 0, by: -1) {
            guard let page = doc.page(at: idx), let text = page.string else { continue }
            let ns = text as NSString
            let r = ns.range(of: token)
            if r.location != NSNotFound, let sel = page.selection(for: r) {
                let norm = PDFCoordinateMapper.pageRectToNormalized(sel.bounds(for: page), on: page)
                return Location(page: idx + 1, x: norm.x, y: norm.y, hasXY: true, quote: token, rects: [norm])
            }
        }
        return nil
    }
}

enum PDFBlockHitTester {
    static func hitBlock(blocks: [PDFBlock], page: Int, nx: Double, ny: Double) -> PDFBlock? {
        blocks
            .filter { b in
                b.page == page &&
                nx >= b.bounds.x && nx <= b.bounds.x + b.bounds.width &&
                ny >= b.bounds.y && ny <= b.bounds.y + b.bounds.height
            }
            .min { ($0.bounds.width * $0.bounds.height) < ($1.bounds.width * $1.bounds.height) }
    }

    static func referenceBlock(blocks: [PDFBlock], location: Location, text: String) -> PDFBlock? {
        let onPage = blocks.filter { $0.page == location.page }
        if !location.rects.isEmpty {
            if let best = onPage.max(by: { a, b in
                let sa = location.rects.reduce(0.0) { $0 + PDFSentenceAligner.rectIntersectionArea($1, a.bounds) }
                let sb = location.rects.reduce(0.0) { $0 + PDFSentenceAligner.rectIntersectionArea($1, b.bounds) }
                return sa < sb
            }) {
                let score = location.rects.reduce(0.0) { $0 + PDFSentenceAligner.rectIntersectionArea($1, best.bounds) }
                if score > 0 { return best }
            }
        }
        if location.hasXY, let hit = hitBlock(blocks: onPage, page: location.page, nx: location.x, ny: location.y) {
            return hit
        }
        let needle = (text.isEmpty ? location.quote : text).trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if !needle.isEmpty {
            let prefix = String(needle.prefix(40))
            if let match = onPage.first(where: { $0.text.lowercased().contains(prefix) }) { return match }
        }
        return onPage.first
    }
}

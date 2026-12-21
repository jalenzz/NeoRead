import Foundation
import CoreGraphics
import PDFKit
#if canImport(AppKit)
import AppKit
#endif

enum SentenceExpander {
    private static let abbreviations: Set<String> = [
        "fig.", "tab.", "eq.", "sec.", "ch.", "al.", "e.g.", "i.e.", "vs.", "dr.", "mr.", "mrs.", "ms.", "prof.", "no.", "vol.",
    ]

    static func expand(range: NSRange, in text: String) -> NSRange {
        let ns = text as NSString
        guard ns.length > 0, range.location != NSNotFound else { return range }
        let clampedStart = max(0, min(ns.length - 1, range.location))
        let clampedEnd = max(clampedStart, min(ns.length, range.location + range.length))

        var start = clampedStart
        while start > 0 {
            let prevChar = ns.character(at: start - 1)
            if isBoundary(prevChar, at: start - 1, in: ns) { break }
            start -= 1
        }
        while start < clampedEnd && isWhitespace(ns.character(at: start)) { start += 1 }

        var end = clampedEnd
        while end < ns.length {
            let ch = ns.character(at: end)
            end += 1
            if isBoundary(ch, at: end - 1, in: ns) {
                while end < ns.length && isClosingQuote(ns.character(at: end)) { end += 1 }
                break
            }
        }
        while end > start && isWhitespace(ns.character(at: end - 1)) { end -= 1 }
        return NSRange(location: start, length: max(0, end - start))
    }

    private static func isWhitespace(_ u: unichar) -> Bool {
        u == 0x20 || u == 0x09 || u == 0x0A || u == 0x0D || u == 0xA0
    }

    private static func isClosingQuote(_ u: unichar) -> Bool {
        u == 0x22 || u == 0x27 || u == 0x29 || u == 0x5D || u == 0x201D || u == 0x2019 || u == 0xFF09 || u == 0x3011
    }

    private static func isBoundary(_ ch: unichar, at index: Int, in ns: NSString) -> Bool {
        if ch == 0x3002 || ch == 0xFF01 || ch == 0xFF1F { return true }
        if ch == 0x0A {
            if index + 1 < ns.length && ns.character(at: index + 1) == 0x0A { return true }
            if index > 0 && ns.character(at: index - 1) == 0x0A { return true }
            return false
        }
        if ch == 0x21 || ch == 0x3F { return true }
        if ch == 0x2E {
            if index > 0 && index + 1 < ns.length {
                let prev = ns.character(at: index - 1)
                let next = ns.character(at: index + 1)
                if (prev >= 0x30 && prev <= 0x39) && (next >= 0x30 && next <= 0x39) { return false }
            }
            if index + 1 < ns.length {
                let next = ns.character(at: index + 1)
                if !isWhitespace(next) && !isClosingQuote(next) { return false }
            }
            let lookbackStart = max(0, index - 6)
            let token = ns.substring(with: NSRange(location: lookbackStart, length: index - lookbackStart + 1)).lowercased()
            for abbr in abbreviations where token.hasSuffix(abbr) { return false }
            return true
        }
        return false
    }
}

enum SelectionExtractor {
    static func empty() -> Selection {
        Selection(
            active: false,
            text: "",
            contextBefore: "",
            contextAfter: "",
            location: Location(page: 1, x: 0, y: 0, hasXY: false, quote: "", rects: []),
            anchor: SelectionAnchor(x: 0, top: 0, bottom: 0, first: 0),
            fromOCR: false
        )
    }

    static func extract(from pdfSel: PDFSelection, in doc: PDFDocument, anchor: SelectionAnchor = SelectionAnchor(x: 0, top: 0, bottom: 0, first: 0)) -> Selection {
        let rawText = (pdfSel.string ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        guard !rawText.isEmpty, let page = pdfSel.pages.first else { return empty() }
        let pageNum = doc.index(for: page) + 1
        let lineSels = pdfSel.selectionsByLine()
        let parts = lineSels.isEmpty ? [pdfSel] : lineSels
        let rects: [Rect] = parts.compactMap { part in
            guard part.pages.contains(page) else { return nil }
            let r = part.bounds(for: page)
            guard r.width > 0.5, r.height > 0.5 else { return nil }
            return PDFCoordinateMapper.pageRectToNormalized(r, on: page)
        }
        guard !rects.isEmpty else { return empty() }

        let (before, after) = surroundingContext(for: rawText, on: page)
        let minX = rects.map(\.x).min() ?? 0
        let minY = rects.map(\.y).min() ?? 0

        return Selection(
            active: true,
            text: rawText,
            contextBefore: before,
            contextAfter: after,
            location: Location(page: pageNum, x: minX, y: minY, hasXY: true, quote: rawText, rects: rects),
            anchor: anchor,
            fromOCR: false
        )
    }

    static func expandSentence(for word: String, on page: PDFPage, in doc: PDFDocument) -> Selection {
        guard let full = page.string, !full.isEmpty else { return empty() }
        let ns = full as NSString
        let hit = ns.range(of: word, options: [.caseInsensitive])
        guard hit.location != NSNotFound else { return empty() }
        let expanded = SentenceExpander.expand(range: hit, in: full)
        guard let sel = page.selection(for: expanded) else { return empty() }
        return extract(from: sel, in: doc)
    }

    /// Computes a viewport anchor in window top-left CSS coordinates so WebView
    /// selection toolbars/popovers line up accurately beside the native PDFView selection.
    @MainActor static func windowViewportAnchor(for rects: [Rect], on page: PDFPage, in pdfView: PDFView, window: NSWindow?) -> SelectionAnchor {
        guard !rects.isEmpty, let contentView = window?.contentView else {
            return SelectionAnchor(x: 0, top: 0, bottom: 0, first: 0)
        }
        var minTop = Double.greatestFiniteMagnitude
        var maxBottom = 0.0
        var sumMidX = 0.0
        var firstTop = Double.greatestFiniteMagnitude
        let winHeight = Double(contentView.bounds.height)

        for r in rects {
            let pageRect = PDFCoordinateMapper.normalizedToPageRect(r, on: page)
            let viewRect = pdfView.convert(pageRect, from: page)
            let winRect = contentView.convert(viewRect, from: pdfView)
            let top = winHeight - Double(winRect.maxY)
            let bottom = winHeight - Double(winRect.minY)
            minTop = min(minTop, top)
            maxBottom = max(maxBottom, bottom)
            firstTop = min(firstTop, top)
            sumMidX += Double(winRect.midX)
        }
        return SelectionAnchor(
            x: sumMidX / Double(rects.count),
            top: minTop.isFinite ? minTop : 0,
            bottom: maxBottom,
            first: firstTop.isFinite ? firstTop : 0
        )
    }

    private static func surroundingContext(for text: String, on page: PDFPage) -> (String, String) {
        guard let full = page.string, !full.isEmpty else { return ("", "") }
        let ns = full as NSString
        var range = ns.range(of: text)
        if range.location == NSNotFound {
            range = ns.range(of: text, options: [.caseInsensitive])
        }
        guard range.location != NSNotFound else { return ("", "") }
        let beforeStart = max(0, range.location - 120)
        let before = ns.substring(with: NSRange(location: beforeStart, length: range.location - beforeStart))
            .replacingOccurrences(of: "\n", with: " ")
            .trimmingCharacters(in: .whitespaces)
        let afterStart = min(ns.length, range.location + range.length)
        let afterLen = min(120, ns.length - afterStart)
        let after = ns.substring(with: NSRange(location: afterStart, length: afterLen))
            .replacingOccurrences(of: "\n", with: " ")
            .trimmingCharacters(in: .whitespaces)
        return (before, after)
    }
}

enum OCRSelectionEngine {
    static func search(query: String, in blocks: [PDFBlock]) -> [SearchResult] {
        let trimmed = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return [] }
        let needle = trimmed.lowercased()

        var results: [SearchResult] = []
        for block in blocks where block.ocr {
            if !block.ocrLines.isEmpty {
                for (idx, line) in block.ocrLines.enumerated() {
                    let lower = line.text.lowercased()
                    if let range = lower.range(of: needle) {
                        let startFrac = weightedFraction(of: lower.distance(from: lower.startIndex, to: range.lowerBound), in: Array(line.text))
                        let endFrac = weightedFraction(of: lower.distance(from: lower.startIndex, to: range.upperBound), in: Array(line.text))
                        let hitRect = Rect(
                            x: line.bounds.x + line.bounds.width * startFrac,
                            y: line.bounds.y,
                            width: max(0.01, line.bounds.width * max(0.01, endFrac - startFrac)),
                            height: line.bounds.height
                        )
                        results.append(SearchResult(
                            id: "ocr-\(block.id)-\(idx)",
                            excerpt: line.text,
                            location: Location(page: block.page, x: hitRect.x, y: hitRect.y, hasXY: true, quote: trimmed, rects: [hitRect]),
                            blockID: block.id,
                            fromOCR: true
                        ))
                    }
                }
            } else if block.text.lowercased().contains(needle) {
                results.append(SearchResult(
                    id: "ocr-\(block.id)",
                    excerpt: String(block.text.prefix(120)),
                    location: Location(page: block.page, x: block.bounds.x, y: block.bounds.y, hasXY: true, quote: trimmed, rects: [block.bounds]),
                    blockID: block.id,
                    fromOCR: true
                ))
            }
        }
        return results
    }

    /// Selects OCR lines intersected by a normalized drag gesture (start -> end) on `page`,
    /// using CJK-aware advance weights and Latin word/punctuation boundary snapping to minimize
    /// mid-word truncation on scanned documents.
    static func selectRegion(
        page: Int,
        startX: Double,
        startY: Double,
        endX: Double,
        endY: Double,
        blocks: [PDFBlock]
    ) -> Selection {
        let lines = blocks
            .filter { $0.page == page && $0.ocr }
            .flatMap(\.ocrLines)
            .sorted { a, b in
                if abs(a.bounds.y - b.bounds.y) > 0.008 { return a.bounds.y < b.bounds.y }
                return a.bounds.x < b.bounds.x
            }
        guard !lines.isEmpty else { return SelectionExtractor.empty() }

        var p1 = (x: startX, y: startY)
        var p2 = (x: endX, y: endY)
        if p2.y < p1.y - 0.008 || (abs(p2.y - p1.y) <= 0.008 && p2.x < p1.x) {
            swap(&p1, &p2)
        }

        let dragMinY = min(p1.y, p2.y)
        let dragMaxY = max(p1.y, p2.y)

        var selectedTexts: [String] = []
        var selectedRects: [Rect] = []
        var firstIdx: Int?
        var lastIdx: Int?

        for (idx, line) in lines.enumerated() {
            let b = line.bounds
            let lineTop = b.y
            let lineBottom = b.y + b.height
            guard lineBottom >= dragMinY && lineTop <= dragMaxY else { continue }
            guard !line.text.isEmpty, b.width > 0 else { continue }

            let isSingleLine = abs(p2.y - p1.y) <= max(b.height, 0.015)
            let xStart: Double
            let xEnd: Double
            if isSingleLine {
                xStart = max(b.x, min(p1.x, p2.x))
                xEnd = min(b.x + b.width, max(p1.x, p2.x))
            } else {
                let startsHere = p1.y >= lineTop && p1.y <= lineBottom
                let endsHere = p2.y >= lineTop && p2.y <= lineBottom
                xStart = startsHere ? max(b.x, p1.x) : b.x
                xEnd = endsHere ? min(b.x + b.width, p2.x) : (b.x + b.width)
            }
            guard xEnd > xStart + 0.002 else { continue }

            let chars = Array(line.text)
            let rawStartFrac = max(0, min(1, (xStart - b.x) / b.width))
            let rawEndFrac = max(0, min(1, (xEnd - b.x) / b.width))

            var startChar = charIndex(forWeightedFraction: rawStartFrac, in: chars, roundUp: false)
            var endChar = max(startChar + 1, charIndex(forWeightedFraction: rawEndFrac, in: chars, roundUp: true))

            // Word & punctuation boundary snapping for Latin/alphanumeric words so
            // slight pointer offset snaps cleanly to full words (e.g. "Optical" instead of "ptical"),
            // while keeping single-character precision for CJK ideographs.
            startChar = snapStartToWordBoundary(startChar, in: chars)
            endChar = snapEndToWordBoundary(endChar, minIndex: startChar + 1, in: chars)

            // Trim leading/trailing whitespace & stray punctuation around the snapped selection
            while startChar < endChar && chars[startChar].isWhitespace { startChar += 1 }
            while endChar > startChar && chars[endChar - 1].isWhitespace { endChar -= 1 }
            guard endChar > startChar else { continue }

            let slice = String(chars[startChar..<endChar])
            guard !slice.isEmpty else { continue }

            let snappedStartFrac = weightedFraction(of: startChar, in: chars)
            let snappedEndFrac = weightedFraction(of: endChar, in: chars)

            selectedTexts.append(slice)
            selectedRects.append(Rect(
                x: b.x + snappedStartFrac * b.width,
                y: b.y,
                width: max(0.004, (snappedEndFrac - snappedStartFrac) * b.width),
                height: b.height
            ))
            if firstIdx == nil { firstIdx = idx }
            lastIdx = idx
        }

        guard !selectedTexts.isEmpty, !selectedRects.isEmpty else {
            return SelectionExtractor.empty()
        }
        let quote = selectedTexts.joined(separator: " ")
        let before = (firstIdx ?? 0) > 0 ? lines[(firstIdx ?? 1) - 1].text : ""
        let after = (lastIdx ?? lines.count) + 1 < lines.count ? lines[(lastIdx ?? 0) + 1].text : ""
        let minX = selectedRects.map(\.x).min() ?? 0
        let minY = selectedRects.map(\.y).min() ?? 0

        return Selection(
            active: true,
            text: quote,
            contextBefore: before,
            contextAfter: after,
            location: Location(page: page, x: minX, y: minY, hasXY: true, quote: quote, rects: selectedRects),
            anchor: SelectionAnchor(x: 0, top: 0, bottom: 0, first: 0),
            fromOCR: true
        )
    }

    /// Relative horizontal advance weights: CJK full-width glyphs count ~1.85x, narrow ASCII (`i, l, t, .`) ~0.65x.
    private static func charWeight(_ ch: Character) -> Double {
        guard let scalar = ch.unicodeScalars.first else { return 1.0 }
        let v = scalar.value
        if (v >= 0x4E00 && v <= 0x9FFF) || (v >= 0x3000 && v <= 0x303F) || (v >= 0xFF00 && v <= 0xFFEF) {
            return 1.85
        }
        if ch == " " { return 0.55 }
        if "ilI1.,:;'|!()[]".contains(ch) { return 0.62 }
        if "mwMW".contains(ch) { return 1.35 }
        return 1.0
    }

    private static func weightedFraction(of index: Int, in chars: [Character]) -> Double {
        guard !chars.isEmpty else { return 0 }
        let total = chars.reduce(0.0) { $0 + charWeight($1) }
        guard total > 0 else { return 0 }
        let clamped = max(0, min(chars.count, index))
        let prefix = chars.prefix(clamped).reduce(0.0) { $0 + charWeight($1) }
        return prefix / total
    }

    private static func charIndex(forWeightedFraction frac: Double, in chars: [Character], roundUp: Bool) -> Int {
        guard !chars.isEmpty else { return 0 }
        let total = chars.reduce(0.0) { $0 + charWeight($1) }
        let target = max(0, min(1, frac)) * total
        var acc = 0.0
        for (i, ch) in chars.enumerated() {
            let w = charWeight(ch)
            if acc + w >= target {
                if roundUp {
                    return (target - acc) > w * 0.2 ? i + 1 : i
                }
                return (target - acc) > w * 0.75 ? min(chars.count - 1, i + 1) : i
            }
            acc += w
        }
        return chars.count
    }

    private static func isLatinWordChar(_ ch: Character) -> Bool {
        guard let scalar = ch.unicodeScalars.first else { return false }
        let v = scalar.value
        return (v >= 0x30 && v <= 0x39) || (v >= 0x41 && v <= 0x5A) || (v >= 0x61 && v <= 0x7A) || ch == "-" || ch == "_"
    }

    private static func snapStartToWordBoundary(_ idx: Int, in chars: [Character]) -> Int {
        guard idx > 0 && idx < chars.count && isLatinWordChar(chars[idx]) && isLatinWordChar(chars[idx - 1]) else {
            return idx
        }
        // Look backward and forward to the nearest Latin word boundary within 5 chars.
        var back = idx
        while back > 0 && isLatinWordChar(chars[back - 1]) { back -= 1 }
        var fwd = idx
        while fwd < chars.count && isLatinWordChar(chars[fwd]) { fwd += 1 }
        let distBack = idx - back
        let distFwd = fwd - idx
        if distBack <= 5 && distBack <= distFwd + 1 {
            return back
        }
        if distFwd <= 3 {
            return fwd
        }
        return idx
    }

    private static func snapEndToWordBoundary(_ idx: Int, minIndex: Int, in chars: [Character]) -> Int {
        guard idx > minIndex && idx < chars.count && isLatinWordChar(chars[idx - 1]) && isLatinWordChar(chars[idx]) else {
            return idx
        }
        var fwd = idx
        while fwd < chars.count && isLatinWordChar(chars[fwd]) { fwd += 1 }
        var back = idx
        while back > minIndex && isLatinWordChar(chars[back - 1]) { back -= 1 }
        let distFwd = fwd - idx
        let distBack = idx - back
        if distFwd <= 5 && distFwd <= distBack + 1 {
            return fwd
        }
        if distBack <= 3 && back >= minIndex {
            return back
        }
        return idx
    }
}

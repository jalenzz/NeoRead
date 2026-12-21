import Foundation
import CoreGraphics
import PDFKit

enum PDFOutlineReader {
    static let maxDepth = 64
    static let maxItems = 10000

    static func readTOC(from doc: PDFDocument) -> [TOCItem] {
        guard let root = doc.outlineRoot, root.numberOfChildren > 0 else {
            return (0..<doc.pageCount).map { idx in
                TOCItem(
                    id: "page-\(idx + 1)",
                    parentID: "",
                    depth: 0,
                    label: "第 \(idx + 1) 页",
                    location: Location(page: idx + 1, x: 0, y: 0, hasXY: false, quote: "")
                )
            }
        }

        var items: [TOCItem] = []
        var total = 0

        func walk(_ node: PDFOutline, parentID: String, prefix: String, depth: Int) {
            if depth > maxDepth || total >= maxItems { return }
            for i in 0..<node.numberOfChildren {
                if total >= maxItems { return }
                guard let child = node.child(at: i) else { continue }
                total += 1
                let id = prefix.isEmpty ? "toc-\(i)" : "\(prefix)-\(i)"
                let loc = resolveDestination(child, in: doc)
                let label = (child.label?.trimmingCharacters(in: .whitespacesAndNewlines)).flatMap { $0.isEmpty ? nil : $0 } ?? "第 \(loc.page) 页"
                items.append(TOCItem(
                    id: id,
                    parentID: parentID,
                    depth: depth,
                    label: label,
                    location: loc
                ))
                walk(child, parentID: id, prefix: id, depth: depth + 1)
            }
        }

        walk(root, parentID: "", prefix: "", depth: 0)
        return items
    }

    static func resolveDestination(_ outline: PDFOutline, in doc: PDFDocument) -> Location {
        let dest: PDFDestination?
        if let d = outline.destination {
            dest = d
        } else if let goto = outline.action as? PDFActionGoTo {
            dest = goto.destination
        } else {
            dest = nil
        }
        return locationFromDestination(dest, in: doc)
    }

    static func locationFromDestination(_ dest: PDFDestination?, in doc: PDFDocument) -> Location {
        guard let dest, let page = dest.page else {
            return Location(page: 1, x: 0, y: 0, hasXY: false, quote: "")
        }
        let pageNum = doc.index(for: page) + 1
        let pt = dest.point
        let unspecified: CGFloat = 1e20
        let crop = page.bounds(for: .cropBox)
        let validX = pt.x.isFinite && abs(pt.x) < unspecified
        let validY = pt.y.isFinite && abs(pt.y) < unspecified
        if !validX && !validY {
            return Location(page: pageNum, x: 0, y: 0, hasXY: false, quote: "")
        }
        let resolvedPt = CGPoint(
            x: validX ? pt.x : crop.minX,
            y: validY ? pt.y : crop.maxY
        )
        let norm = PDFCoordinateMapper.pagePointToNormalized(resolvedPt, on: page)
        return Location(page: pageNum, x: norm.x, y: norm.y, hasXY: true, quote: "")
    }
}

enum PDFSearcher {
    static let maxResults = 100

    static func search(in doc: PDFDocument, query: String) -> [SearchResult] {
        let trimmed = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return [] }

        let selections = doc.findString(trimmed, withOptions: [.caseInsensitive])
        var results: [SearchResult] = []
        results.reserveCapacity(min(selections.count, maxResults))

        for (idx, sel) in selections.prefix(maxResults).enumerated() {
            guard let page = sel.pages.first else { continue }
            let pageNum = doc.index(for: page) + 1
            let lineSels = sel.selectionsByLine()
            let rects: [Rect] = (lineSels.isEmpty ? [sel] : lineSels).compactMap { part in
                let r = part.bounds(for: page)
                guard r.width > 0, r.height > 0 else { return nil }
                return PDFCoordinateMapper.pageRectToNormalized(r, on: page)
            }
            let excerpt = buildExcerpt(for: sel, on: page, fallback: trimmed)
            let x = rects.map(\.x).min() ?? 0
            let y = rects.map(\.y).min() ?? 0
            results.append(SearchResult(
                id: "hit-\(pageNum)-\(idx)",
                excerpt: excerpt,
                location: Location(
                    page: pageNum,
                    x: x,
                    y: y,
                    hasXY: !rects.isEmpty,
                    quote: sel.string ?? trimmed,
                    rects: rects
                ),
                blockID: "",
                fromOCR: false
            ))
        }
        return results
    }

    static func findQuoteRects(on page: PDFPage, quote: String) -> [Rect] {
        let trimmed = quote.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, let pageStr = page.string, !pageStr.isEmpty else { return [] }
        let ns = pageStr as NSString
        var range = ns.range(of: trimmed, options: [.caseInsensitive])
        if range.location == NSNotFound {
            let compactNeedle = trimmed.split(whereSeparator: \.isWhitespace).joined(separator: " ")
            range = ns.range(of: compactNeedle, options: [.caseInsensitive])
        }
        guard range.location != NSNotFound,
              let sel = page.selection(for: range) else { return [] }
        let lines = sel.selectionsByLine()
        return (lines.isEmpty ? [sel] : lines).compactMap { part in
            let r = part.bounds(for: page)
            guard r.width > 0, r.height > 0 else { return nil }
            return PDFCoordinateMapper.pageRectToNormalized(r, on: page)
        }
    }

    private static func buildExcerpt(for selection: PDFSelection, on page: PDFPage, fallback: String) -> String {
        guard let full = page.string, !full.isEmpty else { return fallback }
        let matchText = selection.string ?? fallback
        let ns = full as NSString
        let range = ns.range(of: matchText, options: [.caseInsensitive])
        if range.location == NSNotFound { return matchText }
        let start = max(0, range.location - 36)
        let end = min(ns.length, range.location + range.length + 44)
        let snippet = ns.substring(with: NSRange(location: start, length: end - start))
            .replacingOccurrences(of: "\n", with: " ")
            .replacingOccurrences(of: "\r", with: " ")
        let prefix = start > 0 ? "…" : ""
        let suffix = end < ns.length ? "…" : ""
        return "\(prefix)\(snippet)\(suffix)"
    }
}

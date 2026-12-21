import Foundation
import CoreGraphics
import PDFKit
#if canImport(AppKit)
import AppKit
#endif

/// Exports NeoRead annotations and TOC outline into a standard PDF copy,
/// leaving the source PDF completely untouched.
enum PDFAnnotationExporter {
    static func export(
        srcPath: String,
        outputPath: String,
        annotations: [Annotation],
        toc: [TOCItem],
        includeOutline: Bool
    ) throws -> ExportResult {
        let srcURL = URL(fileURLWithPath: srcPath)
        let outURL = URL(fileURLWithPath: outputPath)
        guard let doc = PDFDocument(url: srcURL) else {
            throw NSError(domain: "PDFAnnotationExporter", code: 1, userInfo: [NSLocalizedDescriptionKey: "Failed to open source PDF \(srcPath)"])
        }

        var exported = 0
        var skipped = 0

        for ann in annotations {
            if ann.kind == "bookmark" { continue }
            guard ann.location.page >= 1, ann.location.page <= doc.pageCount,
                  let page = doc.page(at: ann.location.page - 1) else {
                skipped += 1
                continue
            }
            var normRects = ann.location.rects
            if normRects.isEmpty && !ann.quote.isEmpty {
                normRects = PDFSearcher.findQuoteRects(on: page, quote: ann.quote)
            }
            guard !normRects.isEmpty else {
                skipped += 1
                continue
            }

            let pageRects = normRects.map { PDFCoordinateMapper.normalizedToPageRect($0, on: page) }
            guard var union = pageRects.first else {
                skipped += 1
                continue
            }
            for r in pageRects.dropFirst() {
                union = union.union(r)
            }
            guard union.width > 0.5, union.height > 0.5 else {
                skipped += 1
                continue
            }

            let subtype: PDFAnnotationSubtype = (ann.kind == "underline") ? .underline : .highlight
            let pdfAnn = PDFAnnotation(bounds: union, forType: subtype, withProperties: nil)
            pdfAnn.color = AnnotationColor.nsColor(hex: ann.color, fallback: .systemYellow)

            // PDFKit requires quadrilateralPoints relative to `annotation.bounds` (4 NSValues per quad: TL, TR, BL, BR).
            var quads: [NSValue] = []
            for r in pageRects {
                let rel = CGRect(
                    x: r.minX - union.minX,
                    y: r.minY - union.minY,
                    width: r.width,
                    height: r.height
                )
                quads.append(NSValue(point: NSPoint(x: rel.minX, y: rel.maxY)))
                quads.append(NSValue(point: NSPoint(x: rel.maxX, y: rel.maxY)))
                quads.append(NSValue(point: NSPoint(x: rel.minX, y: rel.minY)))
                quads.append(NSValue(point: NSPoint(x: rel.maxX, y: rel.minY)))
            }
            pdfAnn.quadrilateralPoints = quads

            let noteTrimmed = ann.note.trimmingCharacters(in: .whitespacesAndNewlines)
            if ann.kind == "question" && !noteTrimmed.isEmpty {
                pdfAnn.contents = "问题：\(noteTrimmed)"
            } else if !noteTrimmed.isEmpty {
                pdfAnn.contents = noteTrimmed
            }
            page.addAnnotation(pdfAnn)
            exported += 1
        }

        guard let data = doc.dataRepresentation() else {
            throw NSError(domain: "PDFAnnotationExporter", code: 2, userInfo: [NSLocalizedDescriptionKey: "PDFDocument.dataRepresentation() returned nil"])
        }
        try data.write(to: outURL, options: .atomic)

        var exportedOutlines = 0
        if includeOutline && !toc.isEmpty {
            let entries = buildOutlineEntries(from: toc, doc: doc)
            if !entries.isEmpty {
                do {
                    try PDFOutlineWriter.writeOutline(entries, to: outURL)
                    exportedOutlines = toc.count
                } catch {
                    exportedOutlines = 0
                }
            }
        }

        let finalSize = (try? Data(contentsOf: outURL).count) ?? data.count
        return ExportResult(
            exportedAnnotations: exported,
            skippedAnnotations: skipped,
            exportedOutlines: exportedOutlines,
            outputBytes: finalSize
        )
    }

    static func verifyExportedPDF(path: String) throws -> ExportVerification {
        let url = URL(fileURLWithPath: path)
        guard let doc = PDFDocument(url: url) else {
            throw NSError(domain: "PDFAnnotationExporter", code: 3, userInfo: [NSLocalizedDescriptionKey: "Failed to reopen exported PDF"])
        }
        var subtypes: [String] = []
        var comments: [String] = []
        for i in 0..<doc.pageCount {
            guard let page = doc.page(at: i) else { continue }
            for ann in page.annotations {
                let st = ann.type ?? ""
                if st == "Highlight" || st == "Underline" || st == "Text" {
                    subtypes.append(st)
                    if let c = ann.contents, !c.isEmpty {
                        comments.append(c)
                    }
                }
            }
        }
        let toc = PDFOutlineReader.readTOC(from: doc)
        let hasRealOutline = (doc.outlineRoot?.numberOfChildren ?? 0) > 0
        return ExportVerification(
            annotationCount: subtypes.count,
            annotationSubtypes: subtypes,
            annotationComments: comments,
            outlineCount: hasRealOutline ? toc.count : 0,
            outlineLabels: hasRealOutline ? toc.map(\.label) : []
        )
    }

    private static func buildOutlineEntries(from items: [TOCItem], doc: PDFDocument) -> [PDFOutlineWriter.Entry] {
        var childrenMap: [String: [TOCItem]] = [:]
        var roots: [TOCItem] = []
        let knownIDs = Set(items.map(\.id))

        for item in items {
            if item.parentID.isEmpty || !knownIDs.contains(item.parentID) {
                roots.append(item)
            } else {
                childrenMap[item.parentID, default: []].append(item)
            }
        }

        func convert(_ item: TOCItem) -> PDFOutlineWriter.Entry {
            let pageIdx = max(0, min(max(0, doc.pageCount - 1), item.location.page - 1))
            var x = 0.0
            var y = 792.0
            if let page = doc.page(at: pageIdx) {
                let pt = PDFCoordinateMapper.normalizedToPagePoint(
                    x: item.location.hasXY ? item.location.x : 0.0,
                    y: item.location.hasXY ? item.location.y : 0.0,
                    on: page
                )
                x = Double(pt.x)
                y = Double(pt.y)
            }
            let kids = (childrenMap[item.id] ?? []).map(convert)
            return PDFOutlineWriter.Entry(title: item.label, pageIndex: pageIdx, x: x, y: y, children: kids)
        }

        return roots.map(convert)
    }
}

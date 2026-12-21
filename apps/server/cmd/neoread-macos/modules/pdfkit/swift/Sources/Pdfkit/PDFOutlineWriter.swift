import Foundation
import CoreGraphics
import PDFKit

/// Standard PDF incremental-update writer for /Outlines.
///
/// Why this exists: empirically verified on macOS that setting
/// `PDFDocument.outlineRoot = newRoot` followed by `doc.write(to:)` silently
/// drops newly created outlines when the source PDF has no existing /Outlines
/// dictionary. Appending a spec-compliant incremental update writes real PDF
/// /Outlines readable by PDFKit, Preview, Acrobat, and PDF.js.
enum PDFOutlineWriter {
    struct Entry {
        var title: String
        var pageIndex: Int // 0-based
        var x: Double      // PDF user space x
        var y: Double      // PDF user space y
        var children: [Entry] = []
    }

    static func writeOutline(_ entries: [Entry], to url: URL) throws {
        guard !entries.isEmpty else { return }
        let original = try Data(contentsOf: url)
        let latin = String(data: original, encoding: .isoLatin1) ?? ""

        // Parse last startxref, /Root, /Size, and /Pages /Kids object numbers.
        guard let prevXref = parseLastStartXRef(in: latin),
              let rootObj = parseLastInt(pattern: #"/Root\s+(\d+)\s+0\s+R"#, in: latin),
              let origSize = parseLastInt(pattern: #"/Size\s+(\d+)"#, in: latin) else {
            throw NSError(domain: "PDFOutlineWriter", code: 1, userInfo: [NSLocalizedDescriptionKey: "Unsupported PDF trailer (cross-ref stream or missing /Root)"])
        }
        let infoObj = parseLastInt(pattern: #"/Info\s+(\d+)\s+0\s+R"#, in: latin)

        // Find root catalog dictionary and its /Pages reference.
        guard let catalogBody = extractObjectBody(objNum: rootObj, in: latin),
              let pagesObj = parseFirstInt(pattern: #"/Pages\s+(\d+)\s+0\s+R"#, in: catalogBody) else {
            throw NSError(domain: "PDFOutlineWriter", code: 2, userInfo: [NSLocalizedDescriptionKey: "Failed to locate /Catalog or /Pages"])
        }

        let pageObjNums = collectPageObjects(pagesObjNum: pagesObj, in: latin)
        guard !pageObjNums.isEmpty else {
            throw NSError(domain: "PDFOutlineWriter", code: 3, userInfo: [NSLocalizedDescriptionKey: "No page objects found in /Pages tree"])
        }

        // Allocate object numbers for outline root + all outline items.
        var nextObj = origSize
        let outlineRootObj = nextObj
        nextObj += 1

        final class Node {
            let objNum: Int
            let entry: Entry
            var parentObj: Int = 0
            var prevObj: Int = 0
            var nextObj: Int = 0
            var children: [Node] = []
            init(objNum: Int, entry: Entry) {
                self.objNum = objNum
                self.entry = entry
            }
        }

        func buildNodes(_ list: [Entry], parent: Int) -> [Node] {
            var nodes: [Node] = []
            for e in list {
                let id = nextObj
                nextObj += 1
                let node = Node(objNum: id, entry: e)
                node.parentObj = parent
                node.children = buildNodes(e.children, parent: id)
                nodes.append(node)
            }
            for i in 0..<nodes.count {
                if i > 0 { nodes[i].prevObj = nodes[i - 1].objNum }
                if i + 1 < nodes.count { nodes[i].nextObj = nodes[i + 1].objNum }
            }
            return nodes
        }

        func totalCount(_ nodes: [Node]) -> Int {
            nodes.reduce(0) { $0 + 1 + totalCount($1.children) }
        }

        let topNodes = buildNodes(entries, parent: outlineRootObj)
        let totalVisible = totalCount(topNodes)

        // Build incremental update bytes.
        var out = original
        if out.last != 0x0A { out.append(0x0A) }

        var offsets: [(Int, Int)] = []
        func appendObj(_ num: Int, body: String) {
            offsets.append((num, out.count))
            let chunk = "\(num) 0 obj\n\(body)\nendobj\n"
            out.append(contentsOf: chunk.utf8)
        }

        // Updated Catalog preserving existing entries except any old /Outlines.
        let cleanedCatalog = removeOutlinesEntry(from: catalogBody)
        let updatedCatalog = cleanedCatalog.replacingOccurrences(
            of: ">>",
            with: " /Outlines \(outlineRootObj) 0 R >>",
            options: .backwards
        )
        appendObj(rootObj, body: updatedCatalog)

        // Outline root object.
        appendObj(
            outlineRootObj,
            body: "<< /Type /Outlines /First \(topNodes.first!.objNum) 0 R /Last \(topNodes.last!.objNum) 0 R /Count \(totalVisible) >>"
        )

        func emitNodes(_ nodes: [Node]) {
            for n in nodes {
                let pIdx = max(0, min(pageObjNums.count - 1, n.entry.pageIndex))
                let pageRef = pageObjNums[pIdx]
                var fields: [String] = [
                    "/Title \(encodePDFString(n.entry.title))",
                    "/Parent \(n.parentObj) 0 R",
                    "/Dest [ \(pageRef) 0 R /XYZ \(String(format: "%.2f", n.entry.x)) \(String(format: "%.2f", n.entry.y)) 0 ]",
                ]
                if n.prevObj != 0 { fields.append("/Prev \(n.prevObj) 0 R") }
                if n.nextObj != 0 { fields.append("/Next \(n.nextObj) 0 R") }
                if let first = n.children.first, let last = n.children.last {
                    fields.append("/First \(first.objNum) 0 R")
                    fields.append("/Last \(last.objNum) 0 R")
                    fields.append("/Count \(totalCount(n.children))")
                }
                appendObj(n.objNum, body: "<< \(fields.joined(separator: " ")) >>")
                emitNodes(n.children)
            }
        }
        emitNodes(topNodes)

        // Write incremental xref table with subsections (rootObj + contiguous new objects).
        let xrefOffset = out.count
        var xref = "xref\n"
        // Catalog subsection
        if let rootOff = offsets.first(where: { $0.0 == rootObj })?.1 {
            xref += "\(rootObj) 1\n"
            xref += String(format: "%010d 00000 n \n", rootOff)
        }
        // New outline objects subsection
        let newObjs = offsets.filter { $0.0 >= origSize }.sorted { $0.0 < $1.0 }
        if let firstNew = newObjs.first {
            xref += "\(firstNew.0) \(newObjs.count)\n"
            for (_, off) in newObjs {
                xref += String(format: "%010d 00000 n \n", off)
            }
        }
        let infoPart = infoObj.map { " /Info \($0) 0 R" } ?? ""
        xref += "trailer\n<< /Size \(nextObj) /Root \(rootObj) 0 R\(infoPart) /Prev \(prevXref) >>\n"
        xref += "startxref\n\(xrefOffset)\n%%EOF\n"
        out.append(contentsOf: xref.utf8)

        try out.write(to: url, options: .atomic)
    }

    private static func encodePDFString(_ s: String) -> String {
        // Use UTF-16BE hex string with BOM so Chinese/Unicode titles always survive intact.
        var hex = "<FEFF"
        for unit in s.utf16 {
            hex += String(format: "%04X", unit)
        }
        hex += ">"
        return hex
    }

    private static func parseLastStartXRef(in text: String) -> Int? {
        parseLastInt(pattern: #"startxref\s+(\d+)"#, in: text)
    }

    private static func parseLastInt(pattern: String, in text: String) -> Int? {
        guard let regex = try? NSRegularExpression(pattern: pattern) else { return nil }
        let ns = text as NSString
        let matches = regex.matches(in: text, range: NSRange(location: 0, length: ns.length))
        guard let last = matches.last, last.numberOfRanges >= 2 else { return nil }
        return Int(ns.substring(with: last.range(at: 1)))
    }

    private static func parseFirstInt(pattern: String, in text: String) -> Int? {
        guard let regex = try? NSRegularExpression(pattern: pattern) else { return nil }
        let ns = text as NSString
        guard let first = regex.firstMatch(in: text, range: NSRange(location: 0, length: ns.length)),
              first.numberOfRanges >= 2 else { return nil }
        return Int(ns.substring(with: first.range(at: 1)))
    }

    private static func extractObjectBody(objNum: Int, in text: String) -> String? {
        let pattern = #"(?:^|\s)"# + "\(objNum)" + #"\s+0\s+obj\s*(<<[\s\S]*?>>)\s*endobj"#
        guard let regex = try? NSRegularExpression(pattern: pattern) else { return nil }
        let ns = text as NSString
        let matches = regex.matches(in: text, range: NSRange(location: 0, length: ns.length))
        guard let last = matches.last, last.numberOfRanges >= 2 else { return nil }
        return ns.substring(with: last.range(at: 1))
    }

    private static func removeOutlinesEntry(from dict: String) -> String {
        guard let regex = try? NSRegularExpression(pattern: #"/Outlines\s+\d+\s+0\s+R"#) else { return dict }
        let ns = dict as NSString
        return regex.stringByReplacingMatches(in: dict, range: NSRange(location: 0, length: ns.length), withTemplate: "")
    }

    private static func collectPageObjects(pagesObjNum: Int, in text: String) -> [Int] {
        guard let body = extractObjectBody(objNum: pagesObjNum, in: text),
              let kidsRegex = try? NSRegularExpression(pattern: #"/Kids\s*\[([\s\S]*?)\]"#),
              let refRegex = try? NSRegularExpression(pattern: #"(\d+)\s+0\s+R"#) else { return [] }
        let ns = body as NSString
        guard let kidsMatch = kidsRegex.firstMatch(in: body, range: NSRange(location: 0, length: ns.length)),
              kidsMatch.numberOfRanges >= 2 else { return [] }
        let kidsStr = ns.substring(with: kidsMatch.range(at: 1))
        let kns = kidsStr as NSString
        let refs = refRegex.matches(in: kidsStr, range: NSRange(location: 0, length: kns.length))
            .compactMap { Int(kns.substring(with: $0.range(at: 1))) }

        var pages: [Int] = []
        for ref in refs {
            if let childBody = extractObjectBody(objNum: ref, in: text),
               childBody.contains("/Type /Pages") {
                pages.append(contentsOf: collectPageObjects(pagesObjNum: ref, in: text))
            } else {
                pages.append(ref)
            }
        }
        return pages
    }
}

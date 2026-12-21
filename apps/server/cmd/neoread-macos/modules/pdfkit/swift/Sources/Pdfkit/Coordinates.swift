import Foundation
import CoreGraphics
import PDFKit

enum PDFCoordinateMapper {
    /// Displayed page size in points after applying CropBox and /Rotate.
    static func displayedSize(of page: PDFPage) -> CGSize {
        let crop = page.bounds(for: .cropBox)
        let rot = ((page.rotation % 360) + 360) % 360
        if rot == 90 || rot == 270 {
            return CGSize(width: crop.height, height: crop.width)
        }
        return crop.size
    }

    /// Maps a point in PDFPage user space to displayed-page normalized coordinates
    /// (origin at top-left, x/y in [0, 1]).
    static func pagePointToNormalized(_ point: CGPoint, on page: PDFPage) -> CGPoint {
        let size = displayedSize(of: page)
        guard size.width > 0, size.height > 0 else { return .zero }
        let displayPoint = point.applying(page.transform(for: .cropBox))
        let nx = max(0, min(1, displayPoint.x / size.width))
        let ny = max(0, min(1, 1.0 - (displayPoint.y / size.height)))
        return CGPoint(x: nx, y: ny)
    }

    /// Maps displayed-page normalized coordinates (origin at top-left, 0..1)
    /// to PDFPage user space.
    static func normalizedToPagePoint(x: Double, y: Double, on page: PDFPage) -> CGPoint {
        let size = displayedSize(of: page)
        let dx = x * size.width
        let dy = (1.0 - y) * size.height
        return CGPoint(x: dx, y: dy).applying(page.transform(for: .cropBox).inverted())
    }

    /// Maps a PDFPage user-space rect to displayed-page normalized Rect (origin top-left).
    static func pageRectToNormalized(_ rect: CGRect, on page: PDFPage) -> Rect {
        let size = displayedSize(of: page)
        guard size.width > 0, size.height > 0 else {
            return Rect(x: 0, y: 0, width: 0, height: 0)
        }
        let d = rect.applying(page.transform(for: .cropBox)).standardized
        let nx = max(0, min(1, d.minX / size.width))
        let ny = max(0, min(1, 1.0 - (d.maxY / size.height)))
        let nx2 = max(0, min(1, d.maxX / size.width))
        let ny2 = max(0, min(1, 1.0 - (d.minY / size.height)))
        return Rect(
            x: nx,
            y: ny,
            width: max(0, nx2 - nx),
            height: max(0, ny2 - ny)
        )
    }

    /// Maps a displayed-page normalized Rect (origin top-left) to PDFPage user-space CGRect.
    static func normalizedToPageRect(_ rect: Rect, on page: PDFPage) -> CGRect {
        let size = displayedSize(of: page)
        let dRect = CGRect(
            x: rect.x * size.width,
            y: (1.0 - (rect.y + rect.height)) * size.height,
            width: rect.width * size.width,
            height: rect.height * size.height
        )
        return dRect.applying(page.transform(for: .cropBox).inverted()).standardized
    }
}

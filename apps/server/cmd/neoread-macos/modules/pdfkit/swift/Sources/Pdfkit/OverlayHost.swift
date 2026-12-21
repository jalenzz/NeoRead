import Foundation
import AppKit
import PDFKit

/// Transparent non-blocking overlay + native zero-occlusion subview host inside `PDFView.documentView`.
/// Hosts:
/// - Drawn overlays (annotations, figure badges, block outlines, figure link underlines,
///   bilingual sentence highlights, OCR selection tint, transient flash highlights)
/// - Interactive `PinnedNoteCardView` subviews (draggable/resizable note cards)
/// - Interactive `NativeBlockActionsView` pill bar right above the hovered block
@MainActor final class PDFPageOverlayView: NSView {
    private weak var pdfView: PDFView?

    private var annotations: [Annotation] = []
    private var blocks: [PDFBlock] = []
    private var searchBlockIDs: Set<String> = []
    private var hoveredBlockID: String?
    private var linkedBlockID: String?
    private var focusedBlockID: String?
    private var figureLinksByPage: [Int: [FigureLinkHit]] = [:]

    private var sentenceHighlightPage: Int?
    private var sentenceHighlightRects: [Rect] = []

    private var ocrSelectionPage: Int?
    private var ocrSelectionRects: [Rect] = []
    private var darkPaperPages: Set<Int> = []
    private var darkUI = false

    private var flashLocation: Location?
    private var flashRects: [Rect] = []
    private var flashAlpha: CGFloat = 0
    private var flashTimer: Timer?

    private var cardViews: [String: PinnedNoteCardView] = [:]
    private var alwaysShowCards = true
    private var cardOpacity = 0.8

    private let blockActionsBar = NativeBlockActionsView(frame: .zero)

    var onCardChanged: ((String, AnnotationCard) -> Void)?
    var onCardClicked: ((String, CGRect) -> Void)?
    var onBlockAction: ((String, String) -> Void)?

    var isPointerInBlockActions: Bool {
        !blockActionsBar.isHidden && blockActionsBar.isPointerInside
    }

    override var isFlipped: Bool { false }

    init(pdfView: PDFView) {
        self.pdfView = pdfView
        super.init(frame: .zero)
        wantsLayer = true
        layer?.backgroundColor = NSColor.clear.cgColor
        autoresizingMask = [.width, .height]

        blockActionsBar.onAction = { [weak self] blockID, action in
            self?.onBlockAction?(blockID, action)
        }
        blockActionsBar.onHoverChange = { [weak self] inside in
            if !inside, self?.hoveredBlockID == nil {
                self?.blockActionsBar.hide()
            }
        }
    }

    required init?(coder: NSCoder) { fatalError("not from a nib") }

    // Non-blocking: let mouse/selection/link events pass straight through to PDFView.
    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    func setAnnotations(_ items: [Annotation]) {
        annotations = items
        syncFrameToDocumentView()
        syncPinnedCards()
        needsDisplay = true
    }

    func setBlocks(_ items: [PDFBlock]) {
        blocks = items
        syncPinnedCards()
        syncBlockActionsBar()
        needsDisplay = true
    }

    func setSearchBlocks(_ ids: [String]) {
        searchBlockIDs = Set(ids)
        needsDisplay = true
    }

    func setHoveredBlock(_ id: String?) {
        if hoveredBlockID == id { return }
        hoveredBlockID = id
        syncBlockActionsBar()
        needsDisplay = true
    }

    func setLinkedBlock(_ id: String?) {
        if linkedBlockID == id { return }
        linkedBlockID = id
        needsDisplay = true
    }

    func setFocusedBlock(_ id: String?) {
        if focusedBlockID == id { return }
        focusedBlockID = id
        needsDisplay = true
    }

    func setFigureLinks(_ map: [Int: [FigureLinkHit]]) {
        figureLinksByPage = map
        needsDisplay = true
    }

    func setSentenceHighlights(page: Int?, rects: [Rect]) {
        sentenceHighlightPage = page
        sentenceHighlightRects = rects
        needsDisplay = true
    }

    func setAlwaysShowCards(enabled: Bool, opacity: Double) {
        alwaysShowCards = enabled
        cardOpacity = max(0.2, min(1.0, opacity))
        syncPinnedCards()
    }

    func setOCRSelection(page: Int?, rects: [Rect]) {
        ocrSelectionPage = page
        ocrSelectionRects = rects
        needsDisplay = true
    }

    func setDarkPaperPages(_ pages: Set<Int>, darkUI: Bool) {
        darkPaperPages = pages
        self.darkUI = darkUI
        syncBlockActionsBar()
        needsDisplay = true
    }

    func syncFrameToDocumentView() {
        guard let docView = pdfView?.documentView else { return }
        if superview !== docView {
            removeFromSuperview()
            docView.addSubview(self)
        }
        frame = docView.bounds
        syncPinnedCards()
        syncBlockActionsBar()
        needsDisplay = true
    }

    private func syncBlockActionsBar() {
        guard let pdfView, let doc = pdfView.document, let docView = pdfView.documentView,
              let id = hoveredBlockID,
              let block = blocks.first(where: { $0.id == id }),
              block.page >= 1, block.page <= doc.pageCount,
              let page = doc.page(at: block.page - 1) else {
            if !blockActionsBar.isPointerInside {
                blockActionsBar.hide()
            }
            return
        }
        if blockActionsBar.superview !== docView {
            blockActionsBar.removeFromSuperview()
            docView.addSubview(blockActionsBar)
        }
        let pageRect = PDFCoordinateMapper.normalizedToPageRect(block.bounds, on: page)
        let viewRect = pdfView.convert(pageRect, from: page)
        let docRect = docView.convert(viewRect, from: pdfView)
        blockActionsBar.show(for: block, blockFrameInDocView: docRect, docBounds: docView.bounds, darkMode: darkUI)
    }

    func syncPinnedCards() {
        guard let pdfView, let doc = pdfView.document, let docView = pdfView.documentView else {
            clearCards()
            return
        }
        guard alwaysShowCards else {
            clearCards()
            return
        }

        let noted = annotations.filter {
            ($0.kind == "note" || $0.kind == "question") &&
            (!$0.note.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || !$0.quote.isEmpty) &&
            $0.location.page >= 1 && $0.location.page <= doc.pageCount
        }
        let activeIDs = Set(noted.map(\.id))

        for (id, view) in cardViews where !activeIDs.contains(id) {
            view.removeFromSuperview()
            cardViews.removeValue(forKey: id)
        }

        for ann in noted {
            guard let page = doc.page(at: ann.location.page - 1) else { continue }
            let endRect: Rect
            if let fig = AnnotationHitTester.figureBlock(for: ann, blocks: blocks) {
                endRect = AnnotationHitTester.figureBadgeRect(for: fig.bounds)
            } else if let last = ann.location.rects.last {
                endRect = last
            } else {
                endRect = Rect(x: ann.location.x, y: ann.location.y, width: 0.05, height: 0.02)
            }

            let endPagePt = PDFCoordinateMapper.normalizedToPagePoint(
                x: min(1, endRect.x + endRect.width),
                y: min(1, endRect.y),
                on: page
            )
            let ptInPDFView = pdfView.convert(endPagePt, from: page)
            let ptInDocView = docView.convert(ptInPDFView, from: pdfView)

            let cardView: PinnedNoteCardView
            if let existing = cardViews[ann.id] {
                cardView = existing
                cardView.update(annotation: ann, opacity: cardOpacity)
            } else {
                cardView = PinnedNoteCardView(annotation: ann)
                cardView.update(annotation: ann, opacity: cardOpacity)
                cardView.onCardChanged = { [weak self] id, card in
                    self?.onCardChanged?(id, card)
                }
                cardView.onCardClicked = { [weak self] id, frame in
                    self?.onCardClicked?(id, frame)
                }
                cardViews[ann.id] = cardView
            }
            if cardView.superview !== docView {
                docView.addSubview(cardView)
            }
            cardView.place(anchorInDocView: ptInDocView, scale: pdfView.scaleFactor)
        }
    }

    private func clearCards() {
        for view in cardViews.values { view.removeFromSuperview() }
        cardViews.removeAll()
    }

    func showFlash(location: Location, rects: [Rect]) {
        flashTimer?.invalidate()
        flashLocation = location
        flashRects = rects
        flashAlpha = 0.42
        syncFrameToDocumentView()
        needsDisplay = true

        let steps = 18
        var tick = 0
        flashTimer = Timer.scheduledTimer(withTimeInterval: 0.1, repeats: true) { [weak self] timer in
            MainActor.assumeIsolated {
                guard let self else {
                    timer.invalidate()
                    return
                }
                tick += 1
                if tick >= steps {
                    self.clearFlash()
                } else if tick > 10 {
                    let progress = CGFloat(tick - 10) / CGFloat(steps - 10)
                    self.flashAlpha = 0.42 * (1.0 - progress)
                    self.needsDisplay = true
                }
            }
        }
    }

    func clearFlash() {
        flashTimer?.invalidate()
        flashTimer = nil
        flashLocation = nil
        flashRects = []
        flashAlpha = 0
        needsDisplay = true
    }

    func destroy() {
        clearFlash()
        clearCards()
        blockActionsBar.hide()
        blockActionsBar.removeFromSuperview()
        removeFromSuperview()
    }

    override func draw(_ dirtyRect: NSRect) {
        super.draw(dirtyRect)
        guard let pdfView, let doc = pdfView.document, let ctx = NSGraphicsContext.current?.cgContext else { return }

        // 0. Block outlines
        for block in blocks {
            guard block.page >= 1, block.page <= doc.pageCount,
                  let page = doc.page(at: block.page - 1) else { continue }
            let isFocused = block.id == focusedBlockID
            let isLinked = block.id == linkedBlockID
            let isHovered = block.id == hoveredBlockID
            let isSearch = searchBlockIDs.contains(block.id)
            guard isFocused || isLinked || isHovered || isSearch else { continue }

            let rect = localRect(for: block.bounds, on: page, in: pdfView).insetBy(dx: -4, dy: -3)
            guard rect.intersects(dirtyRect) else { continue }
            let path = NSBezierPath(roundedRect: rect, xRadius: 5, yRadius: 5)
            if isFocused {
                NSColor.controlAccentColor.withAlphaComponent(0.06).setFill()
                path.fill()
                NSColor.controlAccentColor.withAlphaComponent(0.75).setStroke()
                path.lineWidth = 1.6
                path.stroke()
            } else if isLinked {
                NSColor.systemTeal.withAlphaComponent(0.07).setFill()
                path.fill()
                NSColor.systemTeal.withAlphaComponent(0.65).setStroke()
                path.lineWidth = 1.4
                path.stroke()
            } else if isSearch {
                NSColor.systemOrange.withAlphaComponent(0.05).setFill()
                path.fill()
                NSColor.systemOrange.withAlphaComponent(0.5).setStroke()
                path.lineWidth = 1.0
                path.stroke()
            } else if isHovered {
                NSColor.secondaryLabelColor.withAlphaComponent(0.32).setStroke()
                path.lineWidth = 1.0
                path.stroke()
            }
        }

        // 0.5 Auto-detected Fig./Table links subtle dashed underline
        for (pageNum, hits) in figureLinksByPage {
            guard pageNum >= 1, pageNum <= doc.pageCount, let page = doc.page(at: pageNum - 1) else { continue }
            NSColor.controlAccentColor.withAlphaComponent(0.55).setStroke()
            for hit in hits {
                let rect = localRect(for: hit.rect, on: page, in: pdfView)
                guard rect.intersects(dirtyRect) else { continue }
                let line = NSBezierPath()
                line.move(to: NSPoint(x: rect.minX, y: rect.minY))
                line.line(to: NSPoint(x: rect.maxX, y: rect.minY))
                line.setLineDash([3, 2], count: 2, phase: 0)
                line.lineWidth = 1.1
                line.stroke()
            }
        }

        // 1. Bilingual linked sentence highlights
        if let sPage = sentenceHighlightPage, !sentenceHighlightRects.isEmpty,
           sPage >= 1, sPage <= doc.pageCount, let page = doc.page(at: sPage - 1) {
            let isDark = darkPaperPages.contains(sPage)
            ctx.saveGState()
            ctx.setBlendMode(isDark ? .screen : .multiply)
            NSColor.systemTeal.withAlphaComponent(isDark ? 0.30 : 0.24).setFill()
            for r in sentenceHighlightRects {
                let rect = localRect(for: r, on: page, in: pdfView)
                if rect.intersects(dirtyRect) {
                    NSBezierPath(roundedRect: rect, xRadius: 2, yRadius: 2).fill()
                }
            }
            ctx.restoreGState()
        }

        // 2. Annotations
        for ann in annotations where ann.kind != "bookmark" {
            guard ann.location.page >= 1, ann.location.page <= doc.pageCount,
                  let page = doc.page(at: ann.location.page - 1) else { continue }
            let baseColor = AnnotationColor.nsColor(hex: ann.color, fallback: .systemYellow)
            let isDarkPaper = darkPaperPages.contains(ann.location.page)

            if let fig = AnnotationHitTester.figureBlock(for: ann, blocks: blocks) {
                let badgeNorm = AnnotationHitTester.figureBadgeRect(for: fig.bounds)
                let rect = localRect(for: badgeNorm, on: page, in: pdfView)
                if rect.intersects(dirtyRect) {
                    ctx.saveGState()
                    let path = NSBezierPath(roundedRect: rect, xRadius: 4, yRadius: 4)
                    baseColor.withAlphaComponent(0.92).setFill()
                    path.fill()
                    NSColor.white.withAlphaComponent(0.9).setStroke()
                    path.lineWidth = 1.2
                    path.stroke()
                    let glyph = ann.kind == "question" ? "?" : "N"
                    let attrs: [NSAttributedString.Key: Any] = [
                        .font: NSFont.systemFont(ofSize: max(9, rect.height * 0.62), weight: .bold),
                        .foregroundColor: NSColor.black.withAlphaComponent(0.85),
                    ]
                    let size = glyph.size(withAttributes: attrs)
                    glyph.draw(at: NSPoint(x: rect.midX - size.width / 2, y: rect.midY - size.height / 2), withAttributes: attrs)
                    ctx.restoreGState()
                }
                continue
            }

            ctx.saveGState()
            ctx.setBlendMode(isDarkPaper ? .screen : .multiply)
            for r in ann.location.rects {
                let rect = localRect(for: r, on: page, in: pdfView)
                guard rect.intersects(dirtyRect) else { continue }
                if ann.kind == "underline" {
                    let stripH = max(1.8, 2.0 * pdfView.scaleFactor)
                    let strip = NSRect(x: rect.minX, y: rect.minY, width: rect.width, height: stripH)
                    baseColor.withAlphaComponent(0.92).setFill()
                    NSBezierPath(rect: strip).fill()
                } else {
                    let alpha: CGFloat = isDarkPaper ? 0.34 : 0.38
                    baseColor.withAlphaComponent(alpha).setFill()
                    NSBezierPath(roundedRect: rect, xRadius: 2, yRadius: 2).fill()
                }
            }
            ctx.restoreGState()

            if (ann.kind == "note" || ann.kind == "question"), let last = ann.location.rects.last {
                let rect = localRect(for: last, on: page, in: pdfView)
                let dotSize = max(5.0, 6.0 * pdfView.scaleFactor)
                let dot = NSRect(x: rect.maxX - dotSize * 0.5, y: rect.maxY - dotSize * 0.5, width: dotSize, height: dotSize)
                if dot.intersects(dirtyRect) {
                    baseColor.setFill()
                    NSBezierPath(ovalIn: dot).fill()
                }
            }
        }

        // 3. OCR drag selection tint
        if let ocrPage = ocrSelectionPage, !ocrSelectionRects.isEmpty,
           ocrPage >= 1, ocrPage <= doc.pageCount,
           let page = doc.page(at: ocrPage - 1) {
            NSColor.selectedTextBackgroundColor.withAlphaComponent(0.45).setFill()
            for r in ocrSelectionRects {
                let rect = localRect(for: r, on: page, in: pdfView)
                if rect.intersects(dirtyRect) {
                    NSBezierPath(roundedRect: rect, xRadius: 2, yRadius: 2).fill()
                }
            }
        }

        // 4. Transient location flash highlight
        if let loc = flashLocation, flashAlpha > 0.01,
           loc.page >= 1, loc.page <= doc.pageCount,
           let page = doc.page(at: loc.page - 1) {
            let rectsToDraw: [Rect]
            if !flashRects.isEmpty {
                rectsToDraw = flashRects
            } else if loc.hasXY {
                rectsToDraw = [Rect(x: max(0, loc.x - 0.01), y: max(0, loc.y - 0.01), width: 0.25, height: 0.03)]
            } else {
                rectsToDraw = [Rect(x: 0.05, y: 0.05, width: 0.9, height: 0.04)]
            }
            NSColor.systemOrange.withAlphaComponent(flashAlpha).setFill()
            NSColor.systemOrange.withAlphaComponent(min(1, flashAlpha * 2)).setStroke()
            for r in rectsToDraw {
                let rect = localRect(for: r, on: page, in: pdfView)
                if rect.intersects(dirtyRect) {
                    let path = NSBezierPath(roundedRect: rect.insetBy(dx: -2, dy: -1), xRadius: 3, yRadius: 3)
                    path.fill()
                    path.lineWidth = 1.25
                    path.stroke()
                }
            }
        }
    }

    private func localRect(for norm: Rect, on page: PDFPage, in pdfView: PDFView) -> NSRect {
        let pageRect = PDFCoordinateMapper.normalizedToPageRect(norm, on: page)
        let viewRect = pdfView.convert(pageRect, from: page)
        return convert(viewRect, from: pdfView)
    }
}

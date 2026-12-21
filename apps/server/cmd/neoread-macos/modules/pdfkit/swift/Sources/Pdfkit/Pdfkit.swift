import Foundation
import AppKit
import PDFKit

@MainActor func makeReaderView() throws -> any ReaderView {
    PDFKitReaderView()
}

func makeTools() throws -> any Tools {
    NativePDFTools()
}

final class NativePDFTools: Tools {
    func generateTestPDFs(dir: String) throws -> TestPDFBundle {
        try TestFixtureGenerator.generateAll(in: dir)
    }

    func roundTripRect(path: String, page: Int, rect: Rect) throws -> Rect {
        let doc = try openDoc(path)
        guard page >= 1, page <= doc.pageCount, let p = doc.page(at: page - 1) else {
            throw NSError(domain: "Pdfkit", code: 3, userInfo: [NSLocalizedDescriptionKey: "Invalid page \(page)"])
        }
        let pageRect = PDFCoordinateMapper.normalizedToPageRect(rect, on: p)
        return PDFCoordinateMapper.pageRectToNormalized(pageRect, on: p)
    }

    func readTOC(path: String) throws -> [TOCItem] {
        PDFOutlineReader.readTOC(from: try openDoc(path))
    }

    func searchWithOCR(path: String, query: String, blocks: [PDFBlock]) throws -> [SearchResult] {
        let doc = try openDoc(path)
        let ocrHits = OCRSelectionEngine.search(query: query, in: blocks)
        let ocrPages = Set(ocrHits.map(\.location.page))
        let nativeHits = PDFSearcher.search(in: doc, query: query).filter { !ocrPages.contains($0.location.page) }
        return Array((ocrHits + nativeHits).prefix(100))
    }

    func expandSentenceOnPage(path: String, page: Int, word: String) throws -> Selection {
        let doc = try openDoc(path)
        guard page >= 1, page <= doc.pageCount, let p = doc.page(at: page - 1) else {
            throw NSError(domain: "Pdfkit", code: 5, userInfo: [NSLocalizedDescriptionKey: "Invalid page \(page)"])
        }
        return SelectionExtractor.expandSentence(for: word, on: p, in: doc)
    }

    func selectOCRRegion(page: Int, startX: Double, startY: Double, endX: Double, endY: Double, blocks: [PDFBlock]) -> Selection {
        OCRSelectionEngine.selectRegion(page: page, startX: startX, startY: startY, endX: endX, endY: endY, blocks: blocks)
    }

    func probeDarkMode(path: String, page: Int, theme: ThemeConfig, blocks: [PDFBlock]) throws -> PaperProbeResult {
        let doc = try openDoc(path)
        guard page >= 1, page <= doc.pageCount, let p = doc.page(at: page - 1) else {
            throw NSError(domain: "Pdfkit", code: 11, userInfo: [NSLocalizedDescriptionKey: "Invalid probe page"])
        }
        let scanned = PDFImageRectExtractor.extractImageRects(on: p)
        let blockRects = blocks.filter { $0.page == page && $0.isImage }.map {
            PDFCoordinateMapper.normalizedToPageRect($0.bounds, on: p)
        }
        let merged = PDFImageRectExtractor.mergeRects(scanned, blockRects)
        return PDFDarkModeRenderer.probePaper(page: p, pageNumber: page, theme: theme, imageRects: merged)
    }

    func renderThemedPagePNG(path: String, page: Int, theme: ThemeConfig, blocks: [PDFBlock], width: Int) throws -> Data {
        let doc = try openDoc(path)
        guard page >= 1, page <= doc.pageCount, let p = doc.page(at: page - 1) else {
            throw NSError(domain: "Pdfkit", code: 12, userInfo: [NSLocalizedDescriptionKey: "Invalid render page"])
        }
        return try PDFDarkModeRenderer.renderThemedPagePNG(page: p, pageNumber: page, theme: theme, blocks: blocks, width: width)
    }

    func renderBlockImageFromFile(path: String, block: PDFBlock, width: Int, theme: ThemeConfig) throws -> Data {
        let doc = try openDoc(path)
        guard block.page >= 1, block.page <= doc.pageCount, let p = doc.page(at: block.page - 1) else {
            throw NSError(domain: "Pdfkit", code: 6, userInfo: [NSLocalizedDescriptionKey: "Invalid block page"])
        }
        let (png, _) = try PDFVectorRenderer.renderCropPNG(page: p, pageNumber: block.page, normBounds: block.bounds, targetWidth: width, theme: theme, blocks: [block])
        return png
    }

    func resolveCitationInFile(path: String, blocks: [PDFBlock], blockID: String, label: String) throws -> Location {
        let doc = try openDoc(path)
        guard let loc = PDFCitationAndFigureResolver.resolveCitation(in: doc, blocks: blocks, blockID: blockID, label: label) else {
            throw NSError(domain: "Pdfkit", code: 7, userInfo: [NSLocalizedDescriptionKey: "Citation \(label) not found"])
        }
        return loc
    }

    func findFigureLinksInFile(path: String, page: Int, blocks: [PDFBlock]) throws -> [FigureLinkHit] {
        let doc = try openDoc(path)
        guard page >= 1, page <= doc.pageCount, let p = doc.page(at: page - 1) else {
            throw NSError(domain: "Pdfkit", code: 8, userInfo: [NSLocalizedDescriptionKey: "Invalid page \(page)"])
        }
        return PDFCitationAndFigureResolver.findFigureLinks(on: p, pageNum: page, blocks: blocks)
    }

    func locateSentenceRectsInFile(path: String, block: PDFBlock, sentence: String) throws -> [Rect] {
        let doc = try openDoc(path)
        guard block.page >= 1, block.page <= doc.pageCount, let p = doc.page(at: block.page - 1) else {
            throw NSError(domain: "Pdfkit", code: 9, userInfo: [NSLocalizedDescriptionKey: "Invalid block page"])
        }
        return PDFSentenceAligner.locateSentenceRects(on: p, block: block, sentence: sentence)
    }

    func matchSentencesInFile(path: String, loc: Location, block: PDFBlock, sentences: [String]) throws -> [Int] {
        let doc = try openDoc(path)
        guard loc.page >= 1, loc.page <= doc.pageCount, let p = doc.page(at: loc.page - 1) else {
            throw NSError(domain: "Pdfkit", code: 10, userInfo: [NSLocalizedDescriptionKey: "Invalid location page"])
        }
        return PDFSentenceAligner.matchSentences(on: p, location: loc, block: block, sentences: sentences)
    }

    func exportAnnotatedPDF(srcPath: String, outputPath: String, annotations: [Annotation], toc: [TOCItem], includeOutline: Bool) throws -> ExportResult {
        try PDFAnnotationExporter.export(
            srcPath: srcPath,
            outputPath: outputPath,
            annotations: annotations,
            toc: toc,
            includeOutline: includeOutline
        )
    }

    func verifyExportedPDF(path: String) throws -> ExportVerification {
        try PDFAnnotationExporter.verifyExportedPDF(path: path)
    }

    private func openDoc(_ path: String) throws -> PDFDocument {
        let url = URL(fileURLWithPath: path)
        guard let doc = PDFDocument(url: url) else {
            throw NSError(domain: "Pdfkit", code: 1, userInfo: [NSLocalizedDescriptionKey: "Unable to open PDF at \(path)"])
        }
        return doc
    }
}

private struct ViewportAnchor {
    var pageIndex: Int
    var normCenterX: Double
    var normCenterY: Double
}

private struct SavedSourceZoom {
    var width: CGFloat
    var scale: CGFloat
    var fitWidth: Bool
    var anchor: ViewportAnchor?
}

@MainActor final class NeoReadPDFView: PDFView {
    var onInternalLinkWillNavigate: (() -> Void)?
    var onExternalURLClicked: ((String) -> Void)?
    var onPointerDown: (() -> Void)?
    var onDoubleClick: ((PDFPage, CGPoint, NSEvent) -> Bool)?
    var onClickHitTest: ((PDFPage, CGPoint, CGPoint) -> Void)?
    var onHoverMove: ((PDFPage?, CGPoint, CGPoint) -> Void)?
    var isOCRPage: ((Int) -> Bool)?
    var onOCRDragUpdate: ((Int, CGPoint, CGPoint) -> Void)?
    var onOCRDragEnd: ((Int, CGPoint, CGPoint) -> Void)?
    var onCopyShortcut: (() -> Bool)?

    private var trackingAreaRef: NSTrackingArea?
    private var mouseDownPoint: CGPoint?
    private var ocrDragPage: Int?
    private var ocrDragStartNorm: CGPoint?

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let existing = trackingAreaRef { removeTrackingArea(existing) }
        let area = NSTrackingArea(
            rect: bounds,
            options: [.mouseMoved, .mouseEnteredAndExited, .activeInKeyWindow, .inVisibleRect],
            owner: self,
            userInfo: nil
        )
        addTrackingArea(area)
        trackingAreaRef = area
    }

    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        if event.modifierFlags.contains(.command),
           event.charactersIgnoringModifiers?.lowercased() == "c",
           onCopyShortcut?() == true {
            return true
        }
        return super.performKeyEquivalent(with: event)
    }

    override func mouseMoved(with event: NSEvent) {
        let viewPt = convert(event.locationInWindow, from: nil)
        if let page = page(for: viewPt, nearest: false) {
            let pagePt = convert(viewPt, to: page)
            let norm = PDFCoordinateMapper.pagePointToNormalized(pagePt, on: page)
            onHoverMove?(page, norm, viewPt)
        } else {
            onHoverMove?(nil, .zero, viewPt)
        }
        super.mouseMoved(with: event)
    }

    override func mouseExited(with event: NSEvent) {
        onHoverMove?(nil, .zero, .zero)
        super.mouseExited(with: event)
    }

    override func mouseDown(with event: NSEvent) {
        onPointerDown?()
        let viewPt = convert(event.locationInWindow, from: nil)
        mouseDownPoint = viewPt
        ocrDragPage = nil
        ocrDragStartNorm = nil

        if let page = page(for: viewPt, nearest: false), let doc = document {
            let pagePt = convert(viewPt, to: page)
            let pageNum = doc.index(for: page) + 1

            if let ann = page.annotation(at: pagePt), ann.type == "Link" {
                if let urlAction = ann.action as? PDFActionURL, let u = urlAction.url {
                    onExternalURLClicked?(u.absoluteString)
                    return
                }
                if let u = ann.url {
                    onExternalURLClicked?(u.absoluteString)
                    return
                }
                onInternalLinkWillNavigate?()
                super.mouseDown(with: event)
                return
            }

            if event.clickCount == 2 {
                let norm = PDFCoordinateMapper.pagePointToNormalized(pagePt, on: page)
                super.mouseDown(with: event)
                _ = onDoubleClick?(page, norm, event)
                return
            }

            if isOCRPage?(pageNum) == true {
                ocrDragPage = pageNum
                ocrDragStartNorm = PDFCoordinateMapper.pagePointToNormalized(pagePt, on: page)
                return
            }
        }

        super.mouseDown(with: event)
    }

    override func mouseDragged(with event: NSEvent) {
        if let pageNum = ocrDragPage, let startNorm = ocrDragStartNorm,
           let doc = document, let page = doc.page(at: pageNum - 1) {
            let viewPt = convert(event.locationInWindow, from: nil)
            let pagePt = convert(viewPt, to: page)
            let endNorm = PDFCoordinateMapper.pagePointToNormalized(pagePt, on: page)
            onOCRDragUpdate?(pageNum, startNorm, endNorm)
            return
        }
        super.mouseDragged(with: event)
    }

    override func mouseUp(with event: NSEvent) {
        let viewPt = convert(event.locationInWindow, from: nil)
        if let pageNum = ocrDragPage, let startNorm = ocrDragStartNorm,
           let doc = document, let page = doc.page(at: pageNum - 1) {
            ocrDragPage = nil
            ocrDragStartNorm = nil
            let pagePt = convert(viewPt, to: page)
            let endNorm = PDFCoordinateMapper.pagePointToNormalized(pagePt, on: page)
            if hypot(endNorm.x - startNorm.x, endNorm.y - startNorm.y) > 0.008 {
                onOCRDragEnd?(pageNum, startNorm, endNorm)
                return
            }
        }

        super.mouseUp(with: event)

        if let down = mouseDownPoint, hypot(viewPt.x - down.x, viewPt.y - down.y) < 4 {
            let hasNativeSelection = !(currentSelection?.string?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ?? true)
            if !hasNativeSelection, let page = page(for: viewPt, nearest: false) {
                let pagePt = convert(viewPt, to: page)
                if page.annotation(at: pagePt)?.type != "Link" {
                    let norm = PDFCoordinateMapper.pagePointToNormalized(pagePt, on: page)
                    onClickHitTest?(page, norm, viewPt)
                }
            }
        }
    }
}

@MainActor final class PDFKitReaderView: NSView, ReaderView, PDFViewDelegate {
    private let pdfView = NeoReadPDFView(frame: .zero)
    private lazy var overlayView = PDFPageOverlayView(pdfView: pdfView)

    private let themeState = PDFThemeState()
    private lazy var docDelegate = ThemedPDFDocumentDelegate(themeState: themeState)

    private var locationListeners: [UUID: @Sendable (Location, Double) -> Void] = [:]
    private var zoomListeners: [UUID: @Sendable (Double, Bool, String) -> Void] = [:]
    private var internalLinkListeners: [UUID: @Sendable (Location) -> Void] = [:]
    private var externalLinkListeners: [UUID: @Sendable (String) -> Void] = [:]
    private var selectionListeners: [UUID: @Sendable (Selection) -> Void] = [:]
    private var annotationClickListeners: [UUID: @Sendable (AnnotationTarget) -> Void] = [:]
    private var annotationHoverListeners: [UUID: @Sendable (AnnotationTarget) -> Void] = [:]
    private var cardChangedListeners: [UUID: @Sendable (String, AnnotationCard) -> Void] = [:]
    private var blockHoverListeners: [UUID: @Sendable (String) -> Void] = [:]
    private var blockFocusListeners: [UUID: @Sendable (String) -> Void] = [:]
    private var blockActionListeners: [UUID: @Sendable (String, String) -> Void] = [:]
    private var readingAnchorListeners: [UUID: @Sendable (ReadingAnchor) -> Void] = [:]
    private var linkPreviewListeners: [UUID: @Sendable (LinkPreview) -> Void] = [:]
    private var paperProbeListeners: [UUID: @Sendable (PaperProbeResult) -> Void] = [:]

    private var observers: [NSObjectProtocol] = []
    private var scrollObserver: NSObjectProtocol?

    private var currentFilePath: String = ""
    private var blocks: [PDFBlock] = []
    private var annotations: [Annotation] = []
    private var figureLinksByPage: [Int: [FigureLinkHit]] = [:]
    private var currentSel: Selection = SelectionExtractor.empty()
    private var lastHoveredAnnotationIDs: [String] = []
    private var lastHoveredBlockID: String = ""
    private var lastHoveredLinkKey: String = ""
    private var lastEmittedAnchor: ReadingAnchor?

    private var fitWidth = true
    private var closed = false
    private var rememberedAnchor: ViewportAnchor?
    private var savedSourceZoom: SavedSourceZoom?
    private var suppressingZoomOrigin: String?
    private var lastLayoutSize: CGSize = .zero

    override init(frame frameRect: NSRect) {
        super.init(frame: frameRect)
        wantsLayer = true

        pdfView.translatesAutoresizingMaskIntoConstraints = false
        pdfView.delegate = self
        pdfView.autoScales = true
        pdfView.displayMode = .singlePageContinuous
        pdfView.displaysPageBreaks = true
        pdfView.pageBreakMargins = NSEdgeInsets(top: 8, left: 8, bottom: 8, right: 8)
        pdfView.backgroundColor = NSColor(white: 0.94, alpha: 1.0)
        pdfView.minScaleFactor = 0.25
        pdfView.maxScaleFactor = 5.0
        addSubview(pdfView)
        NSLayoutConstraint.activate([
            pdfView.leadingAnchor.constraint(equalTo: leadingAnchor),
            pdfView.trailingAnchor.constraint(equalTo: trailingAnchor),
            pdfView.topAnchor.constraint(equalTo: topAnchor),
            pdfView.bottomAnchor.constraint(equalTo: bottomAnchor),
        ])

        wireCallbacks()
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func setFrameSize(_ newSize: NSSize) {
        let oldSize = lastLayoutSize
        let anchorBefore = (oldSize.width > 8 && oldSize.height > 8 && pdfView.document != nil)
            ? (captureCurrentCenterAnchor() ?? rememberedAnchor)
            : nil
        super.setFrameSize(newSize)
        lastLayoutSize = newSize

        if newSize.width > 8 && newSize.height > 8 {
            if let anchor = anchorBefore,
               abs(newSize.width - oldSize.width) > 1 || abs(newSize.height - oldSize.height) > 1 {
                DispatchQueue.main.async { [weak self] in
                    guard let self, !self.closed else { return }
                    self.restoreCenterAnchor(anchor)
                    self.overlayView.syncFrameToDocumentView()
                }
            } else {
                overlayView.syncFrameToDocumentView()
            }
        }
    }

    private func wireCallbacks() {
        pdfView.onInternalLinkWillNavigate = { [weak self] in
            self?.clearLinkPreview()
            self?.emitInternalLink()
        }
        pdfView.onExternalURLClicked = { [weak self] urlStr in
            self?.emitExternalLink(urlStr)
        }
        pdfView.onPointerDown = { [weak self] in
            self?.overlayView.clearFlash()
            self?.overlayView.setOCRSelection(page: nil, rects: [])
            self?.clearLinkPreview()
        }
        pdfView.onDoubleClick = { [weak self] page, norm, _ in
            guard let self, let doc = self.pdfView.document else { return false }
            let pageNum = doc.index(for: page) + 1
            if let hit = PDFBlockHitTester.hitBlock(blocks: self.blocks, page: pageNum, nx: norm.x, ny: norm.y),
               hit.isImage {
                self.pdfView.clearSelection()
                self.emitBlockAction(blockID: hit.id, action: "preview")
                return true
            }
            self.expandDoubleClickSelectionToSentence()
            return true
        }
        pdfView.onClickHitTest = { [weak self] page, norm, _ in
            self?.handlePageClick(on: page, norm: norm)
        }
        pdfView.onHoverMove = { [weak self] page, norm, _ in
            self?.handlePageHover(on: page, norm: norm)
        }
        pdfView.isOCRPage = { [weak self] pageNum in
            guard let self, let doc = self.pdfView.document,
                  let page = doc.page(at: pageNum - 1) else { return false }
            let hasNativeText = !(page.string?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ?? true)
            let hasOCR = self.blocks.contains { $0.page == pageNum && $0.ocr }
            return hasOCR && !hasNativeText
        }
        pdfView.onOCRDragUpdate = { [weak self] pageNum, start, end in
            guard let self else { return }
            let sel = OCRSelectionEngine.selectRegion(
                page: pageNum, startX: start.x, startY: start.y, endX: end.x, endY: end.y, blocks: self.blocks
            )
            self.overlayView.setOCRSelection(page: sel.active ? pageNum : nil, rects: sel.location.rects)
        }
        pdfView.onOCRDragEnd = { [weak self] pageNum, start, end in
            guard let self, let doc = self.pdfView.document, let page = doc.page(at: pageNum - 1) else { return }
            var sel = OCRSelectionEngine.selectRegion(
                page: pageNum, startX: start.x, startY: start.y, endX: end.x, endY: end.y, blocks: self.blocks
            )
            if sel.active {
                sel.anchor = SelectionExtractor.windowViewportAnchor(for: sel.location.rects, on: page, in: self.pdfView, window: self.window)
                self.overlayView.setOCRSelection(page: pageNum, rects: sel.location.rects)
                self.currentSel = sel
                self.emitSelection(sel)
            }
        }
        pdfView.onCopyShortcut = { [weak self] in
            guard let self, self.currentSel.active, self.currentSel.fromOCR else { return false }
            NSPasteboard.general.clearContents()
            NSPasteboard.general.setString(self.currentSel.text, forType: .string)
            return true
        }

        overlayView.onCardChanged = { [weak self] id, card in
            guard let self else { return }
            if let idx = self.annotations.firstIndex(where: { $0.id == id }) {
                self.annotations[idx].card = card
            }
            for cb in self.cardChangedListeners.values { cb(id, card) }
        }
        overlayView.onCardClicked = { [weak self] id, frameInDocView in
            guard let self, let docView = self.pdfView.documentView else { return }
            let refView = self.window?.contentView ?? self
            let winRect = refView.convert(frameInDocView, from: docView)
            let h = Double(refView.bounds.height)
            let anchor = SelectionAnchor(
                x: Double(winRect.midX),
                top: h - Double(winRect.maxY),
                bottom: h - Double(winRect.minY),
                first: h - Double(winRect.maxY)
            )
            let target = AnnotationTarget(active: true, iDs: [id], anchor: anchor)
            for cb in self.annotationClickListeners.values { cb(target) }
        }
        overlayView.onBlockAction = { [weak self] blockID, action in
            self?.emitBlockAction(blockID: blockID, action: action)
        }

        let nc = NotificationCenter.default
        observers.append(nc.addObserver(forName: .PDFViewPageChanged, object: pdfView, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                self?.captureCenterAnchor()
                self?.emitLocation()
                self?.emitReadingAnchorIfChanged()
            }
        })
        observers.append(nc.addObserver(forName: .PDFViewScaleChanged, object: pdfView, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                self?.overlayView.syncFrameToDocumentView()
                self?.emitZoom(origin: self?.suppressingZoomOrigin ?? "")
            }
        })
        observers.append(nc.addObserver(forName: .PDFViewVisiblePagesChanged, object: pdfView, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                self?.captureCenterAnchor()
                self?.overlayView.syncFrameToDocumentView()
                self?.emitReadingAnchorIfChanged()
            }
        })
        observers.append(nc.addObserver(forName: .PDFViewSelectionChanged, object: pdfView, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                self?.syncNativeSelection()
            }
        })
    }

    nonisolated func pdfViewWillClick(onLink sender: PDFView, with url: URL) {
        MainActor.assumeIsolated {
            self.emitExternalLink(url.absoluteString)
        }
    }

    // MARK: - Lifecycle

    func closeDocument() {
        clearLinkPreview()
        overlayView.clearFlash()
        overlayView.setOCRSelection(page: nil, rects: [])
        overlayView.setSentenceHighlights(page: nil, rects: [])
        overlayView.setFocusedBlock(nil)
        pdfView.document = nil
        currentFilePath = ""
        currentSel = SelectionExtractor.empty()
        rememberedAnchor = nil
        savedSourceZoom = nil
        lastEmittedAnchor = nil
    }

    func close() throws {
        if closed { return }
        closed = true
        overlayView.destroy()
        for obs in observers { NotificationCenter.default.removeObserver(obs) }
        observers.removeAll()
        if let s = scrollObserver {
            NotificationCenter.default.removeObserver(s)
            scrollObserver = nil
        }
        locationListeners.removeAll()
        zoomListeners.removeAll()
        internalLinkListeners.removeAll()
        externalLinkListeners.removeAll()
        selectionListeners.removeAll()
        annotationClickListeners.removeAll()
        annotationHoverListeners.removeAll()
        cardChangedListeners.removeAll()
        blockHoverListeners.removeAll()
        blockFocusListeners.removeAll()
        blockActionListeners.removeAll()
        readingAnchorListeners.removeAll()
        linkPreviewListeners.removeAll()
        paperProbeListeners.removeAll()
        closeDocument()
    }

    // MARK: - Core Operations

    func `open`(path: String) throws {
        let url = URL(fileURLWithPath: path)
        guard let doc = PDFDocument(url: url) else {
            throw NSError(domain: "Pdfkit", code: 2, userInfo: [NSLocalizedDescriptionKey: "Failed to open PDF: \(path)"])
        }
        currentFilePath = path
        themeState.clearCache()
        doc.delegate = docDelegate
        for i in 0..<doc.pageCount {
            if let tp = doc.page(at: i) as? ThemedPDFPage {
                tp.themeState = themeState
                tp.pageNumber1Based = i + 1
            }
        }
        overlayView.clearFlash()
        overlayView.setOCRSelection(page: nil, rects: [])
        overlayView.setSentenceHighlights(page: nil, rects: [])
        overlayView.setFocusedBlock(nil)
        clearLinkPreview()
        currentSel = SelectionExtractor.empty()
        savedSourceZoom = nil
        rememberedAnchor = nil
        lastEmittedAnchor = nil

        pdfView.document = doc
        applyBackgroundForCurrentTheme()
        if fitWidth {
            pdfView.autoScales = true
        } else if themeState.theme.zoom > 0 {
            pdfView.autoScales = false
            pdfView.scaleFactor = max(0.25, min(5.0, CGFloat(themeState.theme.zoom)))
        }
        rebuildFigureLinks()
        refreshDarkPaperProbe()
        installScrollBoundsObserver()
        overlayView.syncFrameToDocumentView()
        captureCenterAnchor()
        emitLocation()
        emitZoom(origin: "")
        emitSelection(currentSel)
    }

    private func installScrollBoundsObserver() {
        if let existing = scrollObserver {
            NotificationCenter.default.removeObserver(existing)
            scrollObserver = nil
        }
        guard let clipView = pdfView.documentView?.enclosingScrollView?.contentView else { return }
        clipView.postsBoundsChangedNotifications = true
        scrollObserver = NotificationCenter.default.addObserver(
            forName: NSView.boundsDidChangeNotification,
            object: clipView,
            queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated {
                self?.captureCenterAnchor()
                self?.emitReadingAnchorIfChanged()
            }
        }
    }

    func pageCount() -> Int { pdfView.document?.pageCount ?? 0 }

    func getTOC() throws -> [TOCItem] {
        guard let doc = pdfView.document else { return [] }
        return PDFOutlineReader.readTOC(from: doc)
    }

    func location() -> Location {
        guard let doc = pdfView.document, let page = pdfView.currentPage else {
            return Location(page: 1, x: 0, y: 0, hasXY: false, quote: "")
        }
        let pageIdx = doc.index(for: page)
        let topLeftInView = CGPoint(x: pdfView.bounds.minX, y: pdfView.bounds.maxY)
        let pagePt = pdfView.convert(topLeftInView, to: page)
        let norm = PDFCoordinateMapper.pagePointToNormalized(pagePt, on: page)
        return Location(page: pageIdx + 1, x: norm.x, y: norm.y, hasXY: true, quote: "")
    }

    func goTo(loc: Location) throws { try navigate(to: loc, preserveZoom: false) }
    func jumpToAnnotation(loc: Location) throws { try navigate(to: loc, preserveZoom: true) }

    private func navigate(to loc: Location, preserveZoom: Bool) throws {
        guard let doc = pdfView.document, doc.pageCount > 0 else { return }
        overlayView.clearFlash()
        let clamped = max(1, min(doc.pageCount, loc.page))
        guard let page = doc.page(at: clamped - 1) else { return }

        let prevScale = pdfView.scaleFactor
        let prevAuto = pdfView.autoScales

        if loc.hasXY {
            let pt = PDFCoordinateMapper.normalizedToPagePoint(x: loc.x, y: loc.y, on: page)
            let dest = PDFDestination(page: page, at: pt)
            pdfView.go(to: dest)
        } else if let first = loc.rects.first {
            let pt = PDFCoordinateMapper.normalizedToPagePoint(x: first.x, y: first.y, on: page)
            let dest = PDFDestination(page: page, at: pt)
            pdfView.go(to: dest)
        } else {
            pdfView.go(to: page)
        }

        if preserveZoom {
            pdfView.autoScales = prevAuto
            if !prevAuto {
                pdfView.scaleFactor = prevScale
            }
        }
        overlayView.syncFrameToDocumentView()
        captureCenterAnchor()
        emitLocation()
        emitReadingAnchorIfChanged()
    }

    func next() throws {
        guard let doc = pdfView.document else { return }
        let cur = location().page
        if cur < doc.pageCount {
            try goTo(loc: Location(page: cur + 1, x: 0, y: 0, hasXY: false, quote: ""))
        }
    }

    func previous() throws {
        let cur = location().page
        if cur > 1 {
            try goTo(loc: Location(page: cur - 1, x: 0, y: 0, hasXY: false, quote: ""))
        }
    }

    func search(query: String) throws -> [SearchResult] {
        guard let doc = pdfView.document else { return [] }
        let trimmed = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return [] }
        let ocrHits = OCRSelectionEngine.search(query: trimmed, in: blocks)
        let ocrPages = Set(ocrHits.map(\.location.page))
        let nativeHits = PDFSearcher.search(in: doc, query: trimmed).filter { !ocrPages.contains($0.location.page) }
        return Array((ocrHits + nativeHits).prefix(100))
    }

    // MARK: - Theme & Zoom

    func setTheme(theme: ThemeConfig) {
        let prev = themeState.theme
        let visualChanged = prev.mode != theme.mode ||
            prev.darkContrast != theme.darkContrast ||
            prev.darkImageMode != theme.darkImageMode
        themeState.theme = theme
        applyBackgroundForCurrentTheme()

        if visualChanged, let doc = pdfView.document {
            let anchor = captureCurrentCenterAnchor() ?? rememberedAnchor
            let prevScale = pdfView.scaleFactor
            let prevAuto = pdfView.autoScales
            CATransaction.begin()
            CATransaction.setDisableActions(true)
            for i in 0..<doc.pageCount {
                if let tp = doc.page(at: i) as? ThemedPDFPage {
                    tp.themeState = themeState
                    tp.pageNumber1Based = i + 1
                }
            }
            pdfView.document = nil
            pdfView.document = doc
            pdfView.autoScales = prevAuto
            if !prevAuto { pdfView.scaleFactor = prevScale }
            if let anchor { restoreCenterAnchor(anchor) }
            installScrollBoundsObserver()
            CATransaction.commit()
            refreshDarkPaperProbe()
        }
        overlayView.syncFrameToDocumentView()
    }

    func setZoom(zoom: Double, fitWidth: Bool) {
        self.fitWidth = fitWidth
        let anchor = captureCurrentCenterAnchor() ?? rememberedAnchor
        if fitWidth {
            pdfView.autoScales = true
        } else {
            pdfView.autoScales = false
            let clamped = max(0.25, min(5.0, zoom > 0 ? zoom : 1.0))
            pdfView.scaleFactor = CGFloat(clamped)
        }
        if let anchor { restoreCenterAnchor(anchor) }
        overlayView.syncFrameToDocumentView()
        emitZoom(origin: "programmatic")
    }

    func currentZoom() -> Double { Double(pdfView.scaleFactor) }

    func captureSourceZoom() {
        guard savedSourceZoom == nil, bounds.width > 1 else { return }
        savedSourceZoom = SavedSourceZoom(
            width: bounds.width,
            scale: pdfView.scaleFactor,
            fitWidth: pdfView.autoScales || fitWidth,
            anchor: captureCurrentCenterAnchor() ?? rememberedAnchor
        )
    }

    func restoreSourceZoom(centerMode: String) -> Bool {
        guard let saved = savedSourceZoom, bounds.width > 1 else { return false }
        let targetAnchor: ViewportAnchor?
        switch centerMode {
        case "current": targetAnchor = captureCurrentCenterAnchor() ?? rememberedAnchor
        case "paragraph": targetAnchor = nil
        default: targetAnchor = saved.anchor
        }
        savedSourceZoom = nil
        fitWidth = saved.fitWidth
        suppressingZoomOrigin = "focus"
        defer { suppressingZoomOrigin = nil }
        if saved.fitWidth {
            pdfView.autoScales = true
        } else {
            pdfView.autoScales = false
            let ratio = bounds.width / max(1, saved.width)
            pdfView.scaleFactor = max(0.25, min(5.0, saved.scale * ratio))
        }
        emitZoom(origin: "focus")
        if let targetAnchor {
            restoreCenterAnchor(targetAnchor)
            overlayView.syncFrameToDocumentView()
            return true
        }
        overlayView.syncFrameToDocumentView()
        return false
    }

    func discardSourceZoom() { savedSourceZoom = nil }

    private func applyBackgroundForCurrentTheme() {
        let theme = themeState.theme
        switch theme.mode.lowercased() {
        case "sepia":
            pdfView.backgroundColor = NSColor(srgbRed: 0.92, green: 0.89, blue: 0.83, alpha: 1.0)
        case "dark":
            pdfView.backgroundColor = theme.darkContrast.lowercased() == "high"
                ? NSColor(white: 0.05, alpha: 1.0)
                : NSColor(srgbRed: 0.13, green: 0.12, blue: 0.13, alpha: 1.0)
        default:
            pdfView.backgroundColor = NSColor(white: 0.94, alpha: 1.0)
        }
    }

    private func refreshDarkPaperProbe() {
        guard let doc = pdfView.document else {
            overlayView.setDarkPaperPages([], darkUI: false)
            return
        }
        let theme = themeState.theme
        if theme.mode.lowercased() != "dark" {
            overlayView.setDarkPaperPages([], darkUI: false)
            return
        }
        var darkPages: Set<Int> = []
        var currentPageProbe: PaperProbeResult?
        let curPageNum = location().page
        for i in 0..<doc.pageCount {
            guard let page = doc.page(at: i) else { continue }
            let rects = themeState.cachedImageRects(for: page, pageNumber: i + 1)
            let probe = PDFDarkModeRenderer.probePaper(page: page, pageNumber: i + 1, theme: theme, imageRects: rects)
            if !probe.isLightPaper { darkPages.insert(i + 1) }
            if i + 1 == curPageNum { currentPageProbe = probe }
        }
        overlayView.setDarkPaperPages(darkPages, darkUI: true)
        if let probe = currentPageProbe {
            for cb in paperProbeListeners.values { cb(probe) }
        }
    }

    // MARK: - Selection, Blocks, Annotations & Pinned Cards

    func getSelection() -> Selection { currentSel }

    func clearSelection() {
        pdfView.clearSelection()
        overlayView.setOCRSelection(page: nil, rects: [])
        if currentSel.active {
            currentSel = SelectionExtractor.empty()
            emitSelection(currentSel)
        }
    }

    func setBlocks(blocks: [PDFBlock]) {
        self.blocks = blocks
        themeState.setBlocks(blocks)
        overlayView.setBlocks(blocks)
        rebuildFigureLinks()
        if themeState.theme.mode.lowercased() == "dark" {
            refreshDarkPaperProbe()
        }
        emitReadingAnchorIfChanged()
    }

    func setSearchBlocks(blockIDs: [String]) { overlayView.setSearchBlocks(blockIDs) }

    func setAnnotations(annotations: [Annotation]) {
        self.annotations = annotations
        overlayView.setAnnotations(annotations)
    }

    func setAlwaysShowCards(enabled: Bool, opacity: Double) {
        overlayView.setAlwaysShowCards(enabled: enabled, opacity: opacity > 0 ? opacity : 0.85)
    }

    // MARK: - Block Focus, Sentences, Citations & Vector Rendering

    func hoverBlock(blockID: String) {
        overlayView.setLinkedBlock(blockID.isEmpty ? nil : blockID)
    }

    func focusBlock(blockID: String, layout: String) throws {
        guard let doc = pdfView.document,
              let block = blocks.first(where: { $0.id == blockID }),
              block.page >= 1, block.page <= doc.pageCount,
              let page = doc.page(at: block.page - 1) else { return }

        let disp = PDFCoordinateMapper.displayedSize(of: page)
        let blockWidthPts = max(60.0, disp.width * block.bounds.width)
        let viewportW = max(120.0, Double(pdfView.bounds.width))
        let fillRatio = layout == "parallel" ? 0.88 : 0.78
        let targetScale = max(0.5, min(3.2, (viewportW * fillRatio) / blockWidthPts))

        suppressingZoomOrigin = "focus"
        defer { suppressingZoomOrigin = nil }
        fitWidth = false
        pdfView.autoScales = false
        pdfView.scaleFactor = CGFloat(targetScale)
        pdfView.go(to: page)

        restoreCenterAnchor(ViewportAnchor(
            pageIndex: block.page - 1,
            normCenterX: block.bounds.x + block.bounds.width * 0.5,
            normCenterY: block.bounds.y + block.bounds.height * 0.5
        ))
        overlayView.setFocusedBlock(block.id)
        overlayView.syncFrameToDocumentView()
        emitZoom(origin: "focus")
        emitLocation()
        emitReadingAnchorIfChanged()
    }

    func cancelBlockFocus() { overlayView.setFocusedBlock(nil) }

    func focusReference(loc: Location, text: String) -> Bool {
        guard let block = PDFBlockHitTester.referenceBlock(blocks: blocks, location: loc, text: text) else {
            return false
        }
        try? focusBlock(blockID: block.id, layout: "source")
        return true
    }

    func followBlock(anchor: ReadingAnchor) throws {
        guard let doc = pdfView.document,
              let block = blocks.first(where: { $0.id == anchor.blockID }),
              block.page >= 1, block.page <= doc.pageCount,
              let page = doc.page(at: block.page - 1) else { return }
        let clampedFrac = max(0.0, min(1.0, anchor.fraction))
        pdfView.go(to: page)
        restoreCenterAnchor(ViewportAnchor(
            pageIndex: block.page - 1,
            normCenterX: block.bounds.x + block.bounds.width * 0.5,
            normCenterY: block.bounds.y + block.bounds.height * clampedFrac
        ))
        overlayView.syncFrameToDocumentView()
        emitLocation()
    }

    func focusSentences(blockID: String, sentences: [String], scroll: Bool) {
        if blockID.isEmpty || sentences.isEmpty {
            overlayView.setSentenceHighlights(page: nil, rects: [])
            return
        }
        guard let doc = pdfView.document,
              let block = blocks.first(where: { $0.id == blockID }),
              block.page >= 1, block.page <= doc.pageCount,
              let page = doc.page(at: block.page - 1) else {
            overlayView.setSentenceHighlights(page: nil, rects: [])
            return
        }
        var allRects: [Rect] = []
        for s in sentences {
            allRects.append(contentsOf: PDFSentenceAligner.locateSentenceRects(on: page, block: block, sentence: s))
        }
        overlayView.setSentenceHighlights(page: allRects.isEmpty ? nil : block.page, rects: allRects)
        if scroll, let first = allRects.first {
            pdfView.go(to: page)
            restoreCenterAnchor(ViewportAnchor(
                pageIndex: block.page - 1,
                normCenterX: first.x + first.width * 0.5,
                normCenterY: first.y + first.height * 0.5
            ))
        }
    }

    func matchSentences(loc: Location, blockID: String, sentences: [String]) -> [Int] {
        guard let doc = pdfView.document, loc.page >= 1, loc.page <= doc.pageCount,
              let page = doc.page(at: loc.page - 1) else { return [] }
        let block = blocks.first(where: { $0.id == blockID })
        return PDFSentenceAligner.matchSentences(on: page, location: loc, block: block, sentences: sentences)
    }

    func resolveCitation(blockID: String, label: String) throws -> Location {
        guard let doc = pdfView.document else {
            throw NSError(domain: "Pdfkit", code: 7, userInfo: [NSLocalizedDescriptionKey: "No PDF loaded"])
        }
        guard let loc = PDFCitationAndFigureResolver.resolveCitation(in: doc, blocks: blocks, blockID: blockID, label: label) else {
            throw NSError(domain: "Pdfkit", code: 8, userInfo: [NSLocalizedDescriptionKey: "Citation \(label) not found"])
        }
        return loc
    }

    func previewLocation(loc: Location, width: Int) throws -> LinkPreview {
        guard let doc = pdfView.document else {
            throw NSError(domain: "Pdfkit", code: 9, userInfo: [NSLocalizedDescriptionKey: "No PDF loaded"])
        }
        return try PDFVectorRenderer.renderLocationPreview(doc: doc, loc: loc, width: width, theme: themeState.theme, blocks: blocks)
    }

    func renderBlockImage(blockID: String, width: Int) throws -> Data {
        guard let doc = pdfView.document,
              let block = blocks.first(where: { $0.id == blockID }),
              block.page >= 1, block.page <= doc.pageCount,
              let page = doc.page(at: block.page - 1) else {
            throw NSError(domain: "Pdfkit", code: 10, userInfo: [NSLocalizedDescriptionKey: "Block image unavailable"])
        }
        let (png, _) = try PDFVectorRenderer.renderCropPNG(
            page: page,
            pageNumber: block.page,
            normBounds: block.bounds,
            targetWidth: width > 0 ? width : 1200,
            theme: ThemeConfig(mode: "light", darkContrast: "soft", darkImageMode: "preserve", zoom: 1.0),
            blocks: blocks
        )
        return png
    }

    func exportPDF(outputPath: String, annotations: [Annotation], toc: [TOCItem], includeOutline: Bool) throws -> ExportResult {
        guard !currentFilePath.isEmpty else {
            throw NSError(domain: "Pdfkit", code: 13, userInfo: [NSLocalizedDescriptionKey: "No PDF currently open"])
        }
        return try PDFAnnotationExporter.export(
            srcPath: currentFilePath,
            outputPath: outputPath,
            annotations: annotations,
            toc: toc,
            includeOutline: includeOutline
        )
    }

    func flashLocation(loc: Location, quote: String) {
        guard let doc = pdfView.document, loc.page >= 1, loc.page <= doc.pageCount,
              let page = doc.page(at: loc.page - 1) else { return }
        var rects = loc.rects
        if rects.isEmpty {
            let needle = !loc.quote.isEmpty ? loc.quote : quote
            if !needle.isEmpty {
                rects = PDFSearcher.findQuoteRects(on: page, quote: needle)
            }
        }
        if rects.isEmpty, let block = PDFBlockHitTester.referenceBlock(blocks: blocks, location: loc, text: quote) {
            rects = [block.bounds]
        }
        overlayView.showFlash(location: loc, rects: rects)
    }

    // MARK: - Event Subscriptions

    func onLocation(f: @escaping @Sendable (Location, Double) -> Void) -> any Closer {
        let id = UUID(); locationListeners[id] = f
        return NativeCloser { [weak self] in MainActor.assumeIsolated { _ = self?.locationListeners.removeValue(forKey: id) } }
    }
    func onZoom(f: @escaping @Sendable (Double, Bool, String) -> Void) -> any Closer {
        let id = UUID(); zoomListeners[id] = f
        return NativeCloser { [weak self] in MainActor.assumeIsolated { _ = self?.zoomListeners.removeValue(forKey: id) } }
    }
    func onInternalLink(f: @escaping @Sendable (Location) -> Void) -> any Closer {
        let id = UUID(); internalLinkListeners[id] = f
        return NativeCloser { [weak self] in MainActor.assumeIsolated { _ = self?.internalLinkListeners.removeValue(forKey: id) } }
    }
    func onExternalLink(f: @escaping @Sendable (String) -> Void) -> any Closer {
        let id = UUID(); externalLinkListeners[id] = f
        return NativeCloser { [weak self] in MainActor.assumeIsolated { _ = self?.externalLinkListeners.removeValue(forKey: id) } }
    }
    func onSelection(f: @escaping @Sendable (Selection) -> Void) -> any Closer {
        let id = UUID(); selectionListeners[id] = f
        return NativeCloser { [weak self] in MainActor.assumeIsolated { _ = self?.selectionListeners.removeValue(forKey: id) } }
    }
    func onAnnotationClick(f: @escaping @Sendable (AnnotationTarget) -> Void) -> any Closer {
        let id = UUID(); annotationClickListeners[id] = f
        return NativeCloser { [weak self] in MainActor.assumeIsolated { _ = self?.annotationClickListeners.removeValue(forKey: id) } }
    }
    func onAnnotationHover(f: @escaping @Sendable (AnnotationTarget) -> Void) -> any Closer {
        let id = UUID(); annotationHoverListeners[id] = f
        return NativeCloser { [weak self] in MainActor.assumeIsolated { _ = self?.annotationHoverListeners.removeValue(forKey: id) } }
    }
    func onAnnotationCardChanged(f: @escaping @Sendable (String, AnnotationCard) -> Void) -> any Closer {
        let id = UUID(); cardChangedListeners[id] = f
        return NativeCloser { [weak self] in MainActor.assumeIsolated { _ = self?.cardChangedListeners.removeValue(forKey: id) } }
    }
    func onBlockHover(f: @escaping @Sendable (String) -> Void) -> any Closer {
        let id = UUID(); blockHoverListeners[id] = f
        return NativeCloser { [weak self] in MainActor.assumeIsolated { _ = self?.blockHoverListeners.removeValue(forKey: id) } }
    }
    func onBlockFocus(f: @escaping @Sendable (String) -> Void) -> any Closer {
        let id = UUID(); blockFocusListeners[id] = f
        return NativeCloser { [weak self] in MainActor.assumeIsolated { _ = self?.blockFocusListeners.removeValue(forKey: id) } }
    }
    func onBlockAction(f: @escaping @Sendable (String, String) -> Void) -> any Closer {
        let id = UUID(); blockActionListeners[id] = f
        return NativeCloser { [weak self] in MainActor.assumeIsolated { _ = self?.blockActionListeners.removeValue(forKey: id) } }
    }
    func onReadingAnchor(f: @escaping @Sendable (ReadingAnchor) -> Void) -> any Closer {
        let id = UUID(); readingAnchorListeners[id] = f
        return NativeCloser { [weak self] in MainActor.assumeIsolated { _ = self?.readingAnchorListeners.removeValue(forKey: id) } }
    }
    func onLinkPreview(f: @escaping @Sendable (LinkPreview) -> Void) -> any Closer {
        let id = UUID(); linkPreviewListeners[id] = f
        return NativeCloser { [weak self] in MainActor.assumeIsolated { _ = self?.linkPreviewListeners.removeValue(forKey: id) } }
    }
    func onPaperProbe(f: @escaping @Sendable (PaperProbeResult) -> Void) -> any Closer {
        let id = UUID(); paperProbeListeners[id] = f
        return NativeCloser { [weak self] in MainActor.assumeIsolated { _ = self?.paperProbeListeners.removeValue(forKey: id) } }
    }

    // MARK: - Internal Interaction Helpers

    private func rebuildFigureLinks() {
        figureLinksByPage.removeAll()
        guard let doc = pdfView.document, !blocks.isEmpty else {
            overlayView.setFigureLinks([:])
            return
        }
        for i in 0..<doc.pageCount {
            if let page = doc.page(at: i) {
                let hits = PDFCitationAndFigureResolver.findFigureLinks(on: page, pageNum: i + 1, blocks: blocks)
                if !hits.isEmpty { figureLinksByPage[i + 1] = hits }
            }
        }
        overlayView.setFigureLinks(figureLinksByPage)
    }

    private func syncNativeSelection() {
        guard let doc = pdfView.document, let pdfSel = pdfView.currentSelection,
              let page = pdfSel.pages.first else {
            if currentSel.active && !currentSel.fromOCR {
                currentSel = SelectionExtractor.empty()
                emitSelection(currentSel)
            }
            return
        }
        var extracted = SelectionExtractor.extract(from: pdfSel, in: doc)
        if extracted.active {
            extracted.anchor = SelectionExtractor.windowViewportAnchor(for: extracted.location.rects, on: page, in: pdfView, window: window)
            overlayView.setOCRSelection(page: nil, rects: [])
            currentSel = extracted
            emitSelection(extracted)
        } else if currentSel.active && !currentSel.fromOCR {
            currentSel = SelectionExtractor.empty()
            emitSelection(currentSel)
        }
    }

    private func expandDoubleClickSelectionToSentence() {
        guard let sel = pdfView.currentSelection,
              let page = sel.pages.first,
              let pageStr = page.string, !pageStr.isEmpty,
              sel.numberOfTextRanges(on: page) > 0 else { return }
        let firstRange = sel.range(at: 0, on: page)
        let expanded = SentenceExpander.expand(range: firstRange, in: pageStr)
        if expanded.length > firstRange.length, let newSel = page.selection(for: expanded) {
            pdfView.setCurrentSelection(newSel, animate: false)
            syncNativeSelection()
        }
    }

    private func handlePageClick(on page: PDFPage, norm: CGPoint) {
        guard let doc = pdfView.document else { return }
        let pageNum = doc.index(for: page) + 1

        if let figHit = (figureLinksByPage[pageNum] ?? []).first(where: {
            norm.x >= $0.rect.x - 0.005 && norm.x <= $0.rect.x + $0.rect.width + 0.005 &&
            norm.y >= $0.rect.y - 0.005 && norm.y <= $0.rect.y + $0.rect.height + 0.005
        }) {
            clearLinkPreview()
            emitInternalLink()
            emitBlockFocus(figHit.targetBlockID)
            return
        }

        let hits = AnnotationHitTester.hitTest(page: pageNum, nx: norm.x, ny: norm.y, annotations: annotations, blocks: blocks)
        if !hits.isEmpty {
            let anchor = SelectionExtractor.windowViewportAnchor(for: hits.first?.location.rects ?? [], on: page, in: pdfView, window: window)
            let target = AnnotationTarget(active: true, iDs: hits.map(\.id), anchor: anchor)
            for cb in annotationClickListeners.values { cb(target) }
            return
        } else {
            let empty = AnnotationTarget(active: false, iDs: [], anchor: SelectionAnchor(x: 0, top: 0, bottom: 0, first: 0))
            for cb in annotationClickListeners.values { cb(empty) }
        }

        if let block = PDFBlockHitTester.hitBlock(blocks: blocks, page: pageNum, nx: norm.x, ny: norm.y) {
            emitBlockFocus(block.id)
        }
    }

    private func handlePageHover(on page: PDFPage?, norm: CGPoint) {
        if overlayView.isPointerInBlockActions { return }
        guard let page, let doc = pdfView.document else {
            clearHoverStates()
            return
        }
        let pageNum = doc.index(for: page) + 1

        let pagePt = PDFCoordinateMapper.normalizedToPagePoint(x: norm.x, y: norm.y, on: page)
        if let ann = page.annotation(at: pagePt), ann.type == "Link" {
            let dest = (ann.action as? PDFActionGoTo)?.destination ?? ann.destination
            if let dest, let targetPage = dest.page {
                let targetLoc = PDFOutlineReader.locationFromDestination(dest, in: doc)
                let key = "link-\(pageNum)-\(Int(ann.bounds.minX))-\(Int(ann.bounds.minY))"
                if key != lastHoveredLinkKey {
                    lastHoveredLinkKey = key
                    if var preview = try? PDFVectorRenderer.renderLocationPreview(
                        doc: doc, loc: targetLoc, width: 640, label: "第 \(doc.index(for: targetPage) + 1) 页", theme: themeState.theme, blocks: blocks
                    ) {
                        let normAnn = PDFCoordinateMapper.pageRectToNormalized(ann.bounds, on: page)
                        preview.anchor = SelectionExtractor.windowViewportAnchor(for: [normAnn], on: page, in: pdfView, window: window)
                        emitLinkPreview(preview)
                    }
                }
            }
        } else if let figHit = (figureLinksByPage[pageNum] ?? []).first(where: {
            norm.x >= $0.rect.x - 0.005 && norm.x <= $0.rect.x + $0.rect.width + 0.005 &&
            norm.y >= $0.rect.y - 0.005 && norm.y <= $0.rect.y + $0.rect.height + 0.005
        }) {
            let key = "fig-\(figHit.targetBlockID)"
            if key != lastHoveredLinkKey, let targetBlock = blocks.first(where: { $0.id == figHit.targetBlockID }) {
                lastHoveredLinkKey = key
                let targetLoc = Location(page: targetBlock.page, x: targetBlock.bounds.x, y: targetBlock.bounds.y, hasXY: true, quote: targetBlock.caption, rects: [targetBlock.bounds])
                if var preview = try? PDFVectorRenderer.renderLocationPreview(
                    doc: doc, loc: targetLoc, width: 640, label: figHit.label, theme: themeState.theme, blocks: blocks
                ) {
                    preview.anchor = SelectionExtractor.windowViewportAnchor(for: [figHit.rect], on: page, in: pdfView, window: window)
                    emitLinkPreview(preview)
                }
            }
        } else {
            clearLinkPreview()
        }

        let hits = AnnotationHitTester.hitTest(page: pageNum, nx: norm.x, ny: norm.y, annotations: annotations, blocks: blocks)
        let ids = hits.map(\.id)
        if ids != lastHoveredAnnotationIDs {
            lastHoveredAnnotationIDs = ids
            if ids.isEmpty {
                let empty = AnnotationTarget(active: false, iDs: [], anchor: SelectionAnchor(x: 0, top: 0, bottom: 0, first: 0))
                for cb in annotationHoverListeners.values { cb(empty) }
            } else {
                let anchor = SelectionExtractor.windowViewportAnchor(for: hits.first?.location.rects ?? [], on: page, in: pdfView, window: window)
                let target = AnnotationTarget(active: true, iDs: ids, anchor: anchor)
                for cb in annotationHoverListeners.values { cb(target) }
            }
        }

        let hoveredBlock = PDFBlockHitTester.hitBlock(blocks: blocks, page: pageNum, nx: norm.x, ny: norm.y)?.id ?? ""
        if hoveredBlock != lastHoveredBlockID {
            lastHoveredBlockID = hoveredBlock
            overlayView.setHoveredBlock(hoveredBlock.isEmpty ? nil : hoveredBlock)
            for cb in blockHoverListeners.values { cb(hoveredBlock) }
        }
    }

    private func clearHoverStates() {
        if !lastHoveredAnnotationIDs.isEmpty {
            lastHoveredAnnotationIDs = []
            let empty = AnnotationTarget(active: false, iDs: [], anchor: SelectionAnchor(x: 0, top: 0, bottom: 0, first: 0))
            for cb in annotationHoverListeners.values { cb(empty) }
        }
        if !lastHoveredBlockID.isEmpty && !overlayView.isPointerInBlockActions {
            lastHoveredBlockID = ""
            overlayView.setHoveredBlock(nil)
            for cb in blockHoverListeners.values { cb("") }
        }
        clearLinkPreview()
    }

    private func clearLinkPreview() {
        if !lastHoveredLinkKey.isEmpty {
            lastHoveredLinkKey = ""
            emitLinkPreview(LinkPreview(
                active: false, page: 0, label: "",
                location: Location(page: 1, x: 0, y: 0, hasXY: false, quote: ""),
                anchor: SelectionAnchor(x: 0, top: 0, bottom: 0, first: 0),
                imagePNG: Data(), ratio: 1
            ))
        }
    }

    private func emitReadingAnchorIfChanged() {
        guard !blocks.isEmpty, let center = captureCurrentCenterAnchor() else { return }
        let pageNum = center.pageIndex + 1
        let pageBlocks = blocks.filter { $0.page == pageNum }
        guard !pageBlocks.isEmpty else { return }
        let target = pageBlocks.first { b in
            center.normCenterY >= b.bounds.y && center.normCenterY <= b.bounds.y + b.bounds.height
        } ?? pageBlocks.min { a, b in
            abs((a.bounds.y + a.bounds.height * 0.5) - center.normCenterY) <
            abs((b.bounds.y + b.bounds.height * 0.5) - center.normCenterY)
        }
        guard let block = target else { return }
        let frac = max(0, min(1, (center.normCenterY - block.bounds.y) / max(0.001, block.bounds.height)))
        let next = ReadingAnchor(blockID: block.id, fraction: frac)
        if let prev = lastEmittedAnchor, prev.blockID == next.blockID, abs(prev.fraction - next.fraction) < 0.05 { return }
        lastEmittedAnchor = next
        for cb in readingAnchorListeners.values { cb(next) }
    }

    private func captureCenterAnchor() {
        if let anchor = captureCurrentCenterAnchor() { rememberedAnchor = anchor }
    }

    private func captureCurrentCenterAnchor() -> ViewportAnchor? {
        guard let doc = pdfView.document else { return nil }
        let centerInView = CGPoint(x: pdfView.bounds.midX, y: pdfView.bounds.midY)
        guard let page = pdfView.page(for: centerInView, nearest: true) else { return nil }
        let pagePt = pdfView.convert(centerInView, to: page)
        let norm = PDFCoordinateMapper.pagePointToNormalized(pagePt, on: page)
        return ViewportAnchor(pageIndex: doc.index(for: page), normCenterX: norm.x, normCenterY: norm.y)
    }

    private func restoreCenterAnchor(_ anchor: ViewportAnchor) {
        guard let doc = pdfView.document,
              anchor.pageIndex >= 0, anchor.pageIndex < doc.pageCount,
              let page = doc.page(at: anchor.pageIndex),
              let docView = pdfView.documentView,
              let scrollView = docView.enclosingScrollView else { return }
        let pagePt = PDFCoordinateMapper.normalizedToPagePoint(x: anchor.normCenterX, y: anchor.normCenterY, on: page)
        let ptInPDFView = pdfView.convert(pagePt, from: page)
        let ptInDocView = docView.convert(ptInPDFView, from: pdfView)
        let clipBounds = scrollView.contentView.bounds
        let maxOriginX = max(0, docView.bounds.width - clipBounds.width)
        let maxOriginY = max(0, docView.bounds.height - clipBounds.height)
        let targetOrigin = CGPoint(
            x: max(0, min(maxOriginX, ptInDocView.x - clipBounds.width * 0.5)),
            y: max(0, min(maxOriginY, ptInDocView.y - clipBounds.height * 0.5))
        )
        scrollView.contentView.scroll(to: targetOrigin)
        scrollView.reflectScrolledClipView(scrollView.contentView)
        rememberedAnchor = anchor
    }

    private func emitLocation() {
        let count = max(1, pageCount())
        let loc = location()
        let pct = Double(loc.page) / Double(count)
        for cb in locationListeners.values { cb(loc, pct) }
    }
    private func emitZoom(origin: String) {
        let z = Double(pdfView.scaleFactor)
        let fw = pdfView.autoScales
        for cb in zoomListeners.values { cb(z, fw, origin) }
    }
    private func emitInternalLink() {
        let origin = location()
        for cb in internalLinkListeners.values { cb(origin) }
    }
    private func emitExternalLink(_ urlStr: String) {
        for cb in externalLinkListeners.values { cb(urlStr) }
    }
    private func emitSelection(_ sel: Selection) {
        for cb in selectionListeners.values { cb(sel) }
    }
    private func emitBlockFocus(_ id: String) {
        for cb in blockFocusListeners.values { cb(id) }
    }
    private func emitBlockAction(blockID: String, action: String) {
        for cb in blockActionListeners.values { cb(blockID, action) }
    }
    private func emitLinkPreview(_ preview: LinkPreview) {
        for cb in linkPreviewListeners.values { cb(preview) }
    }
}

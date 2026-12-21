import Foundation
import AppKit
import PDFKit

enum AnnotationColor {
    static func nsColor(hex: String, fallback: NSColor = .systemYellow) -> NSColor {
        let cleaned = hex.trimmingCharacters(in: .whitespacesAndNewlines).replacingOccurrences(of: "#", with: "")
        guard cleaned.count == 6, let value = UInt32(cleaned, radix: 16) else { return fallback }
        let r = CGFloat((value >> 16) & 0xFF) / 255.0
        let g = CGFloat((value >> 8) & 0xFF) / 255.0
        let b = CGFloat(value & 0xFF) / 255.0
        return NSColor(srgbRed: r, green: g, blue: b, alpha: 1.0)
    }
}

enum AnnotationHitTester {
    static func figureBlock(for ann: Annotation, blocks: [PDFBlock]) -> PDFBlock? {
        if !ann.figureBlockID.isEmpty {
            return blocks.first { $0.id == ann.figureBlockID && $0.isImage }
        }
        guard ann.location.rects.count == 1 else { return nil }
        let r = ann.location.rects[0]
        return blocks.first { b in
            b.page == ann.location.page && b.isImage &&
            abs(b.bounds.x - r.x) < 0.02 && abs(b.bounds.y - r.y) < 0.02 &&
            abs(b.bounds.width - r.width) < 0.02 && abs(b.bounds.height - r.height) < 0.02
        }
    }

    static func figureBadgeRect(for blockBounds: Rect) -> Rect {
        let size = 0.032
        return Rect(
            x: max(0, blockBounds.x + blockBounds.width - size - 0.006),
            y: max(0, blockBounds.y + 0.006),
            width: size,
            height: size * 0.78
        )
    }

    static func hitTest(page: Int, nx: Double, ny: Double, annotations: [Annotation], blocks: [PDFBlock]) -> [Annotation] {
        var hits: [Annotation] = []
        for ann in annotations where ann.location.page == page && ann.kind != "bookmark" {
            if let fig = figureBlock(for: ann, blocks: blocks) {
                let badge = figureBadgeRect(for: fig.bounds)
                if pointInRect(nx, ny, badge, pad: 0.008) { hits.append(ann) }
                continue
            }
            for r in ann.location.rects {
                if pointInRect(nx, ny, r, pad: 0.004) {
                    hits.append(ann)
                    break
                }
            }
        }
        return hits
    }

    private static func pointInRect(_ x: Double, _ y: Double, _ r: Rect, pad: Double) -> Bool {
        x >= r.x - pad && x <= r.x + r.width + pad &&
        y >= r.y - pad && y <= r.y + r.height + pad
    }
}

/// Native zero-occlusion pinned note card anchored directly inside `PDFView.documentView`.
/// Scrolls & zooms natively at compositor frame rate and never gets hidden behind PDFView.
@MainActor final class PinnedNoteCardView: NSView {
    let annotationID: String
    private var annotation: Annotation
    private var currentScale: CGFloat = 1.0
    private var anchorPointInDocView: CGPoint = .zero

    private let headerView = NSView(frame: .zero)
    private let titleLabel = NSTextField(labelWithString: "")
    private let bodyLabel = NSTextField(wrappingLabelWithString: "")
    private let resizeHandle = NSView(frame: .zero)

    private var dragStartMouse: CGPoint?
    private var dragStartOrigin: CGPoint = .zero
    private var resizing = false
    private var resizeStartSize: CGSize = .zero

    var onCardChanged: ((String, AnnotationCard) -> Void)?
    var onCardClicked: ((String, CGRect) -> Void)?

    init(annotation: Annotation) {
        self.annotationID = annotation.id
        self.annotation = annotation
        super.init(frame: NSRect(x: 0, y: 0, width: 196, height: 84))
        wantsLayer = true
        layer?.cornerRadius = 7
        layer?.borderWidth = 1
        layer?.shadowColor = NSColor.black.cgColor
        layer?.shadowOpacity = 0.14
        layer?.shadowRadius = 4
        layer?.shadowOffset = CGSize(width: 0, height: -2)

        headerView.wantsLayer = true
        addSubview(headerView)

        titleLabel.font = NSFont.systemFont(ofSize: 10.5, weight: .semibold)
        titleLabel.lineBreakMode = .byTruncatingTail
        headerView.addSubview(titleLabel)

        bodyLabel.font = NSFont.systemFont(ofSize: 11)
        bodyLabel.maximumNumberOfLines = 0
        bodyLabel.lineBreakMode = .byWordWrapping
        addSubview(bodyLabel)

        resizeHandle.wantsLayer = true
        resizeHandle.layer?.backgroundColor = NSColor.tertiaryLabelColor.withAlphaComponent(0.45).cgColor
        resizeHandle.layer?.cornerRadius = 2
        addSubview(resizeHandle)

        update(annotation: annotation, opacity: 0.85)
    }

    required init?(coder: NSCoder) { fatalError("not from a nib") }

    func update(annotation: Annotation, opacity: Double) {
        self.annotation = annotation
        let accent = AnnotationColor.nsColor(hex: annotation.color, fallback: .systemYellow)
        let alpha = CGFloat(max(0.2, min(1.0, opacity)))
        layer?.backgroundColor = NSColor.windowBackgroundColor.withAlphaComponent(alpha).cgColor
        layer?.borderColor = accent.withAlphaComponent(0.75).cgColor
        headerView.layer?.backgroundColor = accent.withAlphaComponent(0.22).cgColor
        titleLabel.stringValue = annotation.kind == "question" ? "提问" : "笔记"
        titleLabel.textColor = NSColor.labelColor
        bodyLabel.stringValue = annotation.note.isEmpty ? annotation.quote : annotation.note
        bodyLabel.textColor = NSColor.labelColor
        needsLayout = true
    }

    func place(anchorInDocView: CGPoint, scale: CGFloat) {
        self.anchorPointInDocView = anchorInDocView
        self.currentScale = max(0.25, scale)
        let card = annotation.card
        let unitW = card.width > 40 ? card.width : 196.0
        let unitH = card.height > 36 ? card.height : 84.0
        let offX = card.hasPageOffset ? card.pageX : 10.0
        let offY = card.hasPageOffset ? card.pageY : -12.0

        let w = CGFloat(unitW) * currentScale
        let h = CGFloat(unitH) * currentScale
        let isFlippedParent = superview?.isFlipped ?? false
        let x = anchorInDocView.x + CGFloat(offX) * currentScale
        let y = isFlippedParent
            ? anchorInDocView.y + CGFloat(offY) * currentScale
            : anchorInDocView.y - CGFloat(offY) * currentScale - h
        frame = NSRect(x: x, y: y, width: max(96, w), height: max(48, h))
        layoutSubviews()
    }

    private func layoutSubviews() {
        let w = bounds.width
        let h = bounds.height
        let headerH: CGFloat = min(22, max(16, 20 * currentScale))
        headerView.frame = NSRect(x: 0, y: h - headerH, width: w, height: headerH)
        titleLabel.frame = NSRect(x: 6, y: 2, width: max(20, w - 12), height: headerH - 4)
        bodyLabel.frame = NSRect(x: 7, y: 8, width: max(20, w - 14), height: max(12, h - headerH - 14))
        resizeHandle.frame = NSRect(x: w - 10, y: 2, width: 8, height: 8)
    }

    override func layout() {
        super.layout()
        layoutSubviews()
    }

    override func mouseDown(with event: NSEvent) {
        guard let parent = superview else { return }
        let local = convert(event.locationInWindow, from: nil)
        dragStartMouse = parent.convert(event.locationInWindow, from: nil)
        dragStartOrigin = frame.origin
        resizeStartSize = frame.size
        resizing = local.x >= bounds.width - 14 && local.y <= 14
    }

    override func mouseDragged(with event: NSEvent) {
        guard let parent = superview, let start = dragStartMouse else { return }
        let now = parent.convert(event.locationInWindow, from: nil)
        let dx = now.x - start.x
        let dy = now.y - start.y
        if resizing {
            let newW = max(110, resizeStartSize.width + dx)
            let newH = max(56, resizeStartSize.height - dy)
            let newY = dragStartOrigin.y + (resizeStartSize.height - newH)
            frame = NSRect(x: dragStartOrigin.x, y: newY, width: newW, height: newH)
            layoutSubviews()
        } else {
            frame.origin = CGPoint(x: dragStartOrigin.x + dx, y: dragStartOrigin.y + dy)
        }
    }

    override func mouseUp(with event: NSEvent) {
        defer {
            dragStartMouse = nil
            resizing = false
        }
        guard let parent = superview, let start = dragStartMouse else { return }
        let now = parent.convert(event.locationInWindow, from: nil)
        let dist = hypot(now.x - start.x, now.y - start.y)
        if dist < 3 {
            onCardClicked?(annotationID, frame)
            return
        }
        let scale = max(0.25, Double(currentScale))
        let isFlippedParent = parent.isFlipped
        let pageX = Double(frame.origin.x - anchorPointInDocView.x) / scale
        let pageY = isFlippedParent
            ? Double(frame.origin.y - anchorPointInDocView.y) / scale
            : Double(anchorPointInDocView.y - frame.maxY) / scale
        let updated = AnnotationCard(
            hasPageOffset: true,
            pageX: pageX,
            pageY: pageY,
            width: Double(frame.width) / scale,
            height: Double(frame.height) / scale
        )
        annotation.card = updated
        onCardChanged?(annotationID, updated)
    }
}

/// Native zero-occlusion floating block action pill bar hosted directly inside `PDFView.documentView`,
/// matching NeoRead's BlockActions toolbar so hover controls sit cleanly over the PDF page without
/// WKWebView z-order conflicts.
@MainActor final class NativeBlockActionsView: NSView {
    private var currentBlockID: String = ""
    private var currentIsImage: Bool = false
    private let stack = NSStackView()
    private var trackingAreaRef: NSTrackingArea?

    var isPointerInside: Bool = false
    var onAction: ((String, String) -> Void)?
    var onHoverChange: ((Bool) -> Void)?

    override init(frame: NSRect) {
        super.init(frame: frame)
        wantsLayer = true
        layer?.cornerRadius = 7
        layer?.borderWidth = 1
        layer?.borderColor = NSColor.separatorColor.withAlphaComponent(0.6).cgColor
        layer?.backgroundColor = NSColor.windowBackgroundColor.withAlphaComponent(0.95).cgColor
        layer?.shadowColor = NSColor.black.cgColor
        layer?.shadowOpacity = 0.14
        layer?.shadowRadius = 5
        layer?.shadowOffset = CGSize(width: 0, height: -2)

        stack.orientation = .horizontal
        stack.spacing = 4
        stack.edgeInsets = NSEdgeInsets(top: 3, left: 6, bottom: 3, right: 6)
        stack.translatesAutoresizingMaskIntoConstraints = false
        addSubview(stack)
        NSLayoutConstraint.activate([
            stack.leadingAnchor.constraint(equalTo: leadingAnchor),
            stack.trailingAnchor.constraint(equalTo: trailingAnchor),
            stack.topAnchor.constraint(equalTo: topAnchor),
            stack.bottomAnchor.constraint(equalTo: bottomAnchor),
        ])
        isHidden = true
    }

    required init?(coder: NSCoder) { fatalError("not from a nib") }

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let existing = trackingAreaRef { removeTrackingArea(existing) }
        let area = NSTrackingArea(
            rect: bounds,
            options: [.mouseEnteredAndExited, .activeInKeyWindow, .inVisibleRect],
            owner: self,
            userInfo: nil
        )
        addTrackingArea(area)
        trackingAreaRef = area
    }

    override func mouseEntered(with event: NSEvent) {
        isPointerInside = true
        onHoverChange?(true)
    }

    override func mouseExited(with event: NSEvent) {
        isPointerInside = false
        onHoverChange?(false)
    }

    func show(for block: PDFBlock, blockFrameInDocView: NSRect, docBounds: NSRect, darkMode: Bool) {
        if currentBlockID != block.id || currentIsImage != block.isImage {
            currentBlockID = block.id
            currentIsImage = block.isImage
            rebuildButtons(isImage: block.isImage)
        }
        layer?.backgroundColor = (darkMode
            ? NSColor(srgbRed: 0.18, green: 0.17, blue: 0.18, alpha: 0.96)
            : NSColor.windowBackgroundColor.withAlphaComponent(0.96)).cgColor

        let size = stack.fittingSize
        let barW = max(120, size.width)
        let barH = max(26, size.height)
        let isFlippedParent = superview?.isFlipped ?? false
        let rawX = blockFrameInDocView.maxX - barW
        let x = max(4, min(max(4, docBounds.width - barW - 4), rawX))
        let y = isFlippedParent
            ? max(4, blockFrameInDocView.minY - barH - 4)
            : min(max(4, docBounds.height - barH - 4), blockFrameInDocView.maxY + 4)
        frame = NSRect(x: x, y: y, width: barW, height: barH)
        isHidden = false
    }

    func hide() {
        isHidden = true
        isPointerInside = false
        currentBlockID = ""
    }

    private func rebuildButtons(isImage: Bool) {
        for v in stack.arrangedSubviews {
            stack.removeArrangedSubview(v)
            v.removeFromSuperview()
        }
        let defs: [(String, String)] = isImage
            ? [("原图", "preview"), ("附图表", "attach"), ("记笔记", "note"), ("复制", "copy")]
            : [("复制", "copy"), ("解释", "explain"), ("翻译", "translate"), ("记笔记", "note")]
        for (title, action) in defs {
            let btn = ActionButton(title: title, actionID: action) { [weak self] act in
                guard let self, !self.currentBlockID.isEmpty else { return }
                self.onAction?(self.currentBlockID, act)
            }
            stack.addArrangedSubview(btn)
        }
    }
}

@MainActor private final class ActionButton: NSButton {
    private let actionID: String
    private let handler: (String) -> Void

    init(title: String, actionID: String, handler: @escaping (String) -> Void) {
        self.actionID = actionID
        self.handler = handler
        super.init(frame: .zero)
        self.title = title
        self.bezelStyle = .recessed
        self.isBordered = false
        self.font = NSFont.systemFont(ofSize: 11, weight: .medium)
        self.contentTintColor = NSColor.labelColor
        self.target = self
        self.action = #selector(pressed)
    }

    required init?(coder: NSCoder) { fatalError("not from a nib") }

    @objc private func pressed() {
        handler(actionID)
    }
}

import AppKit
import Carbon.HIToolbox
import WebKit

// MARK: - ⌥Space 부르기 창(⑤, DESIGN 「Mac: ⌥Space 부르기 창」·「구현 세부」, 12/12)
//  - 창 틀·전역 단축키·초점·Touch ID는 이 앱이, 창 안은 웹 #/summon(web/src/Summon.tsx)이 그린다. 전용 창과 같은 저장소·같은 브리지(railpunch).
//  - 떠 있는 패널: 다른 앱의 초점을 빼앗지 않는 non-activating, 모든 Space, 폭 640, 마우스가 있는 화면 위쪽 3분의 1 가운데. 자리는 기억하지 않는다.
//  - 앱이 켜질 때 숨긴 채 미리 만든다(⌥Space에서 100ms 안에 보이게). 입력 글은 웹이 들고 있어 숨기기만 한다(보내면 웹이 비움).
//  - 웹 → 앱: summonClose · summonSize{height} · summonProgress{mode} · summonOpen{id,mode} · summonDecide{id} · summonSent{mode}
//  - 앱 → 웹: window.rpSummon.shown() (보일 때마다: 초점은 입력칸, 고름 풀기, 확인할 것·진행 새로 읽기)

/// 부르기 창 단축키(메뉴바 메뉴 「부르기 창 단축키」). 녹화 칸 대신 고르기 넷(⌥Space 기본, 끌 수 있음)
enum SummonKey: String, CaseIterable {
    case optSpace = "opt-space", ctrlOptSpace = "ctrl-opt-space", shiftOptSpace = "shift-opt-space", off

    var title: String {
        switch self {
        case .optSpace: "⌥Space"
        case .ctrlOptSpace: "⌃⌥Space"
        case .shiftOptSpace: "⇧⌥Space"
        case .off: String(localized: "끄기")
        }
    }
    /// Carbon 수식 키
    var carbonMods: UInt32 {
        switch self {
        case .optSpace: UInt32(optionKey)
        case .ctrlOptSpace: UInt32(controlKey | optionKey)
        case .shiftOptSpace: UInt32(shiftKey | optionKey)
        case .off: 0
        }
    }
    /// 메뉴 항목에 그릴 수식 키(메뉴가 열린 동안 눌러도 같은 일)
    var menuMods: NSEvent.ModifierFlags {
        switch self {
        case .optSpace: [.option]
        case .ctrlOptSpace: [.control, .option]
        case .shiftOptSpace: [.shift, .option]
        case .off: []
        }
    }
    static let defaultsKey = "summon.key"
    static var current: SummonKey {
        get { UserDefaults.standard.string(forKey: defaultsKey).flatMap(SummonKey.init(rawValue:)) ?? .optSpace }
        set { UserDefaults.standard.set(newValue.rawValue, forKey: defaultsKey) }
    }
}

/// 전역 단축키(Carbon RegisterEventHotKey: 손쉬운 사용 권한이 필요 없다). 다른 앱이 같은 키를 잡고 있으면 등록이 실패한다
@MainActor
final class HotKey {
    static let shared = HotKey()
    var onPress: (() -> Void)?
    /// 등록에 실패한 키(메뉴 맨 위 한 줄 「다른 앱이 … 키를 쓰고 있습니다 · 바꾸기」). 성공이거나 끄기면 nil
    private(set) var failed: SummonKey?
    /// 웹에 알리는 지금 단축키 글(window.rpHotkey): 「⌥Space」 꼴, 끄기·등록 실패면 ''(검토과 맞춤 12/12)
    var label: String { let k = SummonKey.current; return k == .off || failed != nil ? "" : k.title }
    private var ref: EventHotKeyRef?
    private var installed = false

    func apply(_ k: SummonKey) {
        if let ref { UnregisterEventHotKey(ref); self.ref = nil }
        failed = nil
        guard k != .off else { return }
        installHandler()
        var r: EventHotKeyRef?
        let id = EventHotKeyID(signature: OSType(0x5250_5355), id: 1)   // 'RPSU'
        let st = RegisterEventHotKey(UInt32(kVK_Space), k.carbonMods, id, GetApplicationEventTarget(), 0, &r)
        if st == noErr, let r { ref = r } else { failed = k }
    }

    /// 단축키를 바꾼 뒤: 등록하고 웹 화면들의 window.rpHotkey도 고친다
    func change(_ k: SummonKey) {
        apply(k)
        WebWindow.shared.refreshHotkey()
    }

    private func installHandler() {
        guard !installed else { return }
        installed = true
        var spec = EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: UInt32(kEventHotKeyPressed))
        InstallEventHandler(GetApplicationEventTarget(), { _, _, _ in
            DispatchQueue.main.async { MainActor.assumeIsolated { HotKey.shared.onPress?() } }
            return noErr
        }, 1, &spec, nil, nil)
    }
}

/// 키 창이 될 수 있는 떠 있는 패널(테두리 없는 패널은 기본으로 키 창이 되지 못한다)
final class SummonNSPanel: NSPanel {
    override var canBecomeKey: Bool { true }
    override var canBecomeMain: Bool { false }
    /// 앱이 앞에 있지 않아(non-activating) 메인 메뉴 단축키가 오지 않는다: ⌘W 닫기와 편집 단축키는 여기서
    override func performKeyEquivalent(with e: NSEvent) -> Bool {
        let mods = e.modifierFlags.intersection(.deviceIndependentFlagsMask)
        let k = e.charactersIgnoringModifiers?.lowercased() ?? ""
        if mods == .command {
            if k == "w" { MainActor.assumeIsolated { SummonPanel.shared.hide() }; return true }
            let edit: [String: Selector] = ["c": #selector(NSText.copy(_:)), "v": #selector(NSText.paste(_:)), "x": #selector(NSText.cut(_:)),
                                            "a": #selector(NSResponder.selectAll(_:)), "z": Selector(("undo:"))]
            if let sel = edit[k], NSApp.sendAction(sel, to: nil, from: self) { return true }
        }
        if mods == [.command, .shift], k == "z", NSApp.sendAction(Selector(("redo:")), to: nil, from: self) { return true }
        return super.performKeyEquivalent(with: e)
    }
    /// esc는 웹이 차례대로 처리한다(칩 닫기 → 고름 풀기 → 창 닫기). 패널 기본 닫기를 막는다
    override func cancelOperation(_ sender: Any?) {}
}

@MainActor
final class SummonPanel: NSObject, NSWindowDelegate, WKNavigationDelegate, WKUIDelegate {
    static let shared = SummonPanel()
    static let width: CGFloat = 640
    /// 창 이름(접근성, DESIGN 「접근성」). 웹 summon.windowName과 같은 말
    static var windowName: String { String(localized: "Railpunch 부르기") }

    /// 보냄(summonSent): 메뉴바 아이콘을 한 번 「일하는 중」으로
    var onSent: (() -> Void)?
    /// 중대 결정 「Touch ID로 허용」(summonDecide): 세션 id. 1.3.0 결정 허용과 같은 길(DecideControl.allow)
    var onDecide: ((String) -> Void)?

    private(set) var panel: SummonNSPanel?
    private(set) var web: WKWebView?
    private var height: CGFloat = 120
    private var anchorTop: CGFloat = 0
    private var hiding = false

    var isShown: Bool { panel?.isVisible == true && !hiding }

    /// 개발용 시험(-summontest)만: 정적 서버 주소
    static var testBase: URL?
    /// 이 화면 주소인지: 우리 화면(WebWindow.isOurs) 또는 개발용 시험 주소(같은 호스트·포트)
    static func isOurs(_ u: URL?) -> Bool {
        if WebWindow.isOurs(u) { return true }
        guard let u, let b = testBase else { return false }
        return u.scheme == b.scheme && u.host == b.host && u.port == b.port
    }
    /// 웹 화면 주소(토큰 없음): 같은 출처의 /#/summon
    static var url: URL {
        var c = URLComponents(url: testBase ?? Railpunch.web, resolvingAgainstBaseURL: false)!
        c.path = "/"
        c.query = nil
        c.fragment = "/summon"
        return c.url ?? Railpunch.web
    }

    /// 앱이 켜질 때: 숨긴 채 만들고 화면을 불러 둔다
    func prepare() {
        guard panel == nil else { return }
        let cfg = WebWindow.config("off")
        let w = WKWebView(frame: NSRect(x: 0, y: 0, width: Self.width, height: height), configuration: cfg)
        w.navigationDelegate = self
        w.uiDelegate = self
        w.allowsBackForwardNavigationGestures = false
        w.allowsMagnification = true   // 글자 크기는 웹 화면 확대(⌘+)를 따른다
        w.setValue(false, forKey: "drawsBackground")   // 모서리 밖은 비우고 바탕은 웹(ticket)이 칠한다
        w.setAccessibilityLabel(Self.windowName)
        web = w

        let p = SummonNSPanel(contentRect: NSRect(x: 0, y: 0, width: Self.width, height: height),
                              styleMask: [.nonactivatingPanel, .borderless, .fullSizeContentView],
                              backing: .buffered, defer: false)
        p.appearance = PaperTickets.preference.appearance
        p.isFloatingPanel = true
        p.level = .floating
        p.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .transient, .ignoresCycle]
        p.hidesOnDeactivate = false
        p.isReleasedWhenClosed = false
        p.isMovable = false   // 끌어 옮기지 않는다
        p.isOpaque = false
        p.backgroundColor = .clear
        p.hasShadow = true    // 시스템 기본 그림자
        p.animationBehavior = .none
        p.title = Self.windowName
        p.setAccessibilityLabel(Self.windowName)
        p.delegate = self

        let box = SummonFrameView(frame: NSRect(x: 0, y: 0, width: Self.width, height: height))
        w.frame = box.bounds
        w.autoresizingMask = [.width, .height]
        box.addSubview(w)
        p.contentView = box
        panel = p

        w.load(URLRequest(url: Self.url))
    }

    func toggle() { isShown ? hide() : show() }

    /// 부르기 창 단축키를 눌렀을 때(1.4.0, 사용자 12/13). 전용 창이 앞(앱이 맨 앞이고 전용 창이 키 창)이면 창 안 「새 요청」만 연다.
    /// 다른 앱을 쓸 때나 부르기 창이 키 창일 때는 지금처럼 열기·닫기. 웹에 함수가 없으면 부르기 창으로 돌아간다
    func hotkeyPressed() {
        guard WebWindow.shared.isFront else { toggle(); return }
        WebWindow.shared.newRequest { ok in if !ok { SummonPanel.shared.toggle() } }
    }

    /// 마우스 포인터가 있는 화면의 위쪽 3분의 1 가운데에 보인다
    func show(key: Bool = true) {
        prepare()
        guard let p = panel, let web else { return }
        hiding = false
        let screen = NSScreen.screens.first { NSMouseInRect(NSEvent.mouseLocation, $0.frame, false) } ?? NSScreen.main
        let v = screen?.visibleFrame ?? NSRect(x: 0, y: 0, width: 1440, height: 900)
        anchorTop = (v.maxY - v.height / 6 + 60).rounded()
        let target = frame(in: v)
        let still = NSWorkspace.shared.accessibilityDisplayShouldReduceMotion || !key   // 개발용 시험은 움직임 없이
        p.setFrame(still ? target : target.offsetBy(dx: 0, dy: -4), display: false)
        p.alphaValue = key ? (still ? 1 : 0) : 0   // 개발용 시험(key false)은 보이지 않게
        if key {
            p.makeKeyAndOrderFront(nil)   // non-activating: 다른 앱이 앞에 있는 채로 키 입력만 받는다
            p.makeFirstResponder(web)
        } else { p.orderFrontRegardless() }   // 개발용 시험: 사용자가 치던 키를 가져가지 않는다
        if !still {
            NSAnimationContext.runAnimationGroup { c in
                c.duration = 0.12
                p.animator().alphaValue = 1
                p.animator().setFrame(target, display: true)
            }
        }
        web.evaluateJavaScript("window.rpSummon && window.rpSummon.shown(); true", completionHandler: nil)
    }

    /// 닫기: esc·⌘W·⌥Space·창 밖 누르기·다른 앱으로 초점. 패널이 앱을 앞으로 가져오지 않으므로 초점은 원래 앱에 그대로 있다
    func hide() {
        guard let p = panel, p.isVisible, !hiding else { return }
        hiding = true
        if NSWorkspace.shared.accessibilityDisplayShouldReduceMotion {
            p.orderOut(nil); hiding = false; return
        }
        NSAnimationContext.runAnimationGroup({ c in
            c.duration = 0.12
            p.animator().alphaValue = 0
            p.animator().setFrame(p.frame.offsetBy(dx: 0, dy: 4), display: true)
        }, completionHandler: {
            MainActor.assumeIsolated {
                guard self.hiding else { return }
                p.orderOut(nil)
                p.alphaValue = 1
                self.hiding = false
            }
        })
    }

    /// 보이는 높이: 웹이 알려 준 높이, 화면 높이 60%까지(넘으면 웹의 확인할 것 칸이 스크롤). 위 끝은 그대로 두고 아래로 는다
    private func frame(in v: NSRect) -> NSRect {
        let h = max(44, min(height, (v.height * 0.6).rounded()))
        let top = min(anchorTop, v.maxY)
        return NSRect(x: (v.midX - Self.width / 2).rounded(), y: top - h, width: Self.width, height: h)
    }

    private func resize(_ h: CGFloat) {
        guard h.isFinite, h > 0, abs(h - height) >= 1 else { return }
        height = h
        guard let p = panel, p.isVisible, !hiding, let screen = p.screen ?? NSScreen.main else { return }
        p.setFrame(frame(in: screen.visibleFrame), display: true)
    }

    // MARK: 웹 → 앱

    func handle(_ type: String, _ body: [String: Any], from webView: WKWebView?) {
        guard let webView, webView === web else { return }   // 부르기 창 화면이 보낸 것만
        switch type {
        case "summonClose":
            hide()
        case "summonSize":
            if let n = body["height"] as? NSNumber { resize(CGFloat(truncating: n)) }
        case "summonSent":
            hide()
            onSent?()
        case "summonOpen":
            // 질문·비서 결정 「답하기」: 일반 → 그 세션 창. 이지(Feature.easyEnabled일 때만) → 전용 창 /?ask=<id>(웹 이지 화면이 한 번 읽고 지운 뒤 「확인할 것」의 그 줄로 초점, 검토과 맞춤 12/12)
            // 따로 네이티브 승인 창은 두지 않는다(DESIGN ⑤: Mac 창 안은 웹이 그림)
            guard let id = body["id"] as? String, WebWindow.validSessionId(id) else { return }
            hide()
            if Feature.easyEnabled && (body["mode"] as? String) == "easy" { WebWindow.shared.show(path: "/", query: "ask=\(id)") }
            else { WebWindow.shared.showSession(id) }
        case "summonProgress":
            // ⌘K 진행 보기: 일반 → 전용 창 대시보드(?view=dash). 이지(Feature.easyEnabled일 때만) → 전용 창 /(rp.mode=easy면 웹이 이지 화면을 그림, 처음 폭 1280)
            hide()
            WebWindow.shared.show(path: "/", query: Feature.easyEnabled && (body["mode"] as? String) == "easy" ? nil : "view=dash")
        case "summonTheme":
            guard let value = body["theme"] as? String, let theme = PaperTickets(rawValue: value) else { return }
            panel?.appearance = theme.appearance
            WebWindow.shared.syncBrightness(theme)
        case "summonDecide":
            guard let id = body["id"] as? String, WebWindow.validSessionId(id) else { return }
            onDecide?(id)   // 중대 결정(gate)만 온다(비서 결정은 summonOpen). Touch ID 창이 뜨면 패널은 키를 잃고 닫힌다(창 밖 누르기와 같은 규칙)
        default:
            break
        }
    }

    // MARK: 창

    /// 다른 앱으로 초점이 가거나 창 밖을 누르면 닫는다
    func windowDidResignKey(_ notification: Notification) { hide() }

    // MARK: 길 안내: 이 화면 안에서는 #/summon만. 다른 주소는 기본 브라우저로

    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
        guard let u = action.request.url else { return .cancel }
        if Self.isOurs(u) {
            if action.targetFrame?.isMainFrame == true { await WebWindow.shared.prepareSession(for: webView, at: u, summon: true) }
            return .allow
        }
        if action.navigationType == .linkActivated, ["http", "https"].contains(u.scheme ?? "") { WebWindow.external(u) }
        return .cancel
    }
    func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration, for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
        if let u = action.request.url, ["http", "https"].contains(u.scheme ?? "") { WebWindow.external(u) }
        return nil
    }
    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        WebWindow.shared.finishSessionLoad(for: webView, summon: true)
    }
    /// 서버가 아직 안 떴으면 3초 뒤 다시(숨긴 채라 막을 그리지 않는다)
    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        DispatchQueue.main.asyncAfter(deadline: .now() + 3) { [weak webView] in webView?.load(URLRequest(url: Self.url)) }
    }
}

/// 창 틀: 모서리 12 + 1px 테두리(steel-2). 밝게·어둡게는 패널 모양(웹 테마가 summonTheme으로 정함, 「시스템」이면 시스템)을 따른다
final class SummonFrameView: NSView {
    override init(frame: NSRect) {
        super.init(frame: frame)
        wantsLayer = true
        layer?.cornerRadius = 12
        layer?.masksToBounds = true
        layer?.borderWidth = 1
        autoresizingMask = [.width, .height]
    }
    required init?(coder: NSCoder) { fatalError() }
    override var wantsUpdateLayer: Bool { true }
    override func updateLayer() {
        let dark = effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
        let c = PaperTickets.ticket(dark: dark)
        layer?.borderColor = c.border.cgColor
        layer?.backgroundColor = c.fill.cgColor   // 웹이 그리기 전 번쩍임 막기
    }

}

// MARK: - 개발용 시험(-summontest <png> <정적 서버 주소>): 메뉴바 칸·알림·단축키 없이 패널만 띄워 상태를 적고 그림을 남긴 뒤 끝낸다.
// 키 초점을 가져가지 않고(orderFrontRegardless), 투명도 0으로 띄운다(화면에 보이지 않게). 그림은 웹 화면 스냅숏에 패널과 같은 틀(모서리 12·1px steel-2)을 입힌 것.
@MainActor
enum SummonTest {
    static var args: (out: URL, base: URL)? {
        let a = ProcessInfo.processInfo.arguments
        guard let i = a.firstIndex(of: "-summontest"), i + 2 < a.count, let base = URL(string: a[i + 2]), WebWindow.isLoopback(base) else { return nil }
        return (URL(fileURLWithPath: a[i + 1]), base)
    }

    static func run(out: URL, base: URL, dark: Bool) {
        NSApp.setActivationPolicy(.accessory)
        NSApp.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        SummonPanel.testBase = base
        SummonPanel.shared.prepare()
        DispatchQueue.main.asyncAfter(deadline: .now() + 2.5) {
            MainActor.assumeIsolated {
                SummonPanel.shared.show(key: false)
                DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) { MainActor.assumeIsolated { finish(out) } }
            }
        }
    }

    private static func finish(_ out: URL) {
        guard let s = SummonPanel.shared.panel, let web = SummonPanel.shared.web else { exit(2) }
        let info: [String: Any] = [
            "frame": NSStringFromRect(s.frame), "screen": NSStringFromRect(s.screen?.visibleFrame ?? .zero),
            "level": s.level.rawValue, "nonactivating": s.styleMask.contains(.nonactivatingPanel), "canBecomeKey": s.canBecomeKey,
            "allSpaces": s.collectionBehavior.contains(.canJoinAllSpaces), "fullScreenAux": s.collectionBehavior.contains(.fullScreenAuxiliary),
            "hidesOnDeactivate": s.hidesOnDeactivate, "movable": s.isMovable, "url": web.url?.absoluteString ?? "",
        ]
        if let j = try? JSONSerialization.data(withJSONObject: info, options: [.prettyPrinted, .sortedKeys]) { try? j.write(to: out.deletingPathExtension().appendingPathExtension("json")) }
        let cfg = WKSnapshotConfiguration()
        web.takeSnapshot(with: cfg) { img, _ in
            MainActor.assumeIsolated {
                guard let img else { exit(3) }
                let size = s.frame.size
                let pic = NSImage(size: size, flipped: false) { r in
                    let path = NSBezierPath(roundedRect: r.insetBy(dx: 0.5, dy: 0.5), xRadius: 12, yRadius: 12)
                    NSGraphicsContext.saveGraphicsState(); path.addClip(); img.draw(in: r); NSGraphicsContext.restoreGraphicsState()
                    let dark = s.effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
                    PaperTickets.ticket(dark: dark).border.setStroke()
                    path.lineWidth = 1; path.stroke()
                    return true
                }
                if let tiff = pic.tiffRepresentation, let rep = NSBitmapImageRep(data: tiff), let png = rep.representation(using: .png, properties: [:]) { try? png.write(to: out) }
                exit(0)
            }
        }
    }
}

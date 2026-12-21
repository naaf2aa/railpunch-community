import AppKit
import WebKit

// MARK: - 서버를 기다리는 막(T1b, 12/8): 창이 서버에 아직 못 붙었을 때(didFailProvisionalNavigation) 회색 한 줄 대신
//  화면 전체를 흐리게 덮고 「Railpunch를 시작하는 중…」을 띄운 채 /api/health를 1초마다 묻는다. 붙으면 원래 가려던 주소(/?welcome=1 등)를 다시 연다.
//  30초가 넘으면 「서버를 시작하지 못했습니다」 + [다시 시도] + 도움말 링크. 막은 클릭을 받지 않는다(밑의 빈 화면을 누를 수 없게).

/// 막 문구(검토 12/8). 웹과 같은 7개 언어, 맥 시스템 언어 순서로 고른다(웹 설정은 서버에 붙기 전이라 못 읽는다)
private struct CoverText { let waiting, failed, detail, retry, help: String }
private let coverTexts: [String: CoverText] = [
    "ko": CoverText(waiting: "Railpunch를 시작하는 중…", failed: "서버를 시작하지 못했습니다",
                    detail: "Railpunch 서버가 30초 안에 켜지지 않았습니다. 다시 시도해도 같으면 앱을 끝냈다가 다시 열고, 그래도 안 되면 Mac을 다시 시작해 주세요.",
                    retry: "다시 시도", help: "도움말"),
    "en": CoverText(waiting: "Starting Railpunch…", failed: "Couldn’t start the server",
                    detail: "The Railpunch server didn’t start within 30 seconds. If retrying doesn’t help, quit and reopen the app. If that still doesn’t work, restart your Mac.",
                    retry: "Try Again", help: "Help"),
    "ja": CoverText(waiting: "Railpunch を起動しています…", failed: "サーバーを起動できませんでした",
                    detail: "Railpunch サーバーが 30 秒以内に起動しませんでした。再試行しても変わらない場合は、アプリを終了してから開き直してください。それでも直らない場合は Mac を再起動してください。",
                    retry: "再試行", help: "ヘルプ"),
    "zh-Hans": CoverText(waiting: "正在启动 Railpunch…", failed: "无法启动服务器",
                         detail: "Railpunch 服务器未在 30 秒内启动。如果重试后仍然如此，请退出并重新打开应用；如果还是不行，请重新启动 Mac。",
                         retry: "重试", help: "帮助"),
    "zh-Hant": CoverText(waiting: "正在啟動 Railpunch…", failed: "無法啟動伺服器",
                         detail: "Railpunch 伺服器未在 30 秒內啟動。如果重試後仍然如此，請結束並重新打開 App；如果還是不行，請重新啟動 Mac。",
                         retry: "重試", help: "說明"),
    "es": CoverText(waiting: "Iniciando Railpunch…", failed: "No se pudo iniciar el servidor",
                    detail: "El servidor de Railpunch no se inició en 30 segundos. Si al reintentar sigue igual, cierra la app y vuelve a abrirla. Si aun así no funciona, reinicia el Mac.",
                    retry: "Reintentar", help: "Ayuda"),
    "fr": CoverText(waiting: "Démarrage de Railpunch…", failed: "Impossible de démarrer le serveur",
                    detail: "Le serveur Railpunch ne s’est pas lancé en 30 secondes. Si réessayer ne change rien, quittez puis rouvrez l’app. Si cela ne suffit pas, redémarrez votre Mac.",
                    retry: "Réessayer", help: "Aide"),
]
private func coverLang(_ prefs: [String] = Locale.preferredLanguages) -> CoverText {
    for p in prefs {
        let l = p.lowercased()
        if l.hasPrefix("zh") {
            return coverTexts[(l.contains("hant") || l.contains("-tw") || l.contains("-hk") || l.contains("-mo")) ? "zh-Hant" : "zh-Hans"]!
        }
        if let t = coverTexts[String(l.prefix(2))] { return t }
    }
    return coverTexts["en"]!
}

@MainActor
final class LoadingCover: NSVisualEffectView {
    static let limit: TimeInterval = 30
    static let help = URL(string: "https://railpun.ch/support.html")!

    /// 붙은 뒤 다시 열 주소
    private(set) var target: URL
    private weak var web: WKWebView?
    private var started = Date()
    private var poll: Task<Void, Never>?
    private let text = coverLang()

    private let spinner = NSProgressIndicator()
    private let title = NSTextField(labelWithString: "")
    private let detail = NSTextField(wrappingLabelWithString: "")
    private let retry = NSButton(title: "", target: nil, action: nil)
    private let helpLink = NSButton(title: "", target: nil, action: nil)

    init(over web: WKWebView, target: URL) {
        self.target = target
        self.web = web
        super.init(frame: web.bounds)
        autoresizingMask = [.width, .height]
        material = .fullScreenUI
        blendingMode = .withinWindow
        state = .active

        spinner.style = .spinning
        spinner.controlSize = .regular
        title.font = .systemFont(ofSize: 15, weight: .medium)
        title.textColor = .labelColor
        title.alignment = .center
        detail.font = .systemFont(ofSize: 13)
        detail.textColor = .secondaryLabelColor
        detail.alignment = .center
        detail.preferredMaxLayoutWidth = 340
        retry.bezelStyle = .rounded
        retry.title = text.retry
        retry.target = self
        retry.action = #selector(tapRetry)
        retry.keyEquivalent = "\r"   // 되돌릴 수 없는 동작이 아니라 Return 기본 단추
        helpLink.isBordered = false
        helpLink.contentTintColor = .linkColor
        helpLink.attributedTitle = NSAttributedString(string: text.help, attributes: [.foregroundColor: NSColor.linkColor, .font: NSFont.systemFont(ofSize: 13)])
        helpLink.target = self
        helpLink.action = #selector(tapHelp)

        let stack = NSStackView(views: [spinner, title, detail, retry, helpLink])
        stack.orientation = .vertical
        stack.alignment = .centerX
        stack.spacing = 10
        stack.setCustomSpacing(16, after: detail)
        stack.translatesAutoresizingMaskIntoConstraints = false
        addSubview(stack)
        NSLayoutConstraint.activate([
            stack.centerXAnchor.constraint(equalTo: centerXAnchor),
            stack.centerYAnchor.constraint(equalTo: centerYAnchor),
            stack.widthAnchor.constraint(lessThanOrEqualToConstant: 360),
        ])
        setAccessibilityRole(.group)
        showWaiting()
    }

    required init?(coder: NSCoder) { fatalError() }

    // 누를 수 없음: 막 위의 단추만 받고 나머지 클릭·스크롤은 여기서 삼킨다
    override func hitTest(_ point: NSPoint) -> NSView? {
        let v = super.hitTest(point)
        if let v, v !== self, v.isDescendant(of: self), v is NSButton { return v }
        return frame.contains(point) ? self : nil
    }
    override func mouseDown(with event: NSEvent) {}
    override func rightMouseDown(with event: NSEvent) {}
    override func scrollWheel(with event: NSEvent) {}

    // 키: 막이 있는 동안 밑의 웹뷰로 글자가 가지 않게 막이 받는다. 실패 화면에서는 Return = [다시 시도]
    // (첫 응답자가 웹뷰면 Return을 웹뷰가 먹어 기본 단추가 안 눌리므로 막이 직접 받는다)
    override var acceptsFirstResponder: Bool { true }
    override func keyDown(with event: NSEvent) {
        if !retry.isHidden, event.keyCode == 36 || event.keyCode == 76 { retry.performClick(nil) }
    }

    private func showWaiting() {
        spinner.isHidden = false
        spinner.startAnimation(nil)
        title.stringValue = text.waiting
        detail.isHidden = true
        retry.isHidden = true
        helpLink.isHidden = true
        setAccessibilityLabel(text.waiting)
    }

    private func showFailed() {
        spinner.stopAnimation(nil)
        spinner.isHidden = true
        title.stringValue = text.failed
        detail.stringValue = text.detail
        detail.isHidden = false
        retry.isHidden = false
        helpLink.isHidden = false
        setAccessibilityLabel(text.failed)
        window?.makeFirstResponder(self)
    }

    /// 기다리기 시작(이미 기다리는 중이면 시작 시각은 그대로 — 다시 실패해도 30초가 늘어나지 않게)
    func wait(for target: URL, restart: Bool = false) {
        self.target = target
        if restart { started = Date(); showWaiting() }
        guard poll == nil else { return }
        poll = Task { [weak self] in await self?.loop() }
    }

    private func loop() async {
        let url = Railpunch.web.appendingPathComponent("api/health")
        let cfg = URLSessionConfiguration.ephemeral
        cfg.timeoutIntervalForRequest = 2
        cfg.requestCachePolicy = .reloadIgnoringLocalCacheData
        let session = URLSession(configuration: cfg)
        defer { session.invalidateAndCancel() }
        while !Task.isCancelled {
            if let (_, r) = try? await session.data(from: url), (r as? HTTPURLResponse)?.statusCode == 200 {
                poll = nil
                web?.load(URLRequest(url: target))   // 막은 그 화면이 다 그려지면(didFinish) 걷는다
                return
            }
            if Date().timeIntervalSince(started) >= Self.limit {
                poll = nil
                showFailed()
                return
            }
            try? await Task.sleep(for: .seconds(1))
        }
    }

    func stop() {
        poll?.cancel()
        poll = nil
        let win = window, wasFirst = win?.firstResponder === self
        removeFromSuperview()
        if wasFirst, let web { win?.makeFirstResponder(web) }
    }

    @objc private func tapRetry() { wait(for: target, restart: true) }
    @objc private func tapHelp() { WebWindow.external(Self.help) }
}

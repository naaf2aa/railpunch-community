import AppKit
import WebKit
import UserNotifications

// MARK: - 전용 창(M2, 12/5 사용자 결정): 브라우저 탭 대신 Railpunch 웹 화면을 이 앱의 창(WKWebView)으로 띄운다.
//  - 창이 열려 있으면 독·⌘Tab에 보이고(.regular), 닫으면 독에서 사라지고(.accessory) 메뉴바는 그대로.
//  - 인증: 앱이 /api/login으로 받은 세션을 WebView 문서 시작 시 저장한다. 주 토큰은 앱 메모리에서만 쓴다.
//  - 다른 호스트로 가는 링크·새 창(target=_blank)은 기본 브라우저로.

@MainActor
final class WebWindow: NSObject, NSWindowDelegate, WKNavigationDelegate, WKUIDelegate, WKDownloadDelegate {
    static let shared = WebWindow()

    private var window: NSWindow?
    private var web: WKWebView?
    /// 휴대폰 연결 작은 창(M11): 전용 창과 같은 저장소(세션 로그인)·같은 길 안내 규칙. 하나만 두고 다시 부르면 앞으로
    private var pairWindow: NSWindow?
    private var pairWeb: WKWebView?
    static let pairQuery = "pair=1"   // 웹 W55 짝 맺기 전용 화면(같은 출처 /?pair=1)
    /// 엔진룸 설정 새 창(1.4.1 객실 「자세한 설정」, 웹 {type:'openSettings'}): 하나만 두고 다시 부르면 앞으로. 짝 창과 같은 저장소·같은 길 안내·같은 브리지
    private var settingsWindow: NSWindow?
    private var settingsWeb: WKWebView?
    static let settingsQuery = "settingswin=1"   // 웹은 /?settingswin=1이면 엔진룸 설정만 그린다(?settings=<칸>은 W57 「설정의 그 칸 열기」라 따로)
    /// 세션 새 창(M12, 웹 W61): 세션 id마다 창 하나(/?session=<id>). 전용 창·짝 창과 같은 저장소·같은 길 안내·같은 브리지
    private struct SessionWin { let window: NSWindow; let web: WKWebView; let title: NSKeyValueObservation }
    private var sessionWins: [String: SessionWin] = [:]
    static let sessionFrame = "RailpunchSession"   // 세션 창 공통 크기·위치(세션마다 따로 두지 않는다)
    private var downloads: [ObjectIdentifier: URL] = [:]
    private var selfChecked = false
    fileprivate var popups = Set<PopupCatcher>()   // 빈 새 창 임시 보관(M7c)
    /// 서버를 기다리는 막(T1b): 웹뷰마다 하나
    private var covers: [ObjectIdentifier: LoadingCover] = [:]
    /// 웹에 알려 줄 Mac 알림 권한(M5, 웹 W46과 짝): "on"(허락·임시 허락) | "off". 다른 정보는 넣지 않는다
    private var notify = "off"

    var isOpen: Bool { window?.isVisible == true }
    /// 사용자가 지금 전용 창을 보고 있는지(앱이 맨 앞이고 창이 key) — 그동안은 웹이 효과음을 낸다(M6)
    /// 세션 새 창(M12)은 넣지 않는다: 웹이 단독 창에서는 효과음을 내지 않으므로(W61) 그때는 메뉴바 알림이 소리를 낸다
    var isFront: Bool { NSApp.isActive && window?.isKeyWindow == true }

    /// 지금 맨 앞(key) 창의 웹뷰. 없으면 전용 창
    private var keyWeb: WKWebView? {
        if NSApp.keyWindow === pairWindow { return pairWeb }
        if NSApp.keyWindow === settingsWindow { return settingsWeb }
        if let s = sessionWins.values.first(where: { $0.window === NSApp.keyWindow }) { return s.web }
        return web
    }
    // Finder의 파일 URL은 WKWebView에서 파일 아이콘이나 이름만 넘어오기도 한다.
    // 실제 메뉴 동작에서만 읽고, 원래 창의 로컬 터미널이 처리하지 않으면 표준 붙여넣기에 맡긴다.
    @objc func pasteFromMenu(_ sender: Any?) {
        let paste = #selector(NSText.paste(_:))
        let board = NSPasteboard.general
        let stamp = board.changeCount
        guard let view = keyWeb, let win = view.window, win.isKeyWindow,
              Self.isOurs(view.url), let responder = win.firstResponder as? NSView,
              responder === view || responder.isDescendant(of: view),
              let urls = board.readObjects(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]) as? [URL],
              !urls.isEmpty, urls.allSatisfy({ $0.isFileURL }) else {
            NSApp.sendAction(paste, to: nil, from: sender)
            return
        }
        let paths = urls.map { $0.path(percentEncoded: false) }
        let script = """
        const input = document.activeElement;
        if (location.origin !== origin || !input?.matches('textarea.xterm-helper-textarea')) return false;
        return !input.dispatchEvent(new CustomEvent('rpFinderPaste', { detail: paths, cancelable: true }));
        """
        guard let url = view.url, let host = url.host, let port = url.port else { return }
        view.callAsyncJavaScript(script, arguments: ["paths": paths, "origin": "http://\(host):\(port)"], in: nil, in: .page) { [weak win, weak responder] result in
            if case .success(let used) = result, (used as? Bool) == true { return }
            guard let win, let responder, win.isKeyWindow, win.firstResponder === responder,
                  NSPasteboard.general.changeCount == stamp else { return }
            NSApp.sendAction(paste, to: nil, from: nil)
        }
    }

    private var allWebs: [WKWebView] { [web, pairWeb, settingsWeb].compactMap { $0 } + sessionWins.values.map(\.web) }

    /// 창을 연다(없으면 만든다). ticket을 주면 그 티켓을 연 화면으로.
    func show(ticket: String? = nil, path: String? = nil, query: String? = nil) {
        let wasAccessory = NSApp.activationPolicy() != .regular
        NSApp.setActivationPolicy(.regular)
        if window == nil { make() }
        refreshNotify()
        Task {
            if ticket != nil || path != nil || web?.url == nil { web?.load(URLRequest(url: Self.url(ticket: ticket, path: path, query: query))) }
            else if let u = web?.url, let clean = Self.withoutKeylog(u) { web?.load(URLRequest(url: clean)) }   // 닫았다 다시 열 때 키 기록 칸은 남기지 않는다(1.1.4)
            await waitForInitialTheme()
            window?.makeKeyAndOrderFront(nil)
            NSApp.activate(ignoringOtherApps: true)
            if wasAccessory {
                // 메뉴바 전용에서 막 바뀐 직후의 첫 활성화는 키 입력(입력기)이 창에 덜 붙는다. 독을 거쳐 한 번 더 활성화한다
                try? await Task.sleep(for: .milliseconds(150))
                NSRunningApplication.runningApplications(withBundleIdentifier: "com.apple.dock").first?.activate()
                try? await Task.sleep(for: .milliseconds(150))
                NSApp.activate(ignoringOtherApps: true)
                window?.makeKeyAndOrderFront(nil)
            }
            if let web { window?.makeFirstResponder(web) }
        }
    }

    /// ⌘R: 서버를 기다리는 중이면(막이 있으면) 다시 시도, 아니면 다시 불러오기
    func reload() {
        guard let w = keyWeb else { return }
        if let c = covers[ObjectIdentifier(w)] { c.wait(for: c.target, restart: true) } else { w.reload() }
    }

    /// 휴대폰 연결(짝 맺기 QR·6자리 번호·승인)을 작은 창으로. 이미 있으면 앞으로만(다시 불러오지 않음 — 보이던 번호가 바뀌지 않게)
    func showPair() {
        NSApp.setActivationPolicy(.regular)
        if pairWindow == nil {
            let w = WKWebView(frame: .zero, configuration: Self.config(notify))
            w.navigationDelegate = self
            w.uiDelegate = self
            w.allowsBackForwardNavigationGestures = false
            pairWeb = w
            let win = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 420, height: 640),
                               styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
            win.title = String(localized: "휴대폰 연결")
            win.minSize = NSSize(width: 360, height: 520)
            win.isReleasedWhenClosed = false
            win.contentView = w
            win.delegate = self
            applyPaper(to: w)
            win.center()
            win.setFrameAutosaveName("RailpunchPair")
            pairWindow = win
        }
        Task {
            if pairWeb?.url == nil { pairWeb?.load(URLRequest(url: Self.url(path: "/", query: Self.pairQuery))) }
            await waitForInitialTheme()
            pairWindow?.makeKeyAndOrderFront(nil)
            NSApp.activate(ignoringOtherApps: true)
            if let pairWeb { pairWindow?.makeFirstResponder(pairWeb) }
        }
    }

    /// 엔진룸 설정을 새 창으로(1.4.1, 객실 설정의 「자세한 설정」). 이미 있으면 앞으로만(다시 불러오지 않음 — 고치던 칸이 그대로)
    func showSettings() {
        NSApp.setActivationPolicy(.regular)
        if settingsWindow == nil {
            let w = WKWebView(frame: .zero, configuration: Self.config(notify))
            w.navigationDelegate = self
            w.uiDelegate = self
            w.allowsBackForwardNavigationGestures = false
            settingsWeb = w
            let win = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 880, height: 720),
                               styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
            win.title = String(localized: "설정")
            win.minSize = NSSize(width: 480, height: 520)
            win.isReleasedWhenClosed = false
            win.contentView = w
            win.delegate = self
            applyPaper(to: w)
            win.center()
            win.setFrameAutosaveName("RailpunchSettings")
            settingsWindow = win
        }
        Task {
            if settingsWeb?.url == nil { settingsWeb?.load(URLRequest(url: Self.url(path: "/", query: Self.settingsQuery))) }
            await waitForInitialTheme()
            settingsWindow?.makeKeyAndOrderFront(nil)
            NSApp.activate(ignoringOtherApps: true)
            if let settingsWeb { settingsWindow?.makeFirstResponder(settingsWeb) }
        }
    }

    /// 세션 id: 글자(한글 머리 번호 「기-03」 포함)·숫자·「-」 1~40자만(그 밖은 무시). /·.·공백·제어·&·=·#·%는 받지 않는다.
    /// 주소에는 URLComponents.query가 퍼센트 인코딩해서 넣는다(1.2.0, 검토: 프로젝트 글자가 한글이면 openSession·raiseSession이 걸리던 것)
    static func validSessionId(_ id: String) -> Bool {
        !id.isEmpty && id.count <= 40 && id.unicodeScalars.allSatisfy { CharacterSet.letters.contains($0) || CharacterSet.decimalDigits.contains($0) || $0 == "-" }
    }

    /// 이미 따로 열린 세션 창을 앞으로(1.2.0 「있는 세션에 보내기」). 없거나 id가 틀리면 아무것도 하지 않는다
    func raiseSession(_ id: String) {
        guard Self.validSessionId(id), let s = sessionWins[id] else { return }
        NSApp.setActivationPolicy(.regular)
        s.window.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        s.window.makeFirstResponder(s.web)
    }

    /// 세션 하나를 새 창으로(M12). 이미 열려 있으면 앞으로만(다시 불러오지 않음 — 쓰던 입력·스크롤이 그대로)
    func showSession(_ id: String) {
        guard Self.validSessionId(id) else { return }
        NSApp.setActivationPolicy(.regular)
        if let s = sessionWins[id] {
            s.window.makeKeyAndOrderFront(nil)
            NSApp.activate(ignoringOtherApps: true)
            s.window.makeFirstResponder(s.web)
            return
        }
        let w = WKWebView(frame: .zero, configuration: Self.config(notify))
        w.navigationDelegate = self
        w.uiDelegate = self
        w.allowsBackForwardNavigationGestures = false
        w.allowsMagnification = true
        let win = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 960, height: 720),
                           styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
        win.title = id   // 웹이 문서 제목(세션 이름)을 넣으면 그것으로 바뀐다
        win.minSize = NSSize(width: 520, height: 400)
        win.isReleasedWhenClosed = false
        win.contentView = w
        win.delegate = self
        applyPaper(to: w)
        win.tabbingMode = .disallowed
        // 크기·위치는 「세션 창」 공통 하나. 자동 저장 이름은 한 번에 창 하나만 쓸 수 있어 직접 읽고(setFrameUsingName) 직접 쓴다(saveSessionFrame)
        if !win.setFrameUsingName(Self.sessionFrame) { win.center() }
        if let last = sessionWins.values.map(\.window).last(where: \.isVisible) {
            win.setFrameTopLeftPoint(win.cascadeTopLeft(from: NSPoint(x: last.frame.minX, y: last.frame.maxY)))   // 겹쳐 가리지 않게 조금 비켜서
        }
        let obs = w.observe(\.title, options: [.new]) { web, _ in
            MainActor.assumeIsolated {
                let t = (web.title ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
                web.window?.title = t.isEmpty ? id : t
            }
        }
        sessionWins[id] = SessionWin(window: win, web: w, title: obs)
        Task {
            w.load(URLRequest(url: Self.url(path: "/", query: "session=\(id)")))
            await waitForInitialTheme()
            win.makeKeyAndOrderFront(nil)
            NSApp.activate(ignoringOtherApps: true)
            win.makeFirstResponder(w)
        }
    }

    private func sessionId(of win: NSWindow?) -> String? { sessionWins.first { $0.value.window === win }?.key }

    private func saveSessionFrame(_ n: Notification) {
        guard let win = n.object as? NSWindow, sessionId(of: win) != nil else { return }
        win.saveFrame(usingName: Self.sessionFrame)
    }
    func windowDidResize(_ notification: Notification) { saveSessionFrame(notification) }
    func windowDidMove(_ notification: Notification) { saveSessionFrame(notification) }

    /// 문서 시작 때 넣는 값: window.railpunchApp = { notify }
    private static func appScript(_ notify: String) -> WKUserScript {
        WKUserScript(source: "window.railpunchApp = { notify: '\(notify)', settingsWin: true }; window.rpHotkey = '\(HotKey.shared.label)';", injectionTime: .atDocumentStart, forMainFrameOnly: true)
    }

    /// 전용 창 안 「새 요청」(1.4.0, 사용자 12/13: 창 안에선 새 요청만): 웹 window.rpNewRequest()를 부른다. 함수가 없으면(옛 화면·불러오는 중) false
    func newRequest(_ done: @escaping @MainActor (Bool) -> Void) {
        guard let web else { done(false); return }
        web.evaluateJavaScript("window.rpNewRequest ? window.rpNewRequest() === true : false") { r, _ in
            MainActor.assumeIsolated { done((r as? Bool) == true) }
        }
    }

    /// 부르기 창 단축키가 바뀌면(⑤): 다음 문서용 스크립트와 지금 화면의 window.rpHotkey를 고치고 railpunchapp 이벤트를 보낸다(웹 이지 화면 입력칸 kbd)
    func refreshHotkey() {
        let v = HotKey.shared.label
        let webs = allWebs.map { ($0, notify) } + [SummonPanel.shared.web].compactMap { $0 }.map { ($0, "off") }
        for (web, n) in webs {
            resetScripts(for: web, notify: n, keepSession: true)
            web.evaluateJavaScript("window.rpHotkey = '\(v)'; window.dispatchEvent(new Event('railpunchapp')); true", completionHandler: nil)
        }
    }

    /// Mac 알림 권한을 다시 읽어, 바뀌었으면 다음 문서용 값과 지금 화면 값을 고치고 railpunchapp 이벤트를 보낸다
    func refreshNotify() {
        UNUserNotificationCenter.current().getNotificationSettings { st in
            let v = (st.authorizationStatus == .authorized || st.authorizationStatus == .provisional) ? "on" : "off"
            Task { @MainActor in
                guard v != self.notify else { return }
                self.notify = v
                for web in self.allWebs {
                    self.resetScripts(for: web, notify: v, keepSession: true)
                    _ = try? await web.evaluateJavaScript("window.railpunchApp = { notify: '\(v)', settingsWin: true }; window.dispatchEvent(new Event('railpunchapp')); true")
                }
            }
        }
    }

    /// 웹 화면 주소(토큰 없음)
    static func url(ticket: String? = nil, path: String? = nil, query: String? = nil) -> URL {
        var c = URLComponents(url: Railpunch.web, resolvingAgainstBaseURL: false)!
        if let path { c.path = path }
        if let ticket { c.queryItems = [URLQueryItem(name: "ticket", value: ticket)] }
        if let query { c.query = query }
        let u = c.url ?? Railpunch.web
        return withoutKeylog(u) ?? u
    }

    /// 키 기록 시험 칸(?keylog=1, 1.1.2)은 한 번 볼 때만: 주소에 keylog가 있으면 그것만 뺀 주소, 없으면 nil. 다른 매개변수·#은 그대로
    static func withoutKeylog(_ u: URL) -> URL? {
        guard var c = URLComponents(url: u, resolvingAgainstBaseURL: false),
              let items = c.queryItems, items.contains(where: { $0.name == "keylog" }) else { return nil }
        let rest = items.filter { $0.name != "keylog" }
        c.queryItems = rest.isEmpty ? nil : rest
        return c.url
    }

    /// 전용 창·휴대폰 연결 창 공통 설정: 같은 저장소(.default, 세션 로그인 공유), 같은 메시지 처리
    private static let processPool = WKProcessPool()
    static func config(_ notify: String) -> WKWebViewConfiguration {   // 부르기 창(Summon.swift)도 같은 저장소·같은 브리지
        let cfg = WKWebViewConfiguration()
        cfg.websiteDataStore = .default()
        cfg.processPool = processPool
        cfg.preferences.javaScriptCanOpenWindowsAutomatically = true
        cfg.userContentController.addUserScript(appScript(notify))
        cfg.userContentController.add(AppMessages(), contentWorld: .page, name: "railpunch")   // reveal(M7c)·openPair(M11)
        cfg.preferences.setValue(true, forKey: "developerExtrasEnabled")   // 우클릭 「요소 검사」(개발용, 이 Mac 안)
        return cfg
    }

    private func make() {
        let cfg = Self.config(notify)
        NotificationCenter.default.addObserver(forName: NSApplication.didBecomeActiveNotification, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated { WebWindow.shared.refreshNotify() }   // 시스템 설정에서 알림을 켜고 돌아왔을 수 있다
        }
        let w = WKWebView(frame: .zero, configuration: cfg)
        w.navigationDelegate = self
        w.uiDelegate = self
        w.allowsBackForwardNavigationGestures = false
        w.allowsMagnification = true
        web = w

        let win = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1280, height: 820),
                           styleMask: [.titled, .closable, .miniaturizable, .resizable],   // 보통 제목 막대(웹 화면 왼쪽 위 상호 칩이 신호등 단추와 겹치지 않게)
                           backing: .buffered, defer: false)
        win.title = "Railpunch"
        win.minSize = NSSize(width: 720, height: 480)
        win.isReleasedWhenClosed = false
        win.contentView = w
        win.delegate = self
        applyPaper(to: w)
        win.center()
        win.setFrameAutosaveName("RailpunchMain")   // 크기·위치 기억
        window = win
    }

    // 창의 appearance를 고정하면 웹의 prefers-color-scheme이 시스템 변경을 놓친다.
    private var brightness = PaperTickets.preference

    // 첫 업데이트에서는 밝기가 웹에만 있다. 서버가 응답하지 않아도 대기 화면은 열어 둔다.
    private var receivedTheme = PaperTickets.hasPreference
    private func waitForInitialTheme() async {
        let deadline = ContinuousClock.now + .milliseconds(800)
        while !receivedTheme && ContinuousClock.now < deadline {
            do { try await Task.sleep(for: .milliseconds(16)) } catch { return }
        }
    }

    private func applyPaper(to view: WKWebView) {
        let paper = brightness.paper
        view.window?.backgroundColor = paper
        view.underPageBackgroundColor = paper
    }

    func syncBrightness(_ theme: PaperTickets, remember: Bool = true) {
        receivedTheme = true
        if remember && (!PaperTickets.hasPreference || theme != PaperTickets.preference) {
            PaperTickets.preference = theme
        }
        guard brightness != theme else { return }
        brightness = theme
        for view in allWebs { applyPaper(to: view) }
    }

    private static let sessionKey = "rp.session"
    private var webSession: String?
    private var sessionRequest: Task<String?, Never>?
    private let sessionHTTP: URLSession = {
        let config = URLSessionConfiguration.ephemeral
        config.httpShouldSetCookies = false
        config.timeoutIntervalForRequest = 3
        config.timeoutIntervalForResource = 5
        config.requestCachePolicy = .reloadIgnoringLocalCacheData
        return URLSession(configuration: config, delegate: WebSessionRedirectPolicy(), delegateQueue: nil)
    }()

    private func currentWebSession() async -> String? {
        if let sessionRequest { return await sessionRequest.value }
        let request = Task { await self.validateOrLogin() }
        sessionRequest = request
        let value = await request.value
        webSession = value
        sessionRequest = nil
        return value
    }

    private func validateOrLogin() async -> String? {
        guard Self.isLoopback(Railpunch.server) else { return nil }
        if let webSession {
            var check = URLRequest(url: Railpunch.server.appendingPathComponent("api/me"))
            check.setValue("Session \(webSession)", forHTTPHeaderField: "Authorization")
            guard let (_, response) = try? await sessionHTTP.data(for: check),
                  let status = (response as? HTTPURLResponse)?.statusCode else { return webSession }
            if status == 200 { return webSession }
            guard status == 401 else { return webSession }
        }
        guard let raw = try? String(contentsOf: Railpunch.tokenFile, encoding: .utf8) else { return nil }
        let token = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !token.isEmpty else { return nil }
        var login = URLRequest(url: Railpunch.server.appendingPathComponent("api/login"))
        login.httpMethod = "POST"
        login.setValue("application/json", forHTTPHeaderField: "Content-Type")
        login.httpBody = try? JSONEncoder().encode(["token": token])
        guard let (data, response) = try? await sessionHTTP.data(for: login),
              (response as? HTTPURLResponse)?.statusCode == 200,
              let session = try? JSONDecoder().decode(WebLogin.self, from: data).session,
              !session.isEmpty else { return nil }
        return session
    }

    private struct WebLogin: Decodable { let session: String }

    /// 메인 문서가 열리기 전에 같은 출처의 저장소에 세션을 넣는다. 부르기 창과 다시 불러오기도 같은 길을 쓴다.
    func prepareSession(for web: WKWebView, at url: URL, summon: Bool = false) async {
        let base = Railpunch.web
        guard Self.isLoopback(url), url.scheme == base.scheme, url.host == base.host, url.port == base.port,
              let session = await currentWebSession(),
              let data = try? JSONEncoder().encode([base.scheme! + "://" + base.host! + (base.port.map { ":\($0)" } ?? ""), session]),
              let args = String(data: data, encoding: .utf8) else { return }
        resetScripts(for: web, notify: summon ? "off" : notify)
        let source = """
        (() => {
          const [origin, session] = \(args);
          if (location.origin === origin) localStorage.setItem('\(Self.sessionKey)', session);
        })();
        """
        web.configuration.userContentController.addUserScript(
            WKUserScript(source: source, injectionTime: .atDocumentStart, forMainFrameOnly: true)
        )
    }

    private func resetScripts(for web: WKWebView, notify: String, keepSession: Bool = false) {
        let uc = web.configuration.userContentController
        // appScript를 첫 번째에 등록하고, 그 뒤에 문서 시작용 세션 스크립트를 붙인다.
        let sessionScripts = keepSession ? Array(uc.userScripts.dropFirst()) : []
        uc.removeAllUserScripts()
        uc.addUserScript(Self.appScript(notify))
        sessionScripts.forEach { uc.addUserScript($0) }
    }

    func finishSessionLoad(for web: WKWebView, summon: Bool = false) {
        resetScripts(for: web, notify: summon ? "off" : notify)
    }

    // MARK: 창

    func windowWillClose(_ notification: Notification) {
        let closing = notification.object as? NSWindow
        // 세션 창은 닫으면 웹뷰까지 놓는다(세션마다 창이 쌓여도 메모리가 남지 않게). 다시 열면 새로 만든다
        if let id = sessionId(of: closing), let s = sessionWins.removeValue(forKey: id) {
            covers.removeValue(forKey: ObjectIdentifier(s.web))?.stop()
            s.window.saveFrame(usingName: Self.sessionFrame)
            s.title.invalidate()
            s.web.stopLoading()
            s.web.navigationDelegate = nil
            s.web.uiDelegate = nil
            s.web.configuration.userContentController.removeAllScriptMessageHandlers()
            s.window.contentView = nil
            s.window.delegate = nil
        }
        let open = ([window, pairWindow, settingsWindow] + sessionWins.values.map(\.window)).contains { $0 != nil && $0 !== closing && $0!.isVisible }
        if !open { NSApp.setActivationPolicy(.accessory) }   // 창이 모두 닫히면 독에서 사라지고 메뉴바만
    }

    // MARK: 길 안내: 같은 화면(호스트·포트)만 창 안에서, 나머지는 기본 브라우저

    /// 우리 화면 주소인지(about·blob·data 제외, loopback + 같은 포트만)
    /// 개발용 시험 주소 검사: 이 Mac 안(loopback) http만
    static func isLoopback(_ u: URL) -> Bool { u.scheme == "http" && ["localhost", "127.0.0.1"].contains(u.host ?? "") }

    static func isOurs(_ u: URL?) -> Bool {
        guard let u, u.scheme == "http" else { return false }
        return ["localhost", "127.0.0.1"].contains(u.host ?? "") && u.port == Railpunch.web.port
    }

    private static func inside(_ u: URL?) -> Bool {
        guard let u else { return false }
        if u.scheme == "about" || u.scheme == "blob" || u.scheme == "data" { return true }
        let loopback: Set<String> = ["localhost", "127.0.0.1"]
        return loopback.contains(u.host ?? "") && u.port == Railpunch.web.port
    }

    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
        if action.shouldPerformDownload { return .download }
        guard let u = action.request.url else { return .cancel }
        if Self.inside(u) {
            if action.targetFrame?.isMainFrame == true { await prepareSession(for: webView, at: u) }
            return .allow
        }
        if action.targetFrame?.isMainFrame == false { return .allow }   // 화면 안 iframe(아티팩트 미리보기 등)
        Self.external(u)
        return .cancel
    }

    /// 바깥 주소는 기본 브라우저·메일 앱으로. http·https·mailto만, 다른 스킴(file·javascript 등)은 버린다
    static var openExternal: (URL) -> Void = { NSWorkspace.shared.open($0) }   // 자가 점검이 기록용으로 바꾼다
    static var revealHook: (([URL]) -> Void)?   // 자가 점검이 기록용으로 바꾼다
    static func external(_ u: URL) {
        if ["http", "https", "mailto"].contains(u.scheme?.lowercased() ?? "") { openExternal(u) }
    }

    func webView(_ webView: WKWebView, decidePolicyFor response: WKNavigationResponse) async -> WKNavigationResponsePolicy {
        if let h = response.response as? HTTPURLResponse,
           (h.value(forHTTPHeaderField: "Content-Disposition") ?? "").lowercased().hasPrefix("attachment") { return .download }
        return response.canShowMIMEType ? .allow : .download
    }

    func webView(_ webView: WKWebView, navigationAction: WKNavigationAction, didBecome download: WKDownload) { download.delegate = self }
    func webView(_ webView: WKWebView, navigationResponse: WKNavigationResponse, didBecome download: WKDownload) { download.delegate = self }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        finishSessionLoad(for: webView)
        covers.removeValue(forKey: ObjectIdentifier(webView))?.stop()   // 서버에 붙어 화면이 다 그려졌다(T1b)
        guard webView === web else { return }
        if let dir = Self.selfCheckDir, !selfChecked { selfChecked = true; Task { await selfCheck(dir) } }
        if let dir = KeyTest.dir, !selfChecked, let web, let window { selfChecked = true; Task { await KeyTest.run(web: web, window: window, dir: dir) } }
    }

    /// 서버에 아직 못 붙었으면(첫 실행에 서버가 뜨는 중 등) 흐림 막 + 「Railpunch를 시작하는 중…」을 덮고 서버를 기다렸다가 가려던 주소를 다시 연다(T1b).
    /// 취소(-999: 다른 주소로 바로 넘어감)는 실패가 아니다. 우리 화면이 아닌 주소의 실패는 건드리지 않는다
    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        let e = error as NSError
        if e.domain == NSURLErrorDomain && e.code == NSURLErrorCancelled { return }
        let failed = e.userInfo[NSURLErrorFailingURLErrorKey] as? URL
        let target = Self.isOurs(failed) ? failed! : (Self.isOurs(webView.url) ? webView.url! : Railpunch.web)
        let key = ObjectIdentifier(webView)
        let cover = covers[key] ?? {
            let c = LoadingCover(over: webView, target: target)
            webView.addSubview(c)
            if webView.window?.firstResponder === webView { webView.window?.makeFirstResponder(c) }   // 막 밑으로 글자가 가지 않게
            covers[key] = c
            return c
        }()
        cover.wait(for: target)
    }

    /// 새 창(target=_blank·window.open): 같은 화면이면 이 창에서, 아니면 기본 브라우저
    /// 결제·구매 같은 바깥 주소는 앱 창 안에서 열지 않는다(주소창이 없어 피싱 구별이 어려움).
    /// 빈 창(window.open() 뒤 location을 바꾸는 방식)은 화면에 붙이지 않는 임시 창을 돌려주고, 그 창의 첫 이동을 가로채 바깥으로 넘긴 뒤 버린다(M7c)
    func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration, for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
        if let u = action.request.url, !u.absoluteString.isEmpty, u.scheme != "about" {
            if Self.inside(u) { webView.load(action.request) } else { Self.external(u) }
            return nil
        }
        let catcher = PopupCatcher(configuration) { [weak self] c in self?.popups.remove(c) }
        popups.insert(catcher)
        return catcher.web
    }

    /// 웹이 window.close()를 부름(W61: 세션을 지우면 그 세션 창을 닫는다). 세션 창과 설정 창(설정의 닫기 단추)만 닫고, 전용 창·짝 창은 닫지 않는다
    func webViewDidClose(_ webView: WKWebView) {
        if webView === settingsWeb { settingsWindow?.performClose(nil); return }
        sessionWins.values.first { $0.web === webView }?.window.performClose(nil)
    }

    /// <input type=file>
    func webView(_ webView: WKWebView, runOpenPanelWith parameters: WKOpenPanelParameters, initiatedByFrame frame: WKFrameInfo) async -> [URL]? {
        let p = NSOpenPanel()
        p.allowsMultipleSelection = parameters.allowsMultipleSelection
        p.canChooseDirectories = parameters.allowsDirectories
        p.canChooseFiles = true
        guard let win = webView.window ?? window else { return p.runModal() == .OK ? p.urls : nil }
        return await p.beginSheetModal(for: win) == .OK ? p.urls : nil
    }

    func webView(_ webView: WKWebView, runJavaScriptAlertPanelWithMessage message: String, initiatedByFrame frame: WKFrameInfo) async {
        let a = NSAlert(); a.messageText = message; a.addButton(withTitle: String(localized: "확인"))
        if let win = webView.window ?? window { _ = await a.beginSheetModal(for: win) } else { a.runModal() }
    }

    func webView(_ webView: WKWebView, runJavaScriptConfirmPanelWithMessage message: String, initiatedByFrame frame: WKFrameInfo) async -> Bool {
        let a = NSAlert(); a.messageText = message; a.addButton(withTitle: String(localized: "확인")); a.addButton(withTitle: String(localized: "취소"))
        let r = if let win = webView.window ?? window { await a.beginSheetModal(for: win) } else { a.runModal() }
        return r == .alertFirstButtonReturn
    }

    func webView(_ webView: WKWebView, runJavaScriptTextInputPanelWithPrompt prompt: String, defaultText: String?, initiatedByFrame frame: WKFrameInfo) async -> String? {
        let a = NSAlert(); a.messageText = prompt; a.addButton(withTitle: String(localized: "확인")); a.addButton(withTitle: String(localized: "취소"))
        let f = NSTextField(frame: NSRect(x: 0, y: 0, width: 280, height: 24)); f.stringValue = defaultText ?? ""
        a.accessoryView = f
        let r = if let win = webView.window ?? window { await a.beginSheetModal(for: win) } else { a.runModal() }
        return r == .alertFirstButtonReturn ? f.stringValue : nil
    }

    // MARK: 다운로드: ~/Downloads에 겹치지 않는 이름으로, 끝나면 Finder에서 보이기

    func download(_ download: WKDownload, decideDestinationUsing response: URLResponse, suggestedFilename: String) async -> URL? {
        let dir = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask)[0]
        let name = (suggestedFilename as NSString).lastPathComponent
        var u = dir.appendingPathComponent(name.isEmpty ? "download" : name)
        let base = u.deletingPathExtension().lastPathComponent, ext = u.pathExtension
        var n = 2
        while FileManager.default.fileExists(atPath: u.path) {
            u = dir.appendingPathComponent(ext.isEmpty ? "\(base) \(n)" : "\(base) \(n).\(ext)"); n += 1
        }
        downloads[ObjectIdentifier(download)] = u
        return u
    }

    func downloadDidFinish(_ download: WKDownload) {
        if let u = downloads.removeValue(forKey: ObjectIdentifier(download)) { NSWorkspace.shared.activateFileViewerSelecting([u]) }
    }

    func download(_ download: WKDownload, didFailWithError error: Error, resumeData: Data?) {
        downloads.removeValue(forKey: ObjectIdentifier(download))
    }
}

// MARK: - 창이 열려 있을 때의 메뉴 막대(⌘Q·⌘W·⌘R·편집). 편집 메뉴가 있어야 웹 화면에서 ⌘C·⌘V·⌘A가 듣는다.
@MainActor
enum MainMenu {
    static func install(target: AnyObject) {
        let bar = NSMenu()
        func sub(_ title: String, _ items: [NSMenuItem]) {
            let top = NSMenuItem(title: title, action: nil, keyEquivalent: "")
            let m = NSMenu(title: title)
            items.forEach(m.addItem)
            top.submenu = m
            bar.addItem(top)
        }
        func it(_ t: String, _ s: Selector?, _ k: String, _ mods: NSEvent.ModifierFlags = .command, target: AnyObject? = nil) -> NSMenuItem {
            let i = NSMenuItem(title: t, action: s, keyEquivalent: k)
            i.keyEquivalentModifierMask = mods
            i.target = target
            return i
        }
        sub("Railpunch", [
            it(String(localized: "Railpunch 정보"), #selector(AppDelegate.showAbout), "", target: target),
            it(String(localized: "오픈소스 고지"), #selector(AppDelegate.openLicenses), "", target: target),
            .separator(),
            it(String(localized: "Railpunch 가리기"), #selector(NSApplication.hide(_:)), "h"),
            it(String(localized: "다른 앱 가리기"), #selector(NSApplication.hideOtherApplications(_:)), "h", [.command, .option]),
            .separator(),
            it(String(localized: "Railpunch 종료"), #selector(NSApplication.terminate(_:)), "q"),
        ])
        sub(String(localized: "편집"), [
            it(String(localized: "실행 취소"), Selector(("undo:")), "z"),
            it(String(localized: "실행 복귀"), Selector(("redo:")), "z", [.command, .shift]),
            .separator(),
            it(String(localized: "오려 두기"), #selector(NSText.cut(_:)), "x"),
            it(String(localized: "복사"), #selector(NSText.copy(_:)), "c"),
            it(String(localized: "붙여 넣기"), #selector(WebWindow.pasteFromMenu(_:)), "v", target: WebWindow.shared),
            it(String(localized: "모두 선택"), #selector(NSText.selectAll(_:)), "a"),
        ])
        sub(String(localized: "보기"), [
            it(String(localized: "새로 고침"), #selector(AppDelegate.reloadWindow), "r", target: target),
            .separator(),
            it(String(localized: "실제 크기"), #selector(AppDelegate.zoomReset), "0", target: target),
            it(String(localized: "확대"), #selector(AppDelegate.zoomIn), "+", target: target),
            it(String(localized: "축소"), #selector(AppDelegate.zoomOut), "-", target: target),
            .separator(),
            it(String(localized: "전체 화면"), #selector(NSWindow.toggleFullScreen(_:)), "f", [.command, .control]),
        ])
        sub(String(localized: "윈도우"), [
            it(String(localized: "닫기"), #selector(NSWindow.performClose(_:)), "w"),
            it(String(localized: "최소화"), #selector(NSWindow.performMiniaturize(_:)), "m"),
            it(String(localized: "확대/축소"), #selector(NSWindow.performZoom(_:)), ""),
        ])
        sub(String(localized: "도움말"), [
            it(String(localized: "둘러보기 다시 보기"), #selector(AppDelegate.replayTour), "", target: target),
            it(String(localized: "첫 실행 다시 보기"), #selector(AppDelegate.replayWelcome), "", target: target),
            it(String(localized: "업데이트 내용"), #selector(AppDelegate.showReleaseNotes), "", target: target),
        ])
        NSApp.helpMenu = bar.items.last?.submenu   // macOS 도움말 메뉴(검색 칸)
        NSApp.mainMenu = bar
    }
}

/// 이 Mac의 화면 모드(웹 rp.mode, 기기마다). 웹이 {type:'mode', mode:'easy'|'normal'}로 알린다(App.tsx).
/// 이지면 차장이 연 작업 세션(easyWork)의 알림을 세션마다 내지 않고 그 일(진행 카드) 하나로 묶는다(DESIGN 「이지 모드 알림은 일 하나에 하나」).
enum AppMode {
    static let key = "rp.mode"
    static var easy: Bool { Feature.easyEnabled && UserDefaults.standard.string(forKey: key) == "easy" }
    @MainActor static func set(_ mode: String?) {
        guard mode == "easy" || mode == "normal" else { return }   // 모르는 값은 무시
        UserDefaults.standard.set(mode, forKey: key)
    }
}

/// 웹 → 앱 메시지(window.webkit.messageHandlers.railpunch.postMessage). 우리 화면(메인 프레임이 loopback 같은 포트)에서 온 것만.
///  {type:'reveal', path}: Finder에서 그 파일을 선택해 보여 주기만(열기·실행 없음, .app·.command도 선택만), 실제 있는 절대 경로만(M7c)
///  {type:'openPair'}: 휴대폰 연결 작은 창(M11)
///  {type:'openSession', id}: 세션 새 창(M12). id는 [A-Za-z0-9-]{1,40}만
///  {type:'raiseSession', id}: 그 세션이 따로 창으로 열려 있으면 앞으로만, 없으면 아무것도 안 함(1.2.0 「있는 세션에 보내기」 보낸 뒤)
///  {type:'look', look:'paper', theme}: 웹이 해석한 밝기만 반영한다.
@MainActor
final class AppMessages: NSObject, WKScriptMessageHandler {
    func userContentController(_ uc: WKUserContentController, didReceive message: WKScriptMessage) {
        guard message.frameInfo.isMainFrame, WebWindow.isOurs(message.frameInfo.request.url) || SummonPanel.isOurs(message.frameInfo.request.url),
              let body = message.body as? [String: Any] else { return }
        if body["type"] as? String == "openPair" { WebWindow.shared.showPair(); return }
        if body["type"] as? String == "openSettings" { WebWindow.shared.showSettings(); return }   // 1.4.1 객실 「자세한 설정」: 엔진룸 설정 새 창(웹은 railpunchApp.settingsWin으로 이 앱 판을 알아봄)
        // 객실 설정 「알림 받기」가 꺼져 있을 때 「시스템 설정에서 켜기」(1.4.1): 알림 설정 화면을 연다. 돌아오면 refreshNotify가 값을 고친다
        if body["type"] as? String == "notifySettings" { if let u = URL(string: "x-apple.systempreferences:com.apple.Notifications-Settings.extension") { NSWorkspace.shared.open(u) }; return }
        if body["type"] as? String == "look" {
            if let value = body["preference"] as? String, let theme = PaperTickets(rawValue: value) {
                WebWindow.shared.syncBrightness(theme)
            } else if let value = body["theme"] as? String, let theme = PaperTickets(rawValue: value) {
                WebWindow.shared.syncBrightness(theme, remember: false)
            }
            return
        }
        if body["type"] as? String == "mode" { AppMode.set(body["mode"] as? String); return }   // 이지·일반(1.4.1): 이지면 작업 세션 알림을 일 하나로(StatusBar)
        if let t = body["type"] as? String, t.hasPrefix("summon") { SummonPanel.shared.handle(t, body, from: message.webView); return }   // ⌥Space 부르기 창(⑤, Summon.swift)
        if body["type"] as? String == "openSession" {
            if let id = body["id"] as? String { WebWindow.shared.showSession(id) }   // id 검사는 showSession이 한다
            return
        }
        if body["type"] as? String == "raiseSession" {
            if let id = body["id"] as? String { WebWindow.shared.raiseSession(id) }   // 같은 id 규칙, 새 창은 열지 않는다
            return
        }
        guard body["type"] as? String == "reveal",
              let path = body["path"] as? String, path.hasPrefix("/"), !path.contains("\0") else { return }
        let url = URL(fileURLWithPath: path).standardizedFileURL
        guard FileManager.default.fileExists(atPath: url.path) else { return }
        if let h = WebWindow.revealHook { h([url]) } else { NSWorkspace.shared.activateFileViewerSelecting([url]) }
    }
}

/// 빈 새 창 받기: 화면에 붙이지 않는다. 첫 바깥 이동만 기본 브라우저로 넘기고 닫는다. 10초 안에 이동이 없으면 버린다
@MainActor
final class PopupCatcher: NSObject, WKNavigationDelegate, WKUIDelegate {
    let web: WKWebView
    private var done: ((PopupCatcher) -> Void)?

    init(_ configuration: WKWebViewConfiguration, done: @escaping (PopupCatcher) -> Void) {
        web = WKWebView(frame: .zero, configuration: configuration)
        self.done = done
        super.init()
        web.navigationDelegate = self
        web.uiDelegate = self
        Task { [weak self] in try? await Task.sleep(for: .seconds(10)); self?.finish() }
    }

    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
        guard let u = action.request.url else { return .cancel }
        if u.scheme == "about" && action.targetFrame?.isMainFrame != false { return .allow }   // 빈 창의 첫 about:blank
        WebWindow.external(u)   // 창 안 화면 주소(127.0.0.1)라도 새 창으로는 열지 않는다
        finish()
        return .cancel
    }

    /// 임시 창이 또 새 창을 열면 그것도 바깥으로만
    func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration, for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
        if let u = action.request.url { WebWindow.external(u) }
        return nil
    }

    func webViewDidClose(_ webView: WKWebView) { finish() }

    private func finish() {
        guard let d = done else { return }
        done = nil
        web.stopLoading()
        web.navigationDelegate = nil
        web.uiDelegate = nil
        d(self)
    }
}

// MARK: - 개발용 자가 점검(-selfcheck <폴더>): 밝게·어둡게 창 그림 + 쿠키·API·클립보드·알림 가능 여부를 파일로.
// 이 세션 밖에서 화면 기록 권한 없이 확인하려고 둔다. 토큰 값은 적지 않는다(쿠키가 JS에서 안 보이는지만 본다).
extension WebWindow {
    static var selfCheckDir: URL? {
        let a = ProcessInfo.processInfo.arguments
        guard let i = a.firstIndex(of: "-selfcheck"), i + 1 < a.count else { return nil }
        return URL(fileURLWithPath: a[i + 1])
    }

    private func snap(_ to: URL) async {
        guard let w = web, let img = try? await w.takeSnapshot(configuration: nil),
              let tiff = img.tiffRepresentation, let rep = NSBitmapImageRep(data: tiff),
              let png = rep.representation(using: .png, properties: [:]) else { return }
        try? png.write(to: to)
    }

    func selfCheck(_ dir: URL) async {
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        try? await Task.sleep(for: .seconds(3))
        let js = """
        const r = {};
        r.hasSession = !!localStorage.getItem('rp.session');
        r.urlHasToken = location.href.includes('token=');
        try { const x = await fetch('/api/sessions', {headers: {Authorization: 'Session ' + localStorage.getItem('rp.session')}}); r.apiStatus = x.status; } catch (e) { r.apiStatus = String(e); }
        r.clipboardWrite = !!(navigator.clipboard && navigator.clipboard.writeText);
        r.clipboardRead = !!(navigator.clipboard && navigator.clipboard.readText);
        r.notification = typeof Notification !== 'undefined' ? Notification.permission : 'none';
        r.prefersDark = matchMedia('(prefers-color-scheme: dark)').matches;
        r.maxTouchPoints = navigator.maxTouchPoints; r.coarse = matchMedia('(pointer: coarse)').matches; r.fine = matchMedia('(pointer: fine)').matches; r.anyCoarse = matchMedia('(any-pointer: coarse)').matches; r.ua = navigator.userAgent;
        r.title = document.title; r.app = JSON.stringify(window.railpunchApp);
        return JSON.stringify(r);
        """
        var out: [String] = []
        if let v = try? await web?.callAsyncJavaScript(js, contentWorld: .page) as? String { out.append("light " + v) }
        await snap(dir.appendingPathComponent("light.png"))
        window?.appearance = NSAppearance(named: .darkAqua)
        try? await Task.sleep(for: .seconds(2))
        if let v = try? await web?.callAsyncJavaScript("return JSON.stringify({prefersDark: matchMedia('(prefers-color-scheme: dark)').matches})", contentWorld: .page) as? String { out.append("dark " + v) }
        await snap(dir.appendingPathComponent("dark.png"))
        window?.appearance = nil
        if let web { out.append("links " + (await linkCheck(web))) }
        // 휴대폰 연결 창(M11): 같은 로그인(세션)인지, 두 번 불러도 창 하나인지, 주소
        showPair(); try? await Task.sleep(for: .seconds(3)); showPair(); try? await Task.sleep(for: .seconds(1))
        let pv = (try? await pairWeb?.callAsyncJavaScript("const x = await fetch('/api/sessions', {headers: {Authorization: 'Session ' + localStorage.getItem('rp.session')}}); return JSON.stringify({apiStatus: x.status, href: location.pathname + location.search})", contentWorld: .page) as? String) ?? "?"
        let n = NSApp.windows.filter { $0.title == String(localized: "휴대폰 연결") }.count
        pairWindow?.appearance = NSAppearance(named: .aqua)   // 시스템이 어둡게여도 밝은 그림 한 장
        try? await Task.sleep(for: .seconds(2))
        out.append("pair \(pv) windows=\(n) size=\(Int(pairWindow?.frame.width ?? 0))x\(Int(pairWindow?.frame.height ?? 0))")
        if let pw = pairWeb, let img = try? await pw.takeSnapshot(configuration: nil), let t = img.tiffRepresentation,
           let png = NSBitmapImageRep(data: t)?.representation(using: .png, properties: [:]) { try? png.write(to: dir.appendingPathComponent("pair-light.png")) }
        pairWindow?.appearance = NSAppearance(named: .darkAqua)
        try? await Task.sleep(for: .seconds(2))
        if let pw = pairWeb, let img = try? await pw.takeSnapshot(configuration: nil), let t = img.tiffRepresentation,
           let png = NSBitmapImageRep(data: t)?.representation(using: .png, properties: [:]) { try? png.write(to: dir.appendingPathComponent("pair-dark.png")) }
        pairWindow?.appearance = nil
        out.append("session " + (await sessionCheck(dir)))
        try? out.joined(separator: "\n").write(to: dir.appendingPathComponent("check.txt"), atomically: true, encoding: .utf8)
    }

    /// 링크 열기 시험(M7c): 바깥 열기를 기록으로 바꿔 두고 웹이 쓰는 방식들을 흉내 낸다. 실제 브라우저·메일 앱은 열리지 않는다
    private func linkCheck(_ web: WKWebView?) async -> String {
        var opened: [String] = []
        let saved = Self.openExternal
        Self.openExternal = { opened.append($0.absoluteString) }
        defer { Self.openExternal = saved }
        let before = web?.url?.absoluteString ?? ""
        let js = """
        const a = (href, target) => { const e = document.createElement('a'); e.href = href; if (target) e.target = target; e.rel = 'noopener noreferrer'; document.body.appendChild(e); e.click(); e.remove(); };
        window.open('https://example.com/noopener', '_blank', 'noopener,noreferrer');
        const w = window.open(); r1 = !!w; if (w) w.location.href = 'https://example.com/blank-then-location';
        a('https://example.com/anchor-blank', '_blank');
        a('mailto:test@example.com');
        window.open('mailto:open@example.com', '_blank', 'noopener,noreferrer');
        window.open('file:///etc/hosts', '_blank');
        const w2 = window.open(); if (w2) w2.location.href = 'file:///etc/hosts';
        return String(r1);
        """
        let blankWin = (try? await web?.callAsyncJavaScript("var r1; " + js, contentWorld: .page) as? String) ?? "?"
        try? await Task.sleep(for: .seconds(3))
        var revealed: [String] = []
        Self.revealHook = { revealed += $0.map(\.path) }
        defer { Self.revealHook = nil }
        _ = try? await web?.callAsyncJavaScript("""
        const m = window.webkit.messageHandlers.railpunch;
        m.postMessage({type: 'reveal', path: '/Applications/Safari.app'});
        m.postMessage({type: 'reveal', path: 'relative/x'});
        m.postMessage({type: 'reveal', path: '/no/such/file'});
        m.postMessage({type: 'open', path: '/Applications'});
        return true
        """, contentWorld: .page)
        try? await Task.sleep(for: .seconds(1))
        opened.append("revealed=\(revealed)")
        let after = web?.url?.absoluteString ?? ""
        return "{\"opened\": \(opened), \"blankWindowObject\": \(blankWin), \"mainUnchanged\": \(before == after), \"popupsLeft\": \(popups.count)}"
    }

    /// 세션 새 창(M12): 메인 화면에서 브리지로 열기 → 같은 id 두 번이면 창 하나, 틀린 id는 무시, 같은 로그인·링크 규칙·클립보드, 닫으면 놓음
    private func sessionCheck(_ dir: URL) async -> String {
        guard let web else { return "no-main" }
        let id = (try? await web.callAsyncJavaScript("""
        const x = await fetch('/api/sessions', {headers: {Authorization: 'Session ' + localStorage.getItem('rp.session')}}); const l = await x.json(); const s = (Array.isArray(l) ? l : (l.sessions || []))[0];
        return s ? String(s.id) : ''
        """, contentWorld: .page) as? String) ?? ""
        guard Self.validSessionId(id) else { return "no-session id=\(id.isEmpty ? "없음" : "형식 밖")" }
        _ = try? await web.callAsyncJavaScript("""
        const m = window.webkit.messageHandlers.railpunch;
        m.postMessage({type: 'openSession', id: sid});
        m.postMessage({type: 'openSession', id: '../etc'});
        m.postMessage({type: 'openSession', id: 'a'.repeat(41)});
        m.postMessage({type: 'openSession', id: 'R 1'});
        m.postMessage({type: 'openSession', id: 42});
        m.postMessage({type: 'openSession'});
        return true
        """, arguments: ["sid": id], contentWorld: .page)
        try? await Task.sleep(for: .seconds(4))
        _ = try? await web.callAsyncJavaScript("window.webkit.messageHandlers.railpunch.postMessage({type: 'openSession', id: sid}); return true", arguments: ["sid": id], contentWorld: .page)
        try? await Task.sleep(for: .seconds(1))
        var r: [String] = ["windows=\(sessionWins.count)"]
        guard let s = sessionWins[id] else { return r.joined(separator: " ") + " 열리지 않음" }
        let js = (try? await s.web.callAsyncJavaScript("""
        const x = await fetch('/api/sessions', {headers: {Authorization: 'Session ' + localStorage.getItem('rp.session')}});
        return JSON.stringify({apiStatus: x.status, href: location.pathname + location.search, hasSession: !!localStorage.getItem('rp.session'),
          clipboard: !!(navigator.clipboard && navigator.clipboard.writeText && navigator.clipboard.readText), app: JSON.stringify(window.railpunchApp), docTitle: document.title})
        """, contentWorld: .page) as? String) ?? "?"
        r.append(js)
        r.append("windowTitle=\(s.window.title) size=\(Int(s.window.frame.width))x\(Int(s.window.frame.height))")
        if let img = try? await s.web.takeSnapshot(configuration: nil), let t = img.tiffRepresentation,
           let png = NSBitmapImageRep(data: t)?.representation(using: .png, properties: [:]) { try? png.write(to: dir.appendingPathComponent("session.png")) }
        r.append("links " + (await linkCheck(s.web)))
        s.window.performClose(nil)
        try? await Task.sleep(for: .seconds(1))
        r.append("afterClose windows=\(sessionWins.count) webviewWindow=\(s.web.window == nil ? "없음" : "남음")")
        return r.joined(separator: "\n  ")
    }

    func zoom(_ step: Double?) {
        guard let w = keyWeb else { return }
        w.pageZoom = step.map { min(2, max(0.6, w.pageZoom + $0)) } ?? 1
    }
}

/// 로그인 요청은 로컬 API에서만 처리한다.
private final class WebSessionRedirectPolicy: NSObject, URLSessionTaskDelegate {
    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest, completionHandler: @escaping @Sendable (URLRequest?) -> Void) {
        completionHandler(nil)
    }
}

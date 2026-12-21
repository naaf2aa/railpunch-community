import AppKit
import ServiceManagement

// MARK: - 메뉴바 칸 + 메뉴
// 2초마다 세션 목록을 읽어 "확인 필요" 수를 승차권 옆에 찍는다.
// 메뉴에서 바로 허락/거절하고, 누르면 웹 화면에서 그 티켓을 연다.

/// 메뉴 항목에 실어 보내는 답 하나
final class AnswerRef: NSObject {
    let session: String, choice: String, index: Int, reqId: String
    init(_ session: String, _ choice: String, _ index: Int = 0, reqId: String) {
        self.session = session; self.choice = choice; self.index = index; self.reqId = reqId
    }
}

/// 시스템 설정의 개인정보 보호 칸 하나
struct PrivacyPane {
    let title: String, hint: String, anchor: String
    static let all = [
        PrivacyPane(title: String(localized: "전체 디스크 접근 열기"), hint: String(localized: "모든 폴더 읽기·쓰기 (가장 확실)"), anchor: "Privacy_AllFiles"),
        PrivacyPane(title: String(localized: "파일 및 폴더 열기"), hint: String(localized: "문서·데스크탑·다운로드·외장 디스크"), anchor: "Privacy_FilesAndFolders"),
        PrivacyPane(title: String(localized: "자동화 열기"), hint: String(localized: "다른 앱 조작 (처음 물을 때 켜 두기)"), anchor: "Privacy_Automation"),
        PrivacyPane(title: String(localized: "손쉬운 사용 열기"), hint: String(localized: "화면·키보드 조작이 필요할 때만"), anchor: "Privacy_Accessibility"),
    ]
    var url: URL { URL(string: "x-apple.systempreferences:com.apple.preference.security?\(anchor)")! }
}

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate, NSMenuDelegate {
    private var item: NSStatusItem!
    private let menu = NSMenu()
    private let api = APIClient()
    private let notifier = Notifier()

    private var sessions: [Session] = []
    private var reachable: Bool?            // nil = 아직 모름
    private var problem: String?            // 연결 문제 한 줄
    private var flash: (text: String, until: Date, kind: FlashKind)?   // 잠깐 보여 줄 결과(답 보내기 실패 등). .warn만 앞 ● 빨강(1.4.0)
    private var services: [String: ServiceState] = [:]
    private var deviceList: DeviceList?
    private var knownPending: Set<String> = []

    private var knownWaits: [String: String] = [:]    // 세션 id → 기다리는 내용(새로 생긴 것만 알린다)
    private var firstPoll = true
    // 이지 모드 알림(1.4.1): 확인할 것을 띄운 작업 세션 → 카드 ticket. 답이 끝나 그 카드에 기다리는 세션이 없으면 거둔다
    private var easyWaits: [String: String] = [:]
    private var polling = false
    private var menuOpen = false
    private var lastServiceCheck = Date.distantPast
    private lazy var decide = DecideControl(api: api, notifier: notifier)   // 중대 결정 Touch ID 허용(1.3.0 ⑦, Decide.swift)
    private var sentPulse = Date.distantPast   // ⌥Space 부르기 창에서 보낸 뒤 메뉴바 아이콘을 한 번 「일하는 중」으로(⑤)

    func applicationDidFinishLaunching(_ notification: Notification) {
        item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        item.button?.imagePosition = .imageLeading
        menu.delegate = self
        menu.autoenablesItems = false
        item.menu = menu

        notifier.onAnswer = { [weak self] id, choice in
            guard let self, let w = self.sessions.first(where: { $0.id == id })?.wait, w.answerable else { return }
            self.send(AnswerRef(id, choice, reqId: w.reqId ?? ""))
        }
        notifier.onOpen = { [weak self] ticket in self?.openTicket(ticket) }
        notifier.onDecide = { [weak self] id in self?.decide.allow(id) }
        notifier.onPGOff = { [weak self] p in self?.decide.phonegateOff(p) }
        decide.onFlash = { [weak self] t, kind in
            guard let self else { return }
            self.flash = (t, Date().addingTimeInterval(8), kind)
            if self.menuOpen { self.rebuildMenu() }
        }
        decide.onChange = { [weak self] in if self?.menuOpen == true { self?.rebuildMenu() } }
        notifier.soundOn = { kind in MainActor.assumeIsolated { Sound.on(kind) && !WebWindow.shared.isFront } }
        notifier.onAllowedChange = { [weak self] in self?.render(); if self?.menuOpen == true { self?.rebuildMenu() } }
        notifier.setUp()

        // 메뉴가 열려 있어도 계속 돌도록 .common 모드에 건다
        let timer = Timer(timeInterval: 2, repeats: true) { [weak self] _ in
            MainActor.assumeIsolated { self?.poll() }
        }
        RunLoop.main.add(timer, forMode: .common)
        render()
        poll()

        // M2 전용 창: 직접 실행하면 창을 띄우고, 로그인 자동 실행으로 켜지면 메뉴바만.
        // 로그인 항목이면 시작 Apple Event에 keyAELaunchedAsLogInItem이 붙는다. 안 붙으면(모름) 창을 띄운다
        MainMenu.install(target: self)
        // ⌥Space 부르기 창(⑤, Summon.swift): 일반·이지 두 모드 모두. 단축키는 메뉴 「부르기 창 단축키」에서 바꾸거나 끈다
        SummonPanel.shared.onSent = { [weak self] in self?.pulseWorking() }
        SummonPanel.shared.onDecide = { [weak self] sid in
            guard let self else { return }
            if let it = self.decide.item(forSession: sid) { self.decide.allow(it.id) }
            else { self.flash = (String(localized: "이미 끝난 결정입니다"), Date().addingTimeInterval(8), .note) }
        }
        HotKey.shared.onPress = { SummonPanel.shared.hotkeyPressed() }   // 전용 창이 앞이면 창 안 새 요청만(1.4.0)
        HotKey.shared.apply(SummonKey.current)
        SummonPanel.shared.prepare()   // 숨긴 채 미리 만든다(⌥Space에서 100ms 안에 보이게)
        if Railpunch.release {
            HelperRestart.afterUpdate()   // 업데이트로 빌드가 바뀌었으면 도우미를 새 판으로(M9)
            LidControl.shared.onChange = { [weak self] in self?.render(); if self?.menuOpen == true { self?.rebuildMenu() } }
            LidControl.shared.start()   // 뚜껑 닫아도 계속(1.2.0): 남은 SleepDisabled 1 찾기
            ServerHelper.ensure()   // 배포판: 서버 도우미 등록(M4)
            Updater.shared.onChange = { [weak self] in self?.render() }
            Updater.shared.start()   // Sparkle(M9): SUFeedURL·SUPublicEDKey가 있을 때만
            Task { [weak self] in   // 등록됨인데 응답 없으면 한 번만 다시 등록(M8)
                let ok = await ServerHelper.repairIfStuck()
                self?.helperStuck = !ok
                self?.render()
            }
            Task.detached(priority: .utility) { ShellEnv.refresh() }   // 로그인 셸 PATH·claude·codex 위치 → <state>/env.json
        }
        if ProcessInfo.processInfo.environment["RAILPUNCH_URL"] != nil { NSApp.setActivationPolicy(.accessory) }   // 개발용 가짜 서버: 창 없이
        else if Self.launchedAsLoginItem() { NSApp.setActivationPolicy(.accessory) }
        else if Welcome.pending { Welcome.markShown(); WebWindow.shared.show(path: "/", query: "welcome=1") }   // 배포판 첫 실행 안내
        else { WebWindow.shared.show() }
    }

    private static func launchedAsLoginItem() -> Bool {
        guard let e = NSAppleEventManager.shared().currentAppleEvent, e.eventID == kAEOpenApplication else { return false }
        return e.paramDescriptor(forKeyword: keyAEPropData)?.enumCodeValue == keyAELaunchedAsLogInItem
    }

    /// 독 아이콘 클릭·Finder에서 다시 열기 → 창
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        WebWindow.shared.show()
        return false
    }

    /// 앱이 끝날 때: 뚜껑 잠자기 막기를 끈다(도우미도 연결 끊김으로 끄지만 먼저 분명히)
    func applicationWillTerminate(_ notification: Notification) { LidControl.shared.shutdown() }

    /// 창을 닫아도 메뉴바 앱은 계속
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }

    @objc func reloadWindow() { WebWindow.shared.reload() }
    /// 「Railpunch 정보」: 표준 정보 창 + 아랫줄 「오픈소스 고지」 링크(A30)
    @objc func showAbout() {
        let link = NSAttributedString(string: String(localized: "오픈소스 고지"), attributes: [
            .link: Railpunch.licenses,
            .font: NSFont.systemFont(ofSize: NSFont.smallSystemFontSize),
        ])
        let credits = NSMutableAttributedString(attributedString: link)
        let center = NSMutableParagraphStyle(); center.alignment = .center
        credits.addAttribute(.paragraphStyle, value: center, range: NSRange(location: 0, length: credits.length))
        NSApp.activate()
        NSApp.orderFrontStandardAboutPanel(options: [.credits: credits])
    }
    /// 「둘러보기 다시 보기」: 전용 창을 /?tour=1로 연다(웹 검토 코치 마크가 한 번 읽고 주소에서 지움)
    @objc func replayTour() { WebWindow.shared.show(path: "/", query: "tour=1") }
    /// 「첫 실행 다시 보기」(U2, 12/8): 첫 실행 순서(T1b) 그대로 둘러보기 → 첫 실행 안내 카드. 웹이 두 값을 읽고 주소에서 지운다
    @objc func replayWelcome() { WebWindow.shared.show(path: "/", query: "tour=1&welcome=1") }
    /// 「업데이트 내용」(1.1.4): 웹 설정의 업데이트 노트 칸(?settings=notes, 검토). 노트 원본은 저장소 notes/<판>.<언어>.md, 바깥 주소 railpun.ch/notes/<판>
    @objc func showReleaseNotes() { WebWindow.shared.show(path: "/", query: "settings=notes") }
    /// 오픈소스 고지 페이지를 기본 브라우저로(A30)
    @objc func openLicenses() { NSWorkspace.shared.open(Railpunch.licenses) }
    @objc func zoomIn() { WebWindow.shared.zoom(0.1) }
    @objc func zoomOut() { WebWindow.shared.zoom(-0.1) }
    @objc func zoomReset() { WebWindow.shared.zoom(nil) }

    // MARK: 읽어 오기

    private func poll() {
        if Date().timeIntervalSince(lastServiceCheck) > 10 { checkServices() }
        decide.tick()
        if Railpunch.release && Date().timeIntervalSince(lastLicense) > 600 {
            lastLicense = Date()
            Task { if let l = try? await api.license() { checkLicense(l) } }
        }
        if Date().timeIntervalSince(lastPrefs) > 60 {
            lastPrefs = Date()
            Task { if let off = try? await api.pushOff() { pushOff = off } }
        }
        if Date().timeIntervalSince(lastFeatures) > 30 {   // 감춤 스위치(features.multiMac): 서버가 바뀌면(다시 켬·업데이트) 따라간다
            lastFeatures = Date()
            Task {
                let f = await api.system()   // 감춤 스위치와 위키 열쇠 키체인 상태를 한 번에
                if f.multiMac != multiMac { multiMac = f.multiMac; render(); if menuOpen { rebuildMenu() } }
                if f.wikiKey != wikiKey { wikiKey = f.wikiKey; if menuOpen { rebuildMenu() } }
            }
        }
        if multiMac && !wikiAsking && Date().timeIntervalSince(lastWiki) > 3 {   // 위키 열쇠 받기(1.2.0): 주인이 [보낼 준비]를 눌렀는지
            lastWiki = Date()
            wikiAsking = true
            Task { applyWiki(await api.peerWiki()); wikiAsking = false }
        } else if !multiMac && peerWiki != nil {
            peerWiki = nil
        }
        guard !polling else { return }
        polling = true
        Task {
            defer { polling = false }
            do {
                let list = try await api.sessions()
                apply(list)
                if let d = try? await api.devices() { applyDevices(d) }
                reachable = true
                problem = nil
            } catch APIError.unreachable {
                reachable = false
                problem = String(localized: "서버에 연결할 수 없습니다")
            } catch APIError.noToken {
                reachable = false
                problem = String(localized: "토큰 파일(~/.hatch/token)이 없습니다")
            } catch APIError.unauthorized {
                reachable = false
                problem = String(localized: "토큰이 맞지 않습니다")
            } catch {
                reachable = false
                problem = String(localized: "서버 응답을 읽지 못했습니다")
            }
            render()
            // 뚜껑 닫아도 계속: 일하는 세션(working·waiting) 수. 서버에 닿지 못하면 0(2분 뒤 끔)
            LidControl.shared.tick(working: reachable == true ? sessions.filter { $0.isWorking || $0.isWaiting }.count : 0)
        }
    }

    /// 이지 모드 작업 세션 알림을 그 일 하나로(DESIGN 「이지 모드 알림은 일 하나에 하나」).
    /// 확인할 것: 바로 띄운다(같은 카드는 바꿔 끼움). 마침: 그 일의 마지막 작업 세션이 마쳐 카드가 끝남일 때만 한 번
    /// (서버 카드 상태가 한 박자 늦을 수 있어 3초 뒤 한 번 더 본다). 카드를 못 찾으면 세션 글을 제목으로(번호 없이)
    private func easyNotify(_ s: Session, _ kind: Notifier.EasyKind, again: Bool = false) {
        let api = self.api
        Task {
            let card = await api.easyCard(of: s.id)
            let ticket = card?.ticket ?? s.id, title = card?.title ?? s.title
            switch kind {
            case .ask:
                easyWaits[s.id] = ticket
                notifier.postEasy(card: ticket, title: title, kind: .ask, session: s)
            case .done:
                if let card, card.state != "done" {
                    if !again && card.state == "working" { try? await Task.sleep(for: .seconds(3)); easyNotify(s, .done, again: true) }
                    return   // 다른 작업 세션이 아직 일하거나 확인을 기다림
                }
                notifier.postEasy(card: ticket, title: title, kind: .done, session: s)
            }
        }
    }

    /// 새 목록을 받아 알린다(M3: 전용 창은 웹 알림을 못 내므로 Mac 알림은 여기서 다 낸다).
    /// 확인 필요(새로 생김) · 답을 마침(일하는 중 → 쉬는 중) · 받은 메시지(늘어남) · 보내기 전 확인(늘어남).
    /// 웹 설정에서 끈 종류(ask·done)는 내지 않는다. 처음 읽은 목록으로는 알리지 않는다.
    private func apply(_ list: [Session]) {
        var waits: [String: String] = [:]
        for s in list where s.isWaiting {
            let key = (s.wait?.kind ?? "") + "|" + (s.wait?.text ?? "")
            waits[s.id] = key
            // 중대 결정(kind decide)은 DecideControl이 결정 id를 담아 따로 알린다(누르면 Touch ID).
            // Codex 훅 다시 믿기(kind hooks)는 승인할 것이 아니라 알리지 않는다(DESIGN 「Codex 훅 다시 믿기 필요」, 서버 푸시·웹·iOS와 같음)
            if !firstPoll, knownWaits[s.id] != key, !pushOff.contains("ask"), s.wait?.kind != "decide", s.wait?.kind != "hooks" {
                if AppMode.easy && s.easyWork == true { easyNotify(s, .ask) } else { notifier.post(s) }
            }
        }
        if !firstPoll {
            let before = Dictionary(sessions.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
            for s in list {
                guard let old = before[s.id] else { continue }
                if old.isWorking && s.isResting && !pushOff.contains("done") {
                    if AppMode.easy && s.easyWork == true { easyNotify(s, .done) } else { notifier.postDone(s) }
                }
                let (u0, u1) = (old.msgUnread ?? 0, s.msgUnread ?? 0), (p0, p1) = (old.msgPending ?? 0, s.msgPending ?? 0)
                if p1 > p0 || u1 > u0 { notifier.postMessages(s, unread: u1, pending: p1 > p0 ? p1 : 0) }
            }
        }
        for id in knownWaits.keys where waits[id] == nil {
            notifier.clear(id)
            if let t = easyWaits.removeValue(forKey: id), !easyWaits.values.contains(t) { notifier.clearEasy(t) }
        }
        knownWaits = waits
        firstPoll = false
        let changed = list != sessions
        sessions = list
        if changed && menuOpen { rebuildMenu() }
    }

    /// 새로 승인을 기다리는 기기가 생기면 알린다
    private func applyDevices(_ d: DeviceList) {
        let pending = Set(d.devices.filter { $0.pending == true }.map(\.id))
        for dev in d.devices where dev.pending == true && !knownPending.contains(dev.id) && !firstDevicePoll {
            notifier.postDevice(dev)
        }
        knownPending = pending
        firstDevicePoll = false
        if d != deviceList {
            deviceList = d
            if menuOpen { rebuildMenu() }
        }
    }
    private var firstDevicePoll = true

    /// 위키 열쇠 받기(1.2.0, WikiKey.swift): 일꾼 쪽 상태. 새로 offered가 되면 알리고, requested → ok가 되면 한 줄 띄운다
    private func applyWiki(_ w: PeerWiki?) {
        let was = peerWiki
        if let w, w.offered, was?.offered != true, let m = w.master {
            notifier.postLicense(id: "wiki-key", title: String(localized: "위키 열쇠 받기"),
                                 body: String(localized: "‘\(m.name)’에서 위키 열쇠를 보내려 합니다. 메뉴바에서 확인하고 받으세요."))
        }
        if was?.key?.state == "requested", w?.have == true {
            flash = (String(localized: "위키 열쇠를 받았습니다"), Date().addingTimeInterval(15), .note)
        }
        if w != was {
            peerWiki = w
            if menuOpen { rebuildMenu() }
        }
    }
    private var peerWiki: PeerWiki?
    private var wikiAccepting = false   // [받기]를 누르고 답을 기다리는 중(최대 20초)
    private var lastWiki = Date.distantPast
    private var wikiAsking = false
    private var pushOff: Set<String> = []
    private var lastPrefs = Date.distantPast
    private var lastFeatures = Date.distantPast
    /// 여러 Mac 입구를 그릴지(서버 GET /api/system features.multiMac). 없거나 실패면 false(MM1)
    private var multiMac = false
    /// 위키 열쇠 키체인 상태(서버 /api/system wikiKey): 거부·기다림·오류일 때만 값. 메뉴 맨 위 한 줄
    private var wikiKey: SystemFlags.WikiKey?
    private var lastLicense = Date.distantPast
    private var helperStuck = false   // M8: 다시 등록해도 서버가 응답 없음

    /// 체험 알림(M7): 남은 날이 3일 이하가 되면 1회, 체험이 끝나면 1회. 체험마다(trialEnd) 한 번씩만(UserDefaults에 기억)
    private func checkLicense(_ l: APIClient.License) {
        Updater.shared.note(l)   // 업데이트 기간 거르기(M9)
        guard let end = l.trialEnd, end > 0 else { return }
        let d = UserDefaults.standard
        if l.state == "trial", let left = l.daysLeft, left <= 3, !d.bool(forKey: "trialWarn.\(end)") {
            d.set(true, forKey: "trialWarn.\(end)")
            notifier.postLicense(id: "trial-warn", title: String(localized: "Railpunch 체험이 \(left)일 남았습니다"),
                                 body: String(localized: "체험이 끝나면 새 세션과 휴대폰 연결이 멈춥니다. 열린 세션과 기록은 그대로 볼 수 있습니다."))
        }
        if l.state == "expired", !d.bool(forKey: "trialEnd.\(end)") {
            d.set(true, forKey: "trialEnd.\(end)")
            notifier.postLicense(id: "trial-end", title: String(localized: "Railpunch 체험이 끝났습니다"),
                                 body: String(localized: "새 세션과 휴대폰 연결을 쓰려면 라이선스를 넣어 주세요. 기록·보관함·위키는 계속 볼 수 있습니다."))
        }
    }

    private func checkServices() {
        lastServiceCheck = Date()
        Task.detached(priority: .utility) {
            var out: [String: ServiceState] = [:]
            for s in Service.all { out[s.label] = Launchctl.state(s) }
            await MainActor.run { [out] in
                let changed = out != self.services
                self.services = out
                if changed && self.menuOpen { self.rebuildMenu() }
            }
        }
    }

    // MARK: 메뉴바 칸

    private var waiting: [Session] { sessions.filter(\.needsYou) }   // 권한 창 + 열린 질문(A13: 질문이 빨강·개수·메뉴에서 빠졌던 것)

    private func render() {
        guard let button = item.button else { return }
        let count = waiting.count + (deviceList?.devices.filter { $0.pending == true }.count ?? 0)
        let working = sessions.contains(where: \.isWorking) || sentPulse > Date()
        var img = Self.brandIcon(working: working, lid: LidControl.shared.on)

        let stamp = NSColor.systemRed   // 빨간 고무 도장 = 확인 필요
        if reachable == false {
            img = img.map { Self.tinted($0, .tertiaryLabelColor) }
            button.attributedTitle = NSAttributedString()
            button.toolTip = "Railpunch · \(problem ?? String(localized: "연결 안 됨"))"
        } else if count > 0 {
            img = img.map { Self.tinted($0, stamp) }
            button.attributedTitle = NSAttributedString(string: " \(count)", attributes: [
                .font: NSFont.monospacedDigitSystemFont(ofSize: 13, weight: .bold),
                .foregroundColor: stamp,
                .baselineOffset: 0.5,
            ])
            button.toolTip = String(localized: "Railpunch · 확인 필요 \(count)건")
        } else {
            img?.isTemplate = true
            button.attributedTitle = NSAttributedString()
            button.toolTip = working ? String(localized: "Railpunch · 일하는 중") : "Railpunch"
        }
        if LidControl.shared.on { button.toolTip = (button.toolTip ?? "Railpunch") + String(localized: " · 뚜껑 닫아도 계속 켜짐") }   // 아이콘 표식은 검토 그림 뒤
        button.image = img
        button.imagePosition = button.attributedTitle.length > 0 ? .imageLeading : .imageOnly
    }

    /// 브랜드 표 아이콘(brand/build.mjs가 만든 Resources/menubar-*.png, 템플릿). 앱 묶음 밖에서 돌면 SF Symbol로.
    /// lid: 뚜껑 닫아도 계속 켜짐이면 오른쪽 위 고리 표식 판(menubar-*-lid, 배포판만 묶는다. 없으면 보통 판)
    private static func brandIcon(working: Bool, lid: Bool = false) -> NSImage? {
        let name = working ? "menubar-working" : "menubar-idle"
        if let img = (lid ? Bundle.main.image(forResource: name + "-lid") : nil) ?? Bundle.main.image(forResource: name) {
            img.size = NSSize(width: 18, height: 18)
            img.isTemplate = true
            img.accessibilityDescription = "Railpunch"
            return img
        }
        let cfg = NSImage.SymbolConfiguration(pointSize: 14, weight: .medium)
        let img = NSImage(systemSymbolName: working ? "ticket.fill" : "ticket", accessibilityDescription: "Railpunch")?.withSymbolConfiguration(cfg)
        img?.isTemplate = true
        return img
    }

    /// 템플릿 아이콘을 한 색으로 칠한다(확인 필요 빨강, 연결 안 됨 흐린 회색).
    private static func tinted(_ src: NSImage, _ color: NSColor) -> NSImage {
        let out = NSImage(size: src.size, flipped: false) { rect in
            src.draw(in: rect)
            color.set()
            rect.fill(using: .sourceAtop)
            return true
        }
        out.isTemplate = false
        return out
    }

    // MARK: 메뉴

    func menuNeedsUpdate(_ menu: NSMenu) { rebuildMenu() }
    func menuWillOpen(_ menu: NSMenu) {
        menuOpen = true
        checkServices()
        notifier.refreshAllowed()
    }
    func menuDidClose(_ menu: NSMenu) { menuOpen = false }

    private func rebuildMenu() {
        menu.removeAllItems()

        // 맨 위 한 줄: 지금 상태
        if let f = flash, f.until > Date() {
            // 실패(.warn)는 경고 줄(앞 ● 빨강), 끝남·취소 알림(.note)은 ● 없이 labelColor(1.4.0, 검토 권고 — 성공 글에 「확인 필요」 점이 붙지 않게)
            menu.addItem(f.kind == .warn ? redInfo(f.text) : info(f.text, color: .labelColor))
        } else { flash = nil }
        // 뚜껑 닫아도 계속: 켜진 동안 늘 맨 위에 한 줄. 남은 잠자기 막기·허용 필요는 경고 줄(● 점만 빨강, 12/13 ui27)
        let lid = LidControl.shared
        if let t = lid.onLine {   // ●만 일하는 중 초록, 글은 labelColor(경고가 아니라 지금 돌고 있음, 검토)
            let it = info(t, color: .labelColor)
            let a = NSMutableAttributedString(attributedString: it.attributedTitle ?? NSAttributedString(string: t))
            a.addAttribute(.foregroundColor, value: Self.okGreen, range: NSRange(location: 0, length: 1))
            it.attributedTitle = a
            menu.addItem(it)
        }
        if lid.leftover {
            let l = action(String(localized: "● 잠자기 막기가 남아 있습니다 · 끄기"), #selector(lidClear))
            l.attributedTitle = redDotTitle(l.title)   // ● 점만 빨강(12/13 ui27)
            menu.addItem(l)
        }
        if lid.approvalNeeded {
            let l = action(String(localized: "● 뚜껑 도우미를 허용해야 합니다 · 로그인 항목 열기"), #selector(openLoginItems))
            l.attributedTitle = redDotTitle(l.title)   // ● 점만 빨강(12/13 ui27)
            menu.addItem(l)
        }
        decide.addStatus(to: menu)   // Touch ID 키 등록 대기·다른 키 경고(1.3.0 ⑦)
        if let k = HotKey.shared.failed {   // 부르기 창 단축키 등록 실패(DESIGN 「여는 법」): 다른 앱이 같은 키를 쓰고 있음
            let it = NSMenuItem(title: String(localized: "다른 앱이 \(k.title) 키를 쓰고 있습니다 · 바꾸기"), action: nil, keyEquivalent: "")
            it.attributedTitle = redDotTitle(it.title)   // 앞에 ● 붙이고 점만 빨강(12/13 ui27)
            it.submenu = summonKeyMenu()
            menu.addItem(it)
        }
        if reachable == false {
            menu.addItem(info("● " + (problem ?? String(localized: "연결 안 됨")), color: .secondaryLabelColor))
        } else if reachable == nil {
            menu.addItem(info(String(localized: "서버 확인 중…"), color: .secondaryLabelColor))
        }

        // 여러 Mac(MM1): 새 Mac 승인 카드 입구 · 이 Mac을 다루는 Mac
        if multiMac { addWikiKeySection(); addMacSection() }

        // 위키 열쇠 키체인(서버 /api/system wikiKey): 거부·기다림·오류일 때만 한 줄. 글은 서버 것 그대로
        if let k = wikiKey {
            menu.addItem(k.state == "waiting" ? info("● " + k.msg, color: .secondaryLabelColor) : redInfo("● " + k.msg))
            menu.addItem(.separator())
        }

        // 알림이 꺼져 있으면(시스템 설정에서 거부) 맨 위에 알리고 바로 설정으로
        if notifier.allowed == false {
            let n = action(String(localized: "● Mac 알림 꺼짐 · 시스템 설정에서 켜기"), #selector(openNotifySettings))
            n.attributedTitle = redDotTitle(n.title)
            menu.addItem(n)
            menu.addItem(.separator())
        }

        // 배포판: 서버 도우미가 로그인 항목에서 꺼져 있으면(사용자 허락 필요) 알리고 설정으로
        if Railpunch.release && helperStuck && ServerHelper.status == .enabled {
            let h = action(String(localized: "● 서버가 응답하지 않음 · 다시 시도"), #selector(retryHelper))
            h.attributedTitle = redDotTitle(h.title)
            menu.addItem(h)
            menu.addItem(info(String(localized: "계속되면 로그인 항목에서 Railpunch를 껐다 켜 주세요"), color: .secondaryLabelColor))
            menu.addItem(.separator())
        }
        if Railpunch.release && ServerHelper.status == .requiresApproval {
            let h = action(String(localized: "● 서버가 꺼져 있음 · 로그인 항목에서 Railpunch 허락"), #selector(openLoginItems))
            h.attributedTitle = redDotTitle(h.title)
            menu.addItem(h)
            menu.addItem(.separator())
        }

        // 확인 필요
        let waits = waiting
        if !waits.isEmpty {
            menu.addItem(.sectionHeader(title: String(localized: "확인 필요 \(waits.count)")))
            for s in waits { addWaiting(s) }
            menu.addItem(.separator())
        }

        // 일하는 중 + 열린 터미널
        let working = sessions.filter { $0.isWorking && !$0.hasAsk }   // 질문이 열린 세션은 위 확인 필요에만
        let shells = sessions.filter { !$0.isDone && ($0.state ?? "").isEmpty }
        if !working.isEmpty || !shells.isEmpty {
            menu.addItem(.sectionHeader(title: String(localized: "일하는 중")))
            for s in working { menu.addItem(sessionItem(s, label: String(localized: "일하는 중"))) }
            for s in shells { menu.addItem(sessionItem(s, label: String(localized: "터미널"))) }
        }

        // 쉬는 중: 답을 마치고 다음 지시를 기다리는 살아 있는 세션(최근 바뀐 것부터 5개). 끝남과 섞지 않는다(12/5 M1)
        let resting = sessions.filter { $0.isResting && !$0.hasAsk }.sorted { $0.lastChange > $1.lastChange }   // 묻고 턴을 마친 세션(idle+ask)은 위 확인 필요에만
        if !resting.isEmpty {
            menu.addItem(.sectionHeader(title: String(localized: "쉬는 중")))
            for s in resting.prefix(5) { menu.addItem(sessionItem(s, label: String(localized: "쉬는 중"))) }
            if resting.count > 5 { menu.addItem(info(String(localized: "외 \(resting.count - 5)개"), color: .secondaryLabelColor)) }
        }

        // 최근 30분 안에 끝난 것(닫혔거나 사람이 끝으로 정함, 최대 5개)
        let cutoff = Date().addingTimeInterval(-30 * 60)
        let done = sessions
            .filter { $0.isDone && $0.lastChange > cutoff }
            .sorted { $0.lastChange > $1.lastChange }
            .prefix(5)
        if !done.isEmpty {
            menu.addItem(.sectionHeader(title: String(localized: "최근 끝남")))
            for s in done { menu.addItem(sessionItem(s, label: String(localized: "끝남"))) }
        }
        if reachable == true && waits.isEmpty && working.isEmpty && shells.isEmpty && resting.isEmpty && done.isEmpty {
            menu.addItem(info(String(localized: "지금 열린 요청이 없습니다"), color: .secondaryLabelColor))
        }
        menu.addItem(.separator())

        menu.addItem(action(String(localized: "창 열기"), #selector(openWindow), key: "o"))
        let sk = SummonKey.current
        let summon = action(String(localized: "부르기 창"), #selector(openSummon), key: sk == .off || HotKey.shared.failed != nil ? "" : " ")   // 등록 실패면 키 표시 없음
        summon.keyEquivalentModifierMask = sk.menuMods
        menu.addItem(summon)
        menu.addItem(action(String(localized: "브라우저에서 열기"), #selector(openWeb)))
        // 휴대폰 짝은 「휴대폰 연결」 창 하나에서(DESIGN 「짝 맺기 정리」): 메뉴는 문 한 줄. 승인·짝 끊기·주소 복사는 창 안에서
        menu.addItem(pairItem())
        if multiMac && !(deviceList?.devices.contains(where: \.isMac) ?? false) {   // 일꾼인 Mac은 주인이 될 수 없다(사슬 금지)
            menu.addItem(action(String(localized: "Mac 추가…"), #selector(addMac)))
        }
        if let d = deviceList {
            let k = action(d.remote ? String(localized: "원격 접속 끄기 (킬 스위치)") : String(localized: "원격 접속 다시 켜기"), #selector(toggleRemote))
            if !d.remote { k.attributedTitle = redDotTitle(String(localized: "● 원격 접속 꺼짐 · 다시 켜기")) }
            menu.addItem(k)
        }
        menu.addItem(.separator())

        menu.addItem(servicesItem())
        menu.addItem(permissionsItem())
        menu.addItem(lidItem())
        menu.addItem(.separator())

        menu.addItem(soundItem())
        let keys = NSMenuItem(title: String(localized: "부르기 창 단축키 · \(SummonKey.current.title)"), action: nil, keyEquivalent: "")
        keys.submenu = summonKeyMenu()
        menu.addItem(keys)
        menu.addItem(action(String(localized: "둘러보기 다시 보기"), #selector(replayTour)))
        if Updater.shared.enabled {
            menu.addItem(action(String(localized: "업데이트 확인…"), #selector(checkUpdates)))
            if Updater.shared.renewNeeded {
                menu.addItem(action(String(localized: "새 판이 있습니다 · 업데이트 기간 갱신…"), #selector(renewUpdates)))   // 상태 색 없이 보통 글자(DESIGN.md)
            }
        }
        let login = action(String(localized: "로그인할 때 자동 실행"), #selector(toggleLogin))
        login.state = SMAppService.mainApp.status == .enabled ? .on : .off
        menu.addItem(login)
        if Railpunch.release { menu.addItem(action(String(localized: "Railpunch 완전히 끄기·제거…"), #selector(uninstall))) }
        menu.addItem(NSMenuItem(title: String(localized: "종료"), action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q"))
    }

    /// 확인 필요 세션 한 장 + 바로 답하는 줄들
    private func addWaiting(_ s: Session) {
        guard let wait = s.wait else {
            if let ask = s.ask { addAsk(s, ask) }
            return
        }
        let head = ticketItem(s.ticket, Text.truncate(wait.text, 48), tint: .secondaryLabelColor, dot: .systemRed)   // 빨강은 앞 ● 점만, 티켓 번호는 보조색(위젯 규칙과 같음)
        head.toolTip = "\(s.title)\n\n\(wait.text)"
        menu.addItem(head)

        if wait.kind == "decide" {   // 중대 결정: 서명 없는 허용은 없다 — Touch ID로 허용·거부만(Decide.swift)
            decide.addActions(for: s.id, to: menu)
            return
        }
        guard wait.answerable else {
            let m = info(String(localized: "Railpunch 터미널에서 직접 답하세요"), color: .secondaryLabelColor)
            m.indentationLevel = 1
            menu.addItem(m)
            return
        }
        func answer(_ title: String, _ choice: String, _ index: Int = 0) {
            let a = action(title, #selector(answerPicked(_:)))
            a.representedObject = AnswerRef(s.id, choice, index, reqId: wait.reqId ?? "")
            a.indentationLevel = 1
            menu.addItem(a)
        }
        switch wait.kind {
        case "permission":
            answer(String(localized: "허락"), "allow")
            answer(String(localized: "항상 허락"), "always")
            answer(String(localized: "거절"), "deny")
        case "question":
            for (i, o) in (wait.options ?? []).enumerated() { answer("\(i + 1). \(Text.truncate(o, 44))", "option", i) }
        default:
            break
        }
    }

    /// 「휴대폰 연결…」 한 줄. 기다리는 승인이 있으면 「휴대폰 연결… · 승인 기다림 N」(숫자 labelColor, 12/13 ui27). 누르면 창(메뉴 안에서 바로 승인하지 않는다)
    private func pairItem() -> NSMenuItem {
        let it = action(String(localized: "휴대폰 연결…"), #selector(openPair))
        let n = deviceList?.devices.filter { $0.pending == true && !(multiMac && $0.isMac) }.count ?? 0
        if n > 0 {
            let f = NSFont.menuFont(ofSize: 0)
            let t = NSMutableAttributedString(string: String(localized: "휴대폰 연결… · 승인 기다림 "), attributes: [.font: f])
            t.append(NSAttributedString(string: "\(n)", attributes: [.font: f, .foregroundColor: NSColor.labelColor]))   // 숫자도 빨강 빼기(12/13 ui27, ●는 붙이지 않음)
            it.attributedTitle = t
        }
        return it
    }

    /// 위키 열쇠 받기 입구(새 기기 승인 자리, 승인 카드와 같은 빨간 줄). 받은 뒤 번호 대조 중이면 번호 줄
    private func addWikiKeySection() {
        guard let w = peerWiki, let m = w.master else { return }
        if wikiAccepting {
            menu.addItem(.sectionHeader(title: String(localized: "위키 열쇠")))
            let it = NSMenuItem(title: String(localized: "\(m.name)에서 열쇠를 받는 중…"), action: nil, keyEquivalent: "")
            it.isEnabled = false
            menu.addItem(it)
            menu.addItem(.separator())
        } else if w.offered {
            menu.addItem(.sectionHeader(title: String(localized: "위키 열쇠")))
            let left = w.minutesLeft.map { String(localized: " · \($0)분 남음") } ?? ""
            let it = action(String(localized: "‘\(m.name)’ 위키 열쇠 받기…"), #selector(reviewWikiKey))
            it.attributedTitle = redDotTitle(it.title + left)   // 앞에 ● 점만 빨강(12/13 ui27)
            menu.addItem(it)
            menu.addItem(.separator())
        } else if w.requested, let fp = w.key?.fp {
            menu.addItem(.sectionHeader(title: String(localized: "위키 열쇠")))
            let it = action(String(localized: "번호 확인 중 · \(fp)"), #selector(showWikiNumber))
            it.toolTip = String(localized: "‘\(m.name)’ 화면에 같은 번호가 보이는지 확인하세요")
            menu.addItem(it)
            menu.addItem(.separator())
        }
    }

    /// [받기]·[거절] 카드 → 받으면 번호 대조 창
    @objc private func reviewWikiKey() {
        guard let w = peerWiki, w.offered, let m = w.master else { return }
        let answer = WikiKey.offerCard(master: m.name, minutesLeft: w.minutesLeft)
        Task {
            let api = self.api
            do {
                switch answer {
                case .accept:
                    wikiAccepting = true
                    defer { wikiAccepting = false }
                    let fp = try await api.wikiKeyAccept()
                    wikiAccepting = false
                    applyWiki(await api.peerWiki())
                    if await WikiKey.numberCard(master: m.name, fp: fp, state: { await api.peerWiki() }) == .refuse {
                        try await api.wikiKeyDecline()   // 번호가 달라 받지 않음 = 거절
                    }
                case .decline:
                    try await api.wikiKeyDecline()
                }
            } catch {
                flash = (answer == .accept ? WikiKey.acceptError(error, master: m.name) : String(localized: "거절하지 못했습니다"), Date().addingTimeInterval(15), .warn)
            }
            applyWiki(await api.peerWiki())
        }
    }

    /// 번호 대조 중 줄을 누르면 번호 창을 다시 연다
    @objc private func showWikiNumber() {
        guard let w = peerWiki, w.requested, let m = w.master, let fp = w.key?.fp else { return }
        Task {
            let api = self.api
            if await WikiKey.numberCard(master: m.name, fp: fp, state: { await api.peerWiki() }) == .refuse {
                do { try await api.wikiKeyDecline() } catch { flash = (String(localized: "거절하지 못했습니다"), Date().addingTimeInterval(15), .warn) }
            }
            applyWiki(await api.peerWiki())
        }
    }

    /// 여러 Mac 일꾼 쪽(MM1): 승인을 기다리는 Mac → 카드 입구, 승인된 Mac → 「이 Mac을 다루는 Mac」 칸
    private func addMacSection() {
        let macs = (deviceList?.devices ?? []).filter(\.isMac)
        guard !macs.isEmpty else { return }
        for d in macs where d.pending == true {
            menu.addItem(.sectionHeader(title: String(localized: "다른 컴퓨터에서 이 Mac 제어를 요청했습니다")))
            let it = action(String(localized: "‘\(d.name)’ 확인하고 허락하기…"), #selector(reviewMac(_:)))
            it.representedObject = d.id
            it.attributedTitle = redDotTitle(it.title)   // 앞에 ● 점만 빨강(12/13 ui27)
            menu.addItem(it)
            menu.addItem(.separator())
        }
        let ok = macs.filter { $0.pending != true }
        guard !ok.isEmpty else { return }
        menu.addItem(.sectionHeader(title: String(localized: "이 Mac을 제어하는 컴퓨터")))
        for d in ok {
            let on = deviceList?.online[d.id] == true
            menu.addItem(info("\(d.name) · \(MultiMac.linkText(online: on, lastSeen: d.lastSeen))", color: .labelColor))
            if on {
                for l in MultiMac.activityLines(deviceList?.activity?[d.id]) { menu.addItem(MultiMac.symbolItem(l.symbol, l.text)) }
            }
            let cut = action(String(localized: "\(d.name) 연결 끊기…"), #selector(disconnectMac(_:)))   // 12/10 사용자 낱말 결정: 「일꾼」 대신 이름(조사 없음), 확인 창 글은 그대로
            cut.representedObject = d.id
            cut.indentationLevel = 1
            menu.addItem(cut)
        }
        menu.addItem(.separator())
    }

    /// 열린 질문 한 장: 질문 글과 「창에서 답하기」. 누르면 그 티켓 창(답하기는 창에서)
    private func addAsk(_ s: Session, _ ask: SessionAsk) {
        let head = ticketItem(s.ticket, Text.truncate(ask.question, 48), tint: .secondaryLabelColor, dot: .systemRed)
        head.toolTip = "\(s.title)\n\n\(ask.question)"
        menu.addItem(head)
        let open = action(String(localized: "창에서 답하기…"), #selector(ticketPicked(_:)))
        open.representedObject = s.ticket
        open.indentationLevel = 1
        menu.addItem(open)
        menu.addItem(.separator())
    }

    private func sessionItem(_ s: Session, label: String) -> NSMenuItem {
        let it = ticketItem(s.ticket, Text.truncate(s.title, 40), trailing: label,
                            tint: label == String(localized: "일하는 중") ? .systemPurple : .secondaryLabelColor)
        it.toolTip = s.title
        return it
    }

    /// "D-03  내용 · 상태" 꼴의 한 줄. 누르면 그 티켓을 연다.
    private func ticketItem(_ ticket: String, _ text: String, trailing: String? = nil, tint: NSColor, dot: NSColor? = nil) -> NSMenuItem {
        let it = action("", #selector(ticketPicked(_:)))
        it.representedObject = ticket
        let line = NSMutableAttributedString()
        if let dot {   // 확인 필요: 빨강은 이 점만 맡는다(12/12 「빨강은 글자에서 뺀다」)
            line.append(NSAttributedString(string: "● ", attributes: [.font: NSFont.menuFont(ofSize: 13), .foregroundColor: dot]))
        }
        line.append(NSAttributedString(string: ticket, attributes: [
            .font: NSFont.monospacedSystemFont(ofSize: 12, weight: .bold), .foregroundColor: tint,
        ]))
        line.append(NSAttributedString(string: "  " + text, attributes: [.font: NSFont.menuFont(ofSize: 13)]))
        if let trailing {
            line.append(NSAttributedString(string: "  · " + trailing, attributes: [
                .font: NSFont.menuFont(ofSize: 11), .foregroundColor: NSColor.secondaryLabelColor,
            ]))
        }
        it.attributedTitle = line
        return it
    }

    private func servicesItem() -> NSMenuItem {
        let down = Service.all.filter { !(services[$0.label]?.isRunning ?? true) }
        let summary = services.isEmpty ? String(localized: "확인 중") : down.isEmpty ? String(localized: "모두 켜짐") : String(localized: "\(down.map(\.name).joined(separator: ", ")) 꺼짐")   // 한 문장 키(es·fr는 앞 이름 수·성에 맞춰 「꺼짐: …」 꼴, 검토)
        let top = NSMenuItem(title: String(localized: "서비스 · \(summary)"), action: nil, keyEquivalent: "")
        let sub = NSMenu()
        sub.autoenablesItems = false
        for s in Service.all {
            let st = services[s.label] ?? .unknown
            var text = "\(st.isRunning ? "●" : "○") \(s.name) · \(st.label)"
            if case .running(let pid?) = st { text += " (pid \(pid))" }
            sub.addItem(st.isRunning ? info(text, color: .labelColor) : redInfo(text))   // 꺼짐: 「○」만 빨강(12/13 ui27)
        }
        sub.addItem(.separator())
        for s in Service.all {
            let it = action(String(localized: "\(s.name) 다시 켜기"), #selector(restartService(_:)))
            it.representedObject = s.label
            it.isEnabled = services[s.label] != .notLoaded   // 등록 안 된 것은 여기서 올리지 않는다
            sub.addItem(it)
        }
        sub.addItem(.separator())
        sub.addItem(action(String(localized: "로그 폴더 열기"), #selector(openLogs)))
        top.submenu = sub
        return top
    }

    private func permissionsItem() -> NSMenuItem {
        let top = NSMenuItem(title: String(localized: "권한 미리 허락"), action: nil, keyEquivalent: "")
        let sub = NSMenu()
        sub.autoenablesItems = false
        for line in [
            String(localized: "에이전트가 macOS 권한 창에 막혀 멈추지 않도록"),
            String(localized: "아래 칸마다 \"+\"를 눌러 서버 파일을 넣어 두세요."),
            String(localized: "관리자 암호나 터미널 작업은 필요 없습니다."),
        ] { sub.addItem(info(line, color: .secondaryLabelColor)) }
        sub.addItem(info(String(localized: "넣을 파일: ~/dev/Railpunch/server/hatch-server"), color: .labelColor))
        sub.addItem(info(String(localized: "서버를 다시 빌드하면 다시 넣어야 할 수 있습니다."), color: .secondaryLabelColor))
        sub.addItem(.separator())
        sub.addItem(action(String(localized: "서버 파일 Finder에서 보기"), #selector(revealServer)))
        sub.addItem(action(String(localized: "서버 파일 경로 복사"), #selector(copyServerPath)))
        sub.addItem(.separator())
        for (i, p) in PrivacyPane.all.enumerated() {
            let it = action("", #selector(openPrivacy(_:)))
            it.tag = i
            let t = NSMutableAttributedString(string: p.title, attributes: [.font: NSFont.menuFont(ofSize: 13)])
            t.append(NSAttributedString(string: "  " + p.hint, attributes: [
                .font: NSFont.menuFont(ofSize: 11), .foregroundColor: NSColor.secondaryLabelColor,
            ]))
            it.attributedTitle = t
            sub.addItem(it)
        }
        top.submenu = sub
        return top
    }

    /// 「뚜껑 닫아도 계속」 하위 메뉴: 스위치 · 지금 까닭 · 기록 보기 · 도우미 지우기. 개발판은 흐린 한 줄
    private func lidItem() -> NSMenuItem {
        let lid = LidControl.shared
        let top = NSMenuItem(title: String(localized: "뚜껑 닫아도 계속 · \(lid.summary)"), action: nil, keyEquivalent: "")
        guard lid.available else { top.isEnabled = false; return top }
        let sub = NSMenu()
        sub.autoenablesItems = false
        let sw = action(String(localized: "뚜껑 닫아도 계속"), #selector(lidToggle))
        sw.state = lid.switchOn ? .on : .off
        sub.addItem(sw)
        sub.addItem(info(String(localized: "전원 어댑터에 연결돼 있고 일하는 세션이 있을 때만 켭니다"), color: .secondaryLabelColor))
        if let w = lid.waitLine { sub.addItem(info(w, color: .secondaryLabelColor)) }
        sub.addItem(.separator())
        sub.addItem(action(String(localized: "뚜껑 기록 보기"), #selector(lidLog)))
        sub.addItem(.separator())
        let rm = action(String(localized: "뚜껑 도우미 지우기"), #selector(lidRemove))   // 확인 없이 바로 지우므로 줄임표 없음
        rm.isEnabled = lid.status != .notRegistered && lid.status != .notFound
        sub.addItem(rm)
        top.submenu = sub
        return top
    }

    /// 일하는 중 초록(웹 --green #007a3d, 다크 #45d483)·도장 잉크(--stamp-ink #b42318, 다크 #ff6b62 — 검토 지정)
    static let okGreen = NSColor(name: nil) { a in
        a.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua ? NSColor(srgbRed: 0x45/255, green: 0xd4/255, blue: 0x83/255, alpha: 1)
            : NSColor(srgbRed: 0, green: 0x7a/255, blue: 0x3d/255, alpha: 1)
    }
    static let stampInk = NSColor(name: nil) { a in
        a.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua ? NSColor(srgbRed: 1, green: 0x6b/255, blue: 0x62/255, alpha: 1)
            : NSColor(srgbRed: 0xb4/255, green: 0x23/255, blue: 0x18/255, alpha: 1)
    }

    @objc private func lidToggle() { LidControl.shared.toggle() }
    @objc private func lidLog() { LidControl.shared.showLog() }
    @objc private func lidClear() { LidControl.shared.clearLeftover() }
    @objc private func lidRemove() {
        do { try LidControl.shared.remove() } catch {
            let a = NSAlert()
            a.messageText = String(localized: "뚜껑 도우미를 지우지 않았습니다")
            a.informativeText = String(localized: "잠자기 막기가 꺼졌는지 확인하지 못했습니다. 잠시 뒤 다시 해 보세요.\n계속되면 시스템 설정 → 일반 → 로그인 항목의 「백그라운드에서 허용」에서 Railpunch를 끌 수 있습니다.")   // 허용 창 칸 이름과 같게
            a.runModal()
        }
    }

    /// 경고 한 줄(누를 수 없음): ● 점만 systemRed, 글자는 labelColor
    private func redInfo(_ text: String) -> NSMenuItem {
        let it = info(text, color: .labelColor)
        it.attributedTitle = redDotTitle(text, font: NSFont.menuFont(ofSize: 12))
        return it
    }

    private func info(_ text: String, color: NSColor) -> NSMenuItem {
        let it = NSMenuItem(title: text, action: nil, keyEquivalent: "")
        it.attributedTitle = NSAttributedString(string: text, attributes: [
            .font: NSFont.menuFont(ofSize: 12), .foregroundColor: color,
        ])
        it.isEnabled = false
        return it
    }

    private func action(_ title: String, _ sel: Selector, key: String = "") -> NSMenuItem {
        let it = NSMenuItem(title: title, action: sel, keyEquivalent: key)
        it.target = self
        return it
    }

    // MARK: 동작

    @objc private func answerPicked(_ sender: NSMenuItem) {
        guard let a = sender.representedObject as? AnswerRef else { return }
        send(a)
    }

    private func send(_ a: AnswerRef) {
        Task {
            do {
                try await api.answer(a.session, choice: a.choice, index: a.index, reqId: a.reqId)
                notifier.clear(a.session)
            } catch {
                flash = (String(localized: "답을 보내지 못했습니다. Railpunch에서 직접 답해 주세요."), Date().addingTimeInterval(15), .warn)
            }
            poll()
        }
    }

    @objc private func ticketPicked(_ sender: NSMenuItem) {
        guard let t = sender.representedObject as? String else { return }
        openTicket(t)
    }

    private func openTicket(_ ticket: String) {
        WebWindow.shared.show(ticket: ticket.isEmpty ? nil : ticket)
    }

    @objc private func openPair() { WebWindow.shared.showPair() }   // 휴대폰 연결 작은 창(M11)

    /// 승인 카드(MM1). 「이 Mac」 지문은 서버 selfFp만, 「다룰 Mac」은 그 기기 열쇠에서. 하나라도 모르면 허락 꺼짐
    @objc private func reviewMac(_ sender: NSMenuItem) {
        guard let id = sender.representedObject as? String, let d = deviceList?.devices.first(where: { $0.id == id }) else { return }
        Task {
            let api = self.api
            let answer = await MultiMac.approvalCard(name: d.name) {
                guard let list = try? await api.devices() else { return (nil, nil) }
                let dev = list.devices.first { $0.id == id }
                let mine = list.selfFp.flatMap { $0.isEmpty ? nil : $0 }
                return (mine, MultiMac.keyFP(dev?.pub))
            }
            do {
                switch answer {
                case .allow: try await api.approve(id)
                case .reject: try await api.forget(id)
                }
            } catch {
                flash = (answer == .allow ? String(localized: "허락하지 못했습니다(10분이 지나 짝이 지워졌을 수 있습니다)") : String(localized: "거절하지 못했습니다"), Date().addingTimeInterval(15), .warn)
            }
            poll()
        }
    }

    /// [일꾼 연결 끊기](MM1): destructive 확인 뒤 기기를 지운다(서버가 연결을 바로 닫고 다음 연결을 거절)
    @objc private func disconnectMac(_ sender: NSMenuItem) {
        guard let id = sender.representedObject as? String, let d = deviceList?.devices.first(where: { $0.id == id }) else { return }
        guard MultiMac.confirmDisconnect(name: d.name) else { return }
        Task {
            do { try await api.forget(id) } catch { flash = (String(localized: "연결을 끊지 못했습니다"), Date().addingTimeInterval(15), .warn) }
            poll()
        }
    }

    /// 「Mac 추가…」(주인 쪽 입구, MM1): 전용 창 설정의 「Mac」 칸(웹 MacSettings, id set-macs)
    @objc private func addMac() { WebWindow.shared.show(path: "/", query: "settings=macs") }

    @objc private func toggleRemote() {
        guard let d = deviceList else { return }
        Task {
            do { try await api.setRemote(!d.remote) } catch {
                flash = (String(localized: "원격 접속을 바꾸지 못했습니다"), Date().addingTimeInterval(10), .warn)
            }
            poll()
        }
    }

    @objc private func openWindow() { WebWindow.shared.show() }
    @objc private func openSummon() { SummonPanel.shared.show() }

    /// 부르기 창 단축키 고르기(녹화 칸 대신 넷, ⌥Space 기본, 끌 수 있음)
    private func summonKeyMenu() -> NSMenu {
        let sub = NSMenu()
        for k in SummonKey.allCases {
            let it = action(k.title, #selector(pickSummonKey(_:)))
            it.representedObject = k.rawValue
            it.state = SummonKey.current == k ? .on : .off
            sub.addItem(it)
        }
        sub.addItem(.separator())
        sub.addItem(info(String(localized: "다른 앱이 같은 키를 쓰면 등록되지 않습니다. 다른 키를 고르세요"), color: .secondaryLabelColor))
        return sub
    }
    @objc private func pickSummonKey(_ sender: NSMenuItem) {
        guard let raw = sender.representedObject as? String, let k = SummonKey(rawValue: raw) else { return }
        SummonKey.current = k
        HotKey.shared.change(k)
        if let f = HotKey.shared.failed { flash = (String(localized: "다른 앱이 \(f.title) 키를 쓰고 있습니다"), Date().addingTimeInterval(8), .warn) }
    }

    /// 부르기 창에서 보냄: 아이콘을 3초 동안 「일하는 중」으로(다음 목록이 오면 실제 상태로)
    private func pulseWorking() {
        sentPulse = Date().addingTimeInterval(3)
        render()
        DispatchQueue.main.asyncAfter(deadline: .now() + 3.1) { [weak self] in self?.render() }
    }
    /// 「알림 소리」: 종류별 켜기·끄기(소리만, 알림 배너는 그대로)
    private func soundItem() -> NSMenuItem {
        let top = NSMenuItem(title: String(localized: "알림 소리"), action: nil, keyEquivalent: "")
        let sub = NSMenu()
        for (kind, title) in Sound.kinds {
            let it = action(title, #selector(toggleSound(_:)))
            it.representedObject = kind
            it.state = Sound.on(kind) ? .on : .off
            sub.addItem(it)
        }
        sub.addItem(.separator())
        sub.addItem(info(String(localized: "전용 창을 보고 있을 때는 화면이 소리를 냅니다"), color: .secondaryLabelColor))
        top.submenu = sub
        return top
    }

    @objc private func toggleSound(_ sender: NSMenuItem) {
        guard let k = sender.representedObject as? String else { return }
        Sound.set(k, !Sound.on(k))
    }

    @objc private func uninstall() { Uninstall.run() }
    @objc private func openLoginItems() { SMAppService.openSystemSettingsLoginItems() }
    @objc private func checkUpdates() { Updater.shared.checkNow() }
    /// 갱신은 이 라이선스에 묶인 결제(새 구매 /buy가 아님). 주소를 못 받으면 전용 창 설정 → 라이선스
    @objc private func renewUpdates() {
        Task {
            if let u = try? await api.licenseRenewURL(), u.scheme == "https" { WebWindow.external(u) }
            else { WebWindow.shared.show(path: "/", query: "settings=license") }
        }
    }
    /// 사용자가 누를 때만 한 번 더(자동 반복 없음)
    @objc private func retryHelper() {
        Task { [weak self] in
            let ok = await ServerHelper.repairIfStuck()
            self?.helperStuck = !ok
            self?.render()
        }
    }
    @objc private func openNotifySettings() { NSWorkspace.shared.open(Notifier.settingsURL) }

    func applicationDidBecomeActive(_ notification: Notification) { notifier.refreshAllowed() }
    @objc private func openWeb() { NSWorkspace.shared.open(Railpunch.webURL()) }

    @objc private func restartService(_ sender: NSMenuItem) {
        guard let label = sender.representedObject as? String,
              let s = Service.all.first(where: { $0.label == label }) else { return }
        services[label] = .unknown
        Task.detached(priority: .userInitiated) {
            let ok = Launchctl.restart(s)
            await MainActor.run {
                if !ok { self.flash = (String(localized: "\(s.name)을(를) 다시 켜지 못했습니다"), Date().addingTimeInterval(15), .warn) }
                self.checkServices()
            }
        }
    }

    @objc private func openLogs() { NSWorkspace.shared.open(Railpunch.logDir) }

    @objc private func revealServer() {
        NSWorkspace.shared.activateFileViewerSelecting([Railpunch.serverBinary])
    }

    @objc private func copyServerPath() {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(Railpunch.serverBinary.path, forType: .string)
    }

    @objc private func openPrivacy(_ sender: NSMenuItem) {
        guard PrivacyPane.all.indices.contains(sender.tag) else { return }
        NSWorkspace.shared.open(PrivacyPane.all[sender.tag].url)
    }

    @objc private func toggleLogin() {
        do {
            if SMAppService.mainApp.status == .enabled {
                try SMAppService.mainApp.unregister()
            } else {
                try SMAppService.mainApp.register()
            }
        } catch {
            flash = (String(localized: "로그인 자동 실행을 바꾸지 못했습니다"), Date().addingTimeInterval(15), .warn)
        }
    }
}

/// 알림 효과음 켜기·끄기(M6). 기본 켬은 확인 필요·답을 마침 둘(PRODUCT.md 14번), 나머지는 메뉴에서 켠다
enum Sound {
    static let kinds: [(String, String)] = [("ask", String(localized: "확인 필요")), ("done", String(localized: "답을 마침")), ("msg", String(localized: "메시지(받음·보내기 전 확인)")), ("device", String(localized: "휴대폰 승인"))]
    private static let defaults: Set<String> = ["ask", "done"]
    static func on(_ kind: String) -> Bool {
        UserDefaults.standard.object(forKey: "sound.\(kind)") as? Bool ?? defaults.contains(kind)
    }
    static func set(_ kind: String, _ v: Bool) { UserDefaults.standard.set(v, forKey: "sound.\(kind)") }
}

/// 12/12 「빨강은 글자에서 뺀다」(DESIGN 「빨강은 글자에서 빼고 아이콘·선에만」, 메뉴바는 12/13 ui26·ui27):
/// 경고 줄은 맨 앞 ●(또는 ○) 한 글자만 systemRed(다크·밝게·대비 증가에 맞춰 시스템이 바꿈), 글자는 labelColor. 글이 ●·○로 시작하지 않으면 「● 」를 붙인다.
/// 글꼴을 주지 않으면 메뉴 기본(menuFont)을 쓴다.
func redDotTitle(_ text: String, font: NSFont? = nil) -> NSAttributedString {
    let mark = text.hasPrefix("○") ? "○" : "●"
    let body = text.hasPrefix(mark) ? String(text.dropFirst()) : " " + text
    let base: [NSAttributedString.Key: Any] = [.foregroundColor: NSColor.labelColor, .font: font ?? NSFont.menuFont(ofSize: 0)]
    let out = NSMutableAttributedString(string: mark, attributes: base.merging([.foregroundColor: NSColor.systemRed]) { _, b in b })
    out.append(NSAttributedString(string: body, attributes: base))
    return out
}

/// 메뉴 맨 위 flash 한 줄의 종류(1.4.0): warn = 실패·막힘(앞 ● systemRed), note = 끝남·취소 알림(● 없음, labelColor)
enum FlashKind { case warn, note }

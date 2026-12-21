import AppKit
import CryptoKit
import Foundation
import LocalAuthentication
import SECore
import Security

// MARK: - 중대 결정 관문 Mac 쪽(1.3.0 ⑦·⑧, 설계 문서 A-3·⑥ 감사 반영 칸)
// - 「허용」은 이 앱의 Secure Enclave 키 서명(.userPresence: Touch ID, 없으면 Mac 로그인 암호)으로만. 서명 없는 허용 단추는 없다
//   (세션이 주 토큰을 읽을 수 있어서 — 토큰만으로는 통과할 수 없어야 한다). 거부는 누구나(관문 없음).
// - 키는 용도별로 따로: 이 키(「Railpunch decide key」)는 결정 허용 전용, SSH SE 키(railpunch-se 도우미)와 항목·키가 다르다.
//   키 덩어리(SE가 감싼 개인 키, 이 Mac SE에서만 풀림)는 이 앱의 파일 키체인 항목에만(기본 ACL = 이 앱 코드 서명).
// - 공개 키 등록은 「신청」: 효력은 서버가 정한다(휴대폰 관문 통과 또는 10분 뒤). 신청 중에는 메뉴에 계속 보이고,
//   서버에 있는 신청·등록 키의 지문이 이 앱 키와 다르면 경고와 「취소」를 띄운다(막지는 못하고 알아채게).
// - Mac 화면 [Touch ID로 허용](12/11): 화면 단추는 서버에 「Touch ID 창을 띄워 달라」는 요청만 남긴다. 이 앱이 긴 대기
//   (GET /api/decide/touch/wait, 요청이 오면 서버가 바로 깨움)나 2초 pending의 touch 칸으로 보고 곧바로 아래 allow와 같은
//   Touch ID 창 → SE 서명 길을 탄다. 취소·실패는 /touch/end로 알려 화면이 다시 누를 수 있게 한다. 허용 판정은 늘 서명뿐.

enum DecideKey {
    static let service = "Railpunch decide key"
    static let account = "se-p256"

    enum Failure: Error { case unavailable, keychain(OSStatus), invalid, denied }

    private static var query: [String: Any] {
        // kSecUseDataProtectionKeychain 없음: 파일 기반 로그인 키체인, 기본 ACL = 만든 앱(이 앱)
        [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: service, kSecAttrAccount as String: account]
    }

    private static func readBlob() throws -> Data? {
        var q = query
        q[kSecReturnData as String] = true
        q[kSecMatchLimit as String] = kSecMatchLimitOne
        var out: CFTypeRef?
        let st = SecItemCopyMatching(q as CFDictionary, &out)
        if st == errSecItemNotFound { return nil }
        guard st == errSecSuccess, let d = out as? Data, !d.isEmpty else { throw Failure.keychain(st) }
        return d
    }

    /// 공개 키(X9.63 65B). 키가 없으면 nil — 만들지 않는다.
    static func publicKey() throws -> Data? {
        guard SecureEnclave.isAvailable else { throw Failure.unavailable }
        guard let blob = try readBlob() else { return nil }
        do { return try SecureEnclave.P256.Signing.PrivateKey(dataRepresentation: blob).publicKey.x963Representation }
        catch { throw Failure.invalid }
    }

    /// 없으면 만든다(Touch ID 필요 키). 돌려주는 것은 공개 키뿐.
    static func ensure() throws -> Data {
        if let p = try publicKey() { return p }
        var err: Unmanaged<CFError>?
        guard let ac = SecAccessControlCreateWithFlags(nil, kSecAttrAccessibleWhenUnlockedThisDeviceOnly,
                                                       [.privateKeyUsage, .userPresence], &err) else { throw Failure.invalid }
        let k: SecureEnclave.P256.Signing.PrivateKey
        do { k = try SecureEnclave.P256.Signing.PrivateKey(accessControl: ac) } catch { throw Failure.invalid }
        var q = query
        q[kSecValueData as String] = k.dataRepresentation
        q[kSecAttrLabel as String] = service
        let st = SecItemAdd(q as CFDictionary, nil)
        guard st == errSecSuccess else { throw Failure.keychain(st) }
        return k.publicKey.x963Representation
    }

    /// Touch ID(없으면 로그인 암호) 한 번. 이 인증으로 아래 sign을 창 없이 한두 번 쓴다(⑥ 감사 nit: Touch ID를 기다리는 사이
    /// nonce가 끝나면 새 nonce로 다시 서명해야 해서 — 사람 확인은 한 번, 서명은 결정 해시가 그대로일 때만).
    static func authenticate(reason: String) async throws -> AuthBox {
        guard SecureEnclave.isAvailable else { throw Failure.unavailable }
        let ctx = LAContext()
        ctx.localizedReason = reason
        do { _ = try await ctx.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: reason) }
        catch { throw Failure.denied }
        return AuthBox(ctx: ctx)
    }

    /// LAContext를 Task 사이로 넘기는 상자(한 결정 허용 안에서만 쓰고 버린다)
    struct AuthBox: @unchecked Sendable { let ctx: LAContext }

    /// 결정 한 건 서명(DER). 인증된 context로 — 창이 다시 뜨지 않는다.
    static func sign(_ msg: Data, auth: AuthBox) throws -> Data {
        guard let blob = try readBlob() else { throw Failure.invalid }
        let k: SecureEnclave.P256.Signing.PrivateKey
        do { k = try SecureEnclave.P256.Signing.PrivateKey(dataRepresentation: blob, authenticationContext: auth.ctx) }
        catch { throw Failure.invalid }
        do { return try k.signature(for: msg).derRepresentation }
        catch {
            let e = error as NSError
            if e.domain == LAError.errorDomain || (e.domain == "CryptoTokenKit" && [-4, -5, -9].contains(e.code)) { throw Failure.denied }
            throw Failure.invalid
        }
    }
}

@MainActor
final class DecideControl: NSObject {
    private let api: APIClient
    private let notifier: Notifier
    /// 메뉴 맨 위 한 줄(결과·오류)과 다시 그리기 — StatusBar가 채운다. 실패는 .warn(앞 ● 빨강), 끝남·취소 알림은 .note(● 없음, 1.4.0)
    var onFlash: ((String, FlashKind) -> Void)?
    private func warn(_ t: String) { onFlash?(t, .warn) }
    private func note(_ t: String) { onFlash?(t, .note) }
    var onChange: (() -> Void)?

    private(set) var items: [DecideItem] = []
    private(set) var pgItems: [PGOffItem] = []   // 휴대폰 입력 본인 확인 끄기 신청(Touch ID로 바로 끄기)
    private var pgSupported = true
    private var pgKnown: Set<String> = []
    private var pgFirst = true
    private(set) var key: DecideKeyState?
    private var supported = true          // 서버에 ⑦ 경로가 없으면(404) 아무것도 하지 않는다(retryAt에 다시 봄)
    private var retryAt = Date.distantPast
    private var myFP: String?
    private var keyProblem: String?       // SE 없음·키체인 거부 등 한 줄
    private var fetching = false
    private var lastKey = Date.distantPast
    private var lastRequest = Date.distantPast
    private var known: Set<String> = []
    private var first = true
    private var signing: Set<String> = []
    private var touchSeen = TouchSeen()      // 처리한 Touch ID 창 요청(결정 id·서버 seq 짝, 서버 재시작에도 새 요청을 받게, SECore)
    private var touchLoop: Task<Void, Never>?

    init(api: APIClient, notifier: Notifier) {
        self.api = api
        self.notifier = notifier
    }

    /// StatusBar.poll(2초)마다
    func tick() {
        guard !fetching, supported || Date() > retryAt else { return }
        fetching = true
        Task {
            defer { fetching = false }
            let got: [DecideItem]?
            do { got = try await api.decidePending() } catch { return }   // 서버 없음 등: 다음 tick에 다시
            guard let list = got else {   // 404: ⑦ 경로가 없는 서버. 1분마다만 다시 본다
                if supported { supported = false; items = []; key = nil; onChange?() }
                retryAt = Date().addingTimeInterval(60)
                return
            }
            supported = true
            startTouchLoop()
            apply(list)
            if pgSupported || Date() > retryAt {
                do {
                    if let pg = try await api.decidePGOff() { pgSupported = true; applyPG(pg) }
                    else if pgSupported { pgSupported = false; applyPG([]) }   // 404: 그 경로 없는 서버(1분마다 다시)
                } catch {}
            }
            if Date().timeIntervalSince(lastKey) > 5 || (key?.pending != nil && Date().timeIntervalSince(lastKey) > 2) {
                lastKey = Date()
                if let k = try? await api.decideKey() {
                    if k != key { key = k; onChange?() }
                    await register()
                }
            }
        }
    }

    private func apply(_ list: [DecideItem]) {
        let ids = Set(list.map(\.id))
        if !first {
            for it in list where !known.contains(it.id) { notifier.postDecide(it) }
        }
        for gone in known.subtracting(ids) { notifier.clearDecide(gone) }
        known = ids
        first = false
        if list != items { items = list; onChange?() }
        // Mac 화면이 남긴 Touch ID 창 요청(긴 대기를 못 쓸 때의 대체 길, 2초 안)
        for it in list.filter({ $0.touch != nil }).sorted(by: { $0.touch! < $1.touch! }) { handleTouch(it.id, seq: it.touch!) }
    }

    /// 긴 대기 고리: 서버가 Touch ID 창 요청을 받는 즉시 깨워 준다(1초 안쪽). 404(옛 서버)면 1분 쉬고, 끊기면 2초 뒤 다시.
    private func startTouchLoop() {
        guard touchLoop == nil else { return }
        touchLoop = Task { [weak self] in
            while !Task.isCancelled {
                guard let self else { return }
                let got: [DecideTouchItem]??
                do { got = .some(try await self.api.decideTouchWait(after: self.touchSeen.after)) } catch { got = nil }
                switch got {
                case .some(.some(let list)):
                    var fresh = false
                    for it in list.sorted(by: { $0.seq < $1.seq }) where self.handleTouch(it.id, seq: it.seq) { fresh = true }
                    // 이미 처리한 요청만 돌아왔으면(재시작 뒤 after가 내려간 경우 등) 바로 다시 묻지 않는다
                    if !list.isEmpty && !fresh { try? await Task.sleep(for: .seconds(1)) }
                case .some(.none):
                    try? await Task.sleep(for: .seconds(60))
                case .none:
                    try? await Task.sleep(for: .seconds(2))
                }
            }
        }
    }

    /// Touch ID 창 요청 한 건: 목록에 아직 없으면 바로 다시 읽고(2초 tick을 기다리지 않음) Touch ID 창을 띄운다.
    @discardableResult
    private func handleTouch(_ id: String, seq: Int64) -> Bool {
        guard touchSeen.take(id: id, seq: seq) else { return false }
        Task {
            if !items.contains(where: { $0.id == id }), let list = (try? await api.decidePending()) ?? nil { apply(list) }
            allow(id, touchSeq: seq)
        }
        return true
    }

    private func touchEnd(_ id: String, seq: Int64?, _ why: String) {
        guard let seq else { return }
        Task { try? await api.decideTouchEnd(id, seq: seq, why: why) }
    }

    private func applyPG(_ list: [PGOffItem]) {
        let ids = Set(list.map(\.project))
        if !pgFirst { for p in list where !pgKnown.contains(p.project) { notifier.postPGOff(p) } }
        for gone in pgKnown.subtracting(ids) { notifier.clearPGOff(gone) }
        pgKnown = ids
        pgFirst = false
        if list != pgItems { pgItems = list; onChange?() }
    }

    /// 이 앱 키가 없으면 만들고, 서버에 키도 신청도 없으면 신청한다(TOFU — 사용자가 먼저 등록하게 앱이 켜지자마자).
    private func register() async {
        if myFP == nil && keyProblem == nil {
            do {
                if let p = try DecideKey.publicKey() { myFP = DecideMsg.fingerprint(x963: p) }
            } catch { setProblem(error) }
        }
        guard let k = key, k.broken != true, k.state == "none", k.pending == nil, keyProblem == nil,
              Date().timeIntervalSince(lastRequest) > 60 else { return }
        lastRequest = Date()
        do {
            let pub = try DecideKey.ensure()
            myFP = DecideMsg.fingerprint(x963: pub)
            try await api.decideKeyRequest(pub: pub.base64EncodedString())
            lastKey = .distantPast
        } catch let e as DecideKey.Failure {
            setProblem(e)
        } catch {
            // 서버 409(이미 신청 있음) 등: 다음 상태 읽기에서 보인다
        }
    }

    private func setProblem(_ e: Error) {
        switch e as? DecideKey.Failure {
        case .unavailable?: keyProblem = String(localized: "이 Mac에는 Secure Enclave가 없어 Touch ID 허용을 쓸 수 없습니다(휴대폰에서 확인)")
        case .keychain?: keyProblem = String(localized: "키체인 접근을 허락해야 Touch ID 허용 키를 쓸 수 있습니다")
        default: keyProblem = String(localized: "Touch ID 허용 키를 쓸 수 없습니다")
        }
        onChange?()
    }

    /// 이 앱 키로 허용할 수 있나(서버에 등록돼 효력이 있고 지문이 같음)
    private var canAllow: Bool { key?.state == "active" && myFP != nil && key?.fp == myFP }

    func item(forSession id: String) -> DecideItem? { items.first { $0.sess == id } }

    // MARK: 메뉴

    /// 키 상태 줄(문제·신청 중일 때만). 뚜껑 줄 아래, 세션 목록 위
    func addStatus(to menu: NSMenu) {
        guard supported, let k = key else { return }
        var lines: [NSMenuItem] = []
        if k.broken == true {
            lines.append(redLine(String(localized: "● 결정 관문 파일(decide.json)을 읽지 못했습니다 — 서버 로그 확인")))
        }
        if let p = k.pending {
            if let mine = myFP, p.fp != mine {
                lines.append(redLine(String(localized: "● 이 Mac 앱이 만든 키가 아닌 Touch ID 키 등록 신청이 있습니다(지문 \(p.fp))")))
                lines.append(act(String(localized: "   신청 취소"), #selector(cancelKey)))
            } else {
                let when: String
                if p.phoneOnly == true || p.until == nil {
                    when = String(localized: "휴대폰에서 본인 확인하면 켜집니다")
                } else {
                    let m = max(0, Int(ceil(p.until!.timeIntervalSinceNow / 60)))
                    when = String(localized: "\(m)분 뒤 켜집니다")
                }
                lines.append(line(String(localized: "● Touch ID 키 등록 대기 중 · \(when)"), .secondaryLabelColor))
                if let g = DecideMsg.groupedFP(p.fp) { lines.append(monoLine("   " + g)) }   // 휴대폰 신청 카드와 맞춰 보기
                lines.append(act(String(localized: "   등록 신청 취소"), #selector(cancelKey)))
            }
        } else if k.state == "active", let mine = myFP, k.fp != mine {
            lines.append(redLine(String(localized: "● 등록된 Touch ID 키가 이 Mac 앱 키와 다릅니다(지문 \(k.fp ?? "?")) — 휴대폰에서만 허용하세요")))
        }
        if let p = keyProblem, !items.isEmpty || k.state == "none" {
            lines.append(line("● " + p, .secondaryLabelColor))
        }
        for p in pgItems {
            lines.append(redLine(String(localized: "● \(Text.truncate(p.name ?? p.project, 30)) 휴대폰 입력 본인 확인 끄기 신청")))
            let a = act(canAllow ? String(localized: "   Touch ID로 끄기…") : String(localized: "   Touch ID로 끄기(키 등록 전 — 기다림·휴대폰으로)"), #selector(pgPicked(_:)))
            a.isEnabled = canAllow && !(p.nonce ?? "").isEmpty && !signing.contains(p.ref)
            a.representedObject = p.project
            lines.append(a)
        }
        guard !lines.isEmpty else { return }
        lines.forEach(menu.addItem)
        menu.addItem(.separator())
    }

    /// 확인 필요 세션(wait.kind "decide") 아래 두 줄: Touch ID로 허용 · 거부
    func addActions(for sessionID: String, to menu: NSMenu) {
        guard let it = item(forSession: sessionID) else {
            let m = line(String(localized: "중대 결정 — 잠시 뒤 다시 열어 주세요"), .secondaryLabelColor)
            m.indentationLevel = 1
            menu.addItem(m)
            return
        }
        let tooLong = it.tooLong == true
        let allow = act(tooLong ? String(localized: "허용할 수 없음(명령이 너무 김) — 거부만 할 수 있습니다")
                        : canAllow ? String(localized: "Touch ID로 허용…") : String(localized: "Touch ID로 허용(키 등록 전 — 휴대폰에서 확인)"), #selector(allowPicked(_:)))
        allow.isEnabled = !tooLong && canAllow && !signing.contains(it.id)
        allow.representedObject = it.id
        allow.indentationLevel = 1
        let deny = act(String(localized: "거부"), #selector(denyPicked(_:)))
        deny.representedObject = it.id
        deny.indentationLevel = 1
        menu.addItem(allow)
        menu.addItem(deny)
    }

    private func monoLine(_ t: String) -> NSMenuItem {
        let it = NSMenuItem(title: t, action: nil, keyEquivalent: "")
        let f = NSFont(name: "GeistMono-Regular", size: 12) ?? .monospacedSystemFont(ofSize: 12, weight: .regular)
        it.attributedTitle = NSAttributedString(string: t, attributes: [.foregroundColor: NSColor.labelColor, .font: f])
        return it
    }

    /// 경고 줄: ● 점만 systemRed, 글자는 labelColor(12/12 「빨강은 글자에서 뺀다」, 12/13 ui26·ui27)
    private func redLine(_ t: String) -> NSMenuItem {
        let it = NSMenuItem(title: t, action: nil, keyEquivalent: "")
        it.attributedTitle = redDotTitle(t, font: NSFont.menuFont(ofSize: 0))
        it.isEnabled = false
        return it
    }

    private func line(_ t: String, _ c: NSColor) -> NSMenuItem {
        let it = NSMenuItem(title: t, action: nil, keyEquivalent: "")
        it.attributedTitle = NSAttributedString(string: t, attributes: [.foregroundColor: c, .font: NSFont.menuFont(ofSize: 0)])
        it.isEnabled = false
        return it
    }

    private func act(_ t: String, _ sel: Selector) -> NSMenuItem {
        let it = NSMenuItem(title: t, action: sel, keyEquivalent: "")
        it.target = self
        return it
    }

    @objc private func allowPicked(_ sender: NSMenuItem) { if let id = sender.representedObject as? String { allow(id) } }
    @objc private func pgPicked(_ sender: NSMenuItem) { if let p = sender.representedObject as? String { phonegateOff(p) } }
    @objc private func denyPicked(_ sender: NSMenuItem) { if let id = sender.representedObject as? String { deny(id) } }

    @objc private func cancelKey() {
        Task {
            do { try await api.decideKeyCancel(); note(String(localized: "Touch ID 키 등록 신청을 취소했습니다")) }
            catch { warn(String(localized: "등록 신청을 취소하지 못했습니다")) }
            lastKey = .distantPast
            lastRequest = Date()   // 바로 다시 신청하지 않는다(1분 뒤)
        }
    }

    // MARK: 허용·거부

    /// 알림을 누르거나 메뉴에서 고르면: Touch ID 창(이유 = 결정 문구) → 서명 → 서버(signFlow).
    /// touchSeq: Mac 화면 [Touch ID로 허용]에서 왔으면 그 요청 번호(취소·실패를 서버에 알려 화면이 다시 누를 수 있게).
    func allow(_ id: String, touchSeq: Int64? = nil) {
        guard let it = items.first(where: { $0.id == id }) else { note(String(localized: "이미 끝난 결정입니다")); return }
        guard it.tooLong != true else { touchEnd(id, seq: touchSeq, "fail"); warn(String(localized: "명령이 너무 길어 허용할 수 없습니다 — 거부만 할 수 있습니다")); return }
        let label = it.ticket ?? it.sess
        signFlow(ref: it.id, hash: it.hash, nonce: it.nonce,
                 reason: DecideMsg.decideReason(ticket: label, rules: (it.rules ?? []).map(\.text), command: it.reason ?? it.text),
                 done: String(localized: "\(label) 중대 결정을 허용했습니다"),
                 fresh: { [api] in
                     let list: [DecideItem]? = (try? await api.decidePending()) ?? nil
                     guard let n = list?.first(where: { $0.id == it.id }) else { return nil }
                     return (n.nonce, n.hash)
                 },
                 post: { [api] nonce, sig in try await api.decideAllow(it.id, nonce: nonce, sig: sig) },
                 clear: { [notifier] in notifier.clearDecide(it.id) },
                 ended: { [weak self] why in self?.touchEnd(it.id, seq: touchSeq, why) })
    }

    /// 휴대폰 입력 본인 확인 끄기(Mac 화면에서 신청한 것): Touch ID → 서명("pg:"+프로젝트) → POST phonegate {on:false}.
    func phonegateOff(_ project: String) {
        guard let p = pgItems.first(where: { $0.project == project }) else { note(String(localized: "이미 끝났거나 취소된 신청입니다")); return }
        let name = p.name ?? p.project
        signFlow(ref: p.ref, hash: p.hash, nonce: p.nonce ?? "",
                 reason: DecideMsg.reason(String(localized: "휴대폰 입력 본인 확인 끄기: \(name)")),
                 done: String(localized: "\(Text.truncate(name, 30)) 휴대폰 입력 본인 확인을 껐습니다"),
                 fresh: { [api] in
                     let list: [PGOffItem]? = (try? await api.decidePGOff()) ?? nil
                     guard let n = list?.first(where: { $0.project == project }), let nonce = n.nonce, !nonce.isEmpty else { return nil }
                     return (nonce, n.hash)
                 },
                 post: { [api] nonce, sig in try await api.phonegateOff(project, nonce: nonce, sig: sig) },
                 clear: { [notifier] in notifier.clearPGOff(project) })
    }

    /// 공용 서명 흐름: Touch ID 한 번(evaluatePolicy) → 서명 직전에 다시 읽어 새 nonce(해시가 처음과 같을 때만) → 그 인증으로 창 없이 서명 →
    /// 서버. 403(서명 틀림·nonce 끝남 — 서버는 틀린 서명에 nonce를 쓰지 않음)이면 한 번만 다시 읽어 다시 서명. 404면 이미 끝남.
    private func signFlow(ref: String, hash: String, nonce: String, reason: String, done: String,
                          fresh: @escaping () async -> (nonce: String, hash: String)?,
                          post: @escaping (String, String) async throws -> Void,
                          clear: @escaping () -> Void,
                          ended: ((String) -> Void)? = nil) {
        // ended: 허용하지 못하고 끝남(cancel = Touch ID 취소, fail = 그 밖). 결정이 이미 끝났으면(404·목록에 없음) 부르지 않는다
        guard canAllow else { ended?("fail"); warn(String(localized: "Touch ID 키가 아직 등록되지 않았습니다 — 휴대폰에서 확인하세요")); return }
        guard DecideMsg.validRef(id: ref, nonce: nonce, hashHex: hash) else { ended?("fail"); warn(String(localized: "요청 모양이 맞지 않아 서명하지 않았습니다")); return }
        guard !signing.contains(ref) else { return }
        signing.insert(ref)
        Task {
            defer { signing.remove(ref); lastKey = .distantPast }
            let auth: DecideKey.AuthBox
            do { auth = try await DecideKey.authenticate(reason: reason) }
            catch { ended?("cancel"); note(String(localized: "Touch ID를 취소했습니다(하지 않음)")); return }
            for attempt in 0..<2 {
                guard let now = await fresh() else { clear(); note(String(localized: "이미 끝났거나 취소된 요청입니다")); return }
                guard now.hash == hash, DecideMsg.validRef(id: ref, nonce: now.nonce, hashHex: now.hash) else {
                    ended?("fail"); warn(String(localized: "내용이 바뀌어 서명하지 않았습니다")); return
                }
                let msg = DecideMsg.message(id: ref, nonce: now.nonce, hashHex: now.hash)
                let der: Data
                do { der = try await Task.detached { try DecideKey.sign(msg, auth: auth) }.value }
                catch { ended?("fail"); warn(String(localized: "Touch ID 서명을 만들지 못했습니다")); return }
                do {
                    try await post(now.nonce, der.base64EncodedString())
                    clear()
                    note(done)
                    return
                } catch APIError.http(403, _) where attempt == 0 {
                    continue
                } catch APIError.http(403, _) {
                    ended?("fail")
                    warn(String(localized: "서명이 받아들여지지 않았습니다 — 등록된 Touch ID 키를 확인하세요"))
                } catch APIError.http(409, let body) where body.contains("too-long") {
                    ended?("fail")
                    warn(String(localized: "명령이 너무 길어 허용할 수 없습니다 — 거부만 할 수 있습니다"))
                } catch APIError.http(404, _) {
                    clear()
                    note(String(localized: "이미 끝났거나 취소된 요청입니다"))
                } catch {
                    ended?("fail")
                    warn(String(localized: "보내지 못했습니다"))
                }
                return
            }
        }
    }

    func deny(_ id: String) {
        guard DecideMsg.validRef(id: id, nonce: "x", hashHex: String(repeating: "0", count: 64)) else { return }
        Task {
            do {
                try await api.decideDeny(id)
                notifier.clearDecide(id)
                note(String(localized: "중대 결정을 거부했습니다"))
            } catch {
                warn(String(localized: "거부를 보내지 못했습니다"))
            }
        }
    }
}

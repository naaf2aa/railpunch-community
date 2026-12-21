import AppKit

// MARK: - 위키 열쇠 받기(1.2.0, 일꾼 Mac 메뉴바). 설계 문서 5·6·7절과 감사 반영(번호 12자리).
//  주인 화면 [보낼 준비] → 일꾼 메뉴바에 카드 입구 → [받기](POST /api/peer/wiki/key/accept → {fp}) → 두 화면 번호 대조 → 주인이 보내면 끝.
//  features.multiMac이 false면 StatusBar가 부르지 않는다(배포판 1.2.0 전에는 서버에 경로도 없다).
//  [받기] 오른쪽·[거절] 왼쪽, Return 기본 단추 없음, Esc = 거절(여러 Mac 승인 카드와 같은 규칙).
//  이름 뒤에 받침 조사를 붙이지 않는다(검토 (C)): 설계 초안 「‘이름’이 …」는 「‘이름’에서 …」로 쓴다.

struct PeerWiki: Decodable, Equatable {
    struct Master: Decodable, Equatable { let name: String; let short: String? }
    struct Key: Decodable, Equatable { let state: String; let fp: String?; let until: Int64? }   // none | offered | requested | have(받음, 검토 서버)
    let master: Master?
    let state: String?
    let key: Key?

    /// 카드를 보일 상태: 주인이 [보낼 준비]를 눌렀고 아직 시간이 남음
    var offered: Bool { master != nil && key?.state == "offered" && !expired }
    var requested: Bool { master != nil && key?.state == "requested" && !expired }
    /// 열쇠를 받았음(서버는 have, 흉내 응답 옛 이름 ok도 받음)
    var have: Bool { key?.state == "have" || key?.state == "ok" }
    var expired: Bool { guard let u = key?.until, u > 0 else { return false }; return Double(u) < Date().timeIntervalSince1970 * 1000 }
    /// 남은 분(없으면 nil)
    var minutesLeft: Int? {
        guard let u = key?.until, u > 0 else { return nil }
        return max(0, Int((Double(u) / 1000 - Date().timeIntervalSince1970 + 59) / 60))
    }
}

// API(GET /api/peer/wiki, key/accept·decline)는 API.swift의 APIClient 확장(send가 private)

/// 서버 API가 나오기 전 흉내 응답. 개발판에서만, `defaults write <개발판 묶음 id> wikiKeyMock -bool YES`일 때.
/// 앱을 켜고 20초 뒤 「offered」(10분), [받기] 뒤 8초가 지나면 주인이 보낸 것으로 「ok」.
final class WikiKeyMock: @unchecked Sendable {
    static let shared: WikiKeyMock? = (!Railpunch.release && UserDefaults.standard.bool(forKey: "wikiKeyMock")) ? WikiKeyMock() : nil
    private let lock = NSLock()
    private let start = Date()
    private var state = "none"
    private var acceptedAt: Date?
    private let fp = "AB12-CD34-EF56"

    func get() -> PeerWiki {
        lock.lock(); defer { lock.unlock() }
        if state == "none", Date().timeIntervalSince(start) > 20 { state = "offered" }
        if state == "requested", let t = acceptedAt, Date().timeIntervalSince(t) > 8 { state = "have" }
        let until = Int64((start.timeIntervalSince1970 + 20 + 600) * 1000)
        let shown = state == "declined" ? "none" : state   // 서버도 거절 뒤에는 none(주인이 다시 보내기 시작해야 offered)
        return PeerWiki(master: .init(name: "작업실", short: "M1"), state: "syncing",
                        key: .init(state: shown, fp: state == "requested" ? fp : nil, until: shown == "offered" || shown == "requested" ? until : nil))
    }
    func accept() -> String { lock.lock(); defer { lock.unlock() }; state = "requested"; acceptedAt = Date(); return fp }
    func decline() { lock.lock(); defer { lock.unlock() }; state = "declined" }
}

enum WikiKey {
    enum Answer { case accept, decline }

    /// [받기] 실패 문구(검토 accept: 409 key-not-offered·주인과 끊김, 502 보내지 못함, 504 주인 답 없음 15초)
    static func acceptError(_ e: Error, master: String) -> String {
        guard case let APIError.http(code, body) = e else { return String(localized: "열쇠를 받지 못했습니다") }
        switch code {
        case 409 where body.contains("key-not-offered"): return String(localized: "\(master)의 열쇠 보내기가 끝났거나 시간이 지났습니다")
        case 409: return String(localized: "\(master)에 연결되어 있지 않아 열쇠를 받지 못했습니다")
        case 502: return String(localized: "열쇠를 받지 못했습니다 — \(master)에 보내지 못했습니다. 연결을 확인해 주세요")   // 서버 본문 「주인 Mac에 보내지 못했습니다」(검토 12/8)
        case 504: return String(localized: "\(master)에서 답이 없습니다. 그쪽 화면을 확인한 뒤 다시 받으세요")
        default: return String(localized: "열쇠를 받지 못했습니다(\(code))")
        }
    }

    /// 받기 카드(모달)
    @MainActor
    static func offerCard(master: String, minutesLeft: Int?) -> Answer {
        let a = NSAlert()
        a.alertStyle = .warning
        a.messageText = String(localized: "위키 열쇠를 받을까요?")
        var body = String(localized: "‘\(master)’에서 위키 열쇠를 보내려 합니다. 받으면 ‘\(master)’ 위키의 잠긴 노트를 이 Mac에서 열 수 있습니다. 열쇠는 이 Mac의 키체인에만 저장되고, 짝을 끊으면 지워집니다.")
        if let m = minutesLeft { body += String(localized: "\n\n\(m)분 안에 받지 않으면 저절로 취소됩니다.") }
        a.informativeText = body
        let accept = a.addButton(withTitle: String(localized: "받기"))   // 처음 넣은 단추가 오른쪽
        accept.keyEquivalent = ""                     // Return으로 받지 않는다
        let decline = a.addButton(withTitle: String(localized: "거절"))
        decline.keyEquivalent = "\u{1b}"              // Esc = 거절
        NSApp.activate(ignoringOtherApps: true)
        return a.runModal() == .alertFirstButtonReturn ? .accept : .decline
    }

    /// 번호 대조 창. 열려 있는 동안 1초마다 상태를 묻고, 주인이 보내면 「위키 열쇠를 받았습니다」로 바뀐다.
    /// 돌려주는 값: 받기가 끝났는지(.done), 번호가 달라 [받지 않기]를 눌렀는지(.refuse), 그냥 닫았는지(.closed)
    enum NumberResult { case done, refuse, closed }
    @MainActor
    @discardableResult
    static func numberCard(master: String, fp: String, state: @escaping () async -> PeerWiki?) async -> NumberResult {
        let a = NSAlert()
        a.alertStyle = .informational
        a.messageText = String(localized: "번호를 확인하세요")
        a.informativeText = String(localized: "‘\(master)’ 화면에 같은 번호가 보이는지 확인하세요. 그쪽에서 보내면 끝납니다. 번호가 다르면 받지 마세요.")
        let close = a.addButton(withTitle: String(localized: "닫기"))      // 오른쪽
        close.keyEquivalent = "\u{1b}"
        let refuse = a.addButton(withTitle: String(localized: "받지 않기"))  // 왼쪽, 거절과 같은 동작(POST key/decline). Return 없음
        refuse.keyEquivalent = ""
        let num = NSTextField(labelWithString: fp)
        num.font = NSFont(name: "GeistMono-Regular", size: 22) ?? .monospacedSystemFont(ofSize: 22, weight: .regular)   // 없으면 SF Mono 22
        num.textColor = .labelColor
        num.isSelectable = true
        num.setAccessibilityLabel(String(localized: "번호 \(fp.map(String.init).joined(separator: " "))"))
        num.sizeToFit()
        a.accessoryView = num

        var done = false
        var asking = false
        let timer = Timer(timeInterval: 1, repeats: true) { _ in
            MainActor.assumeIsolated {
                guard !asking, !done else { return }
                asking = true
                Task { @MainActor in
                    defer { asking = false }
                    guard let w = await state() else { return }
                    if w.have {
                        done = true
                        a.messageText = String(localized: "위키 열쇠를 받았습니다")
                        a.informativeText = String(localized: "이제 ‘\(master)’ 위키의 잠긴 노트를 이 Mac에서 열 수 있습니다.")
                        num.isHidden = true
                        refuse.isHidden = true
                        close.title = String(localized: "확인")
                        close.keyEquivalent = "\r"   // 끝난 뒤에는 Return으로 닫아도 된다
                    } else if w.key?.state != "requested" {
                        a.informativeText = String(localized: "‘\(master)’ 쪽에서 열쇠 보내기를 그만두었거나 시간이 지났습니다. 다시 받으려면 그쪽에서 [보낼 준비]를 다시 누르세요.")
                        num.isHidden = true
                        refuse.isHidden = true
                    }
                }
            }
        }
        RunLoop.main.add(timer, forMode: .modalPanel)
        defer { timer.invalidate() }
        NSApp.activate(ignoringOtherApps: true)
        let r = a.runModal()
        if done { return .done }
        return r == .alertSecondButtonReturn && !refuse.isHidden ? .refuse : .closed
    }
}

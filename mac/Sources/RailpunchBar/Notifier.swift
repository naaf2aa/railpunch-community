import Foundation
import UserNotifications
import os

// MARK: - 세션이 새로 "확인 필요"가 되면 macOS 알림
// 권한 질문은 알림에서 바로 허락/거절할 수 있다. 알림을 누르면 그 티켓을 연다.

final class Notifier: NSObject, UNUserNotificationCenterDelegate, @unchecked Sendable {
    static let permissionCategory = "railpunch.permission"
    static let plainCategory = "railpunch.wait"
    static let log = Logger(subsystem: "ch.railpun.bar", category: "notify")

    /// (세션 id, 고른 답) — 알림의 허락/거절 버튼
    var onAnswer: (@MainActor (String, String) -> Void)?
    /// 티켓 번호 — 알림 본문을 눌렀을 때
    var onOpen: (@MainActor (String) -> Void)?
    /// 중대 결정 id — 결정 알림을 눌렀을 때(Touch ID로 허용, Decide.swift)
    var onDecide: (@MainActor (String) -> Void)?
    /// 프로젝트 id — 휴대폰 입력 본인 확인 끄기 알림을 눌렀을 때(Touch ID로 끄기)
    var onPGOff: (@MainActor (String) -> Void)?

    /// 효과음 「펀치」(M6, PRODUCT.md 14번): 종류(ask·done·msg·device)를 받아 소리를 낼지 정한다(StatusBar가 채움, 주 스레드에서 불림).
    /// false면 소리 없이 배너만. 전용 창이 맨 앞이면 웹이 소리를 내므로 false가 된다
    var soundOn: ((String) -> Bool)?

    /// 앱 번들 Resources의 punch-*.wav(brand/sounds, build.sh·release-mac.sh가 복사). 파일이 없으면 기본 소리
    private func sound(_ kind: String, _ file: String) -> UNNotificationSound? {
        guard soundOn?(kind) ?? true else { return nil }
        return Bundle.main.url(forResource: file, withExtension: "wav") != nil ? UNNotificationSound(named: UNNotificationSoundName("\(file).wav")) : .default
    }

    /// 알림 권한: nil 모름, false 거부·꺼짐(시스템 설정에서 켜야 함)
    @MainActor private(set) var allowed: Bool?
    var onAllowedChange: (@MainActor () -> Void)?

    private var center: UNUserNotificationCenter? {
        // 번들(.app) 밖에서 실행하면 알림 센터를 쓸 수 없다(swift run 등)
        Bundle.main.bundleIdentifier == nil ? nil : UNUserNotificationCenter.current()
    }

    func setUp() {
        guard let center else { return }
        center.delegate = self
        let allow = UNNotificationAction(identifier: "allow", title: String(localized: "허락"))
        let deny = UNNotificationAction(identifier: "deny", title: String(localized: "거절"), options: [.destructive])
        center.setNotificationCategories([
            UNNotificationCategory(identifier: Notifier.permissionCategory, actions: [allow, deny], intentIdentifiers: []),
            UNNotificationCategory(identifier: Notifier.plainCategory, actions: [], intentIdentifiers: []),
        ])
        center.requestAuthorization(options: [.alert, .sound, .badge]) { ok, err in
            self.refreshAllowed()
            center.getNotificationSettings { st in
                // 진단 한 줄: 권한(0 모름·1 거부·2 허락·3 임시), 배너·알림 센터·소리(0 미지원·1 끔·2 켬)
                Notifier.log.notice("알림 권한 auth \(st.authorizationStatus.rawValue, privacy: .public) alert \(st.alertSetting.rawValue, privacy: .public) center \(st.notificationCenterSetting.rawValue, privacy: .public) sound \(st.soundSetting.rawValue, privacy: .public) style \(st.alertStyle.rawValue, privacy: .public) granted \(ok, privacy: .public) err \(err.map { String(describing: $0) } ?? "-", privacy: .public)")
            }
        }
    }

    /// 권한 상태를 다시 읽는다(앱이 앞으로 올 때마다: 사용자가 시스템 설정에서 켰을 수 있다)
    func refreshAllowed() {
        center?.getNotificationSettings { st in
            let ok = st.authorizationStatus == .authorized || st.authorizationStatus == .provisional
            Task { @MainActor in
                if self.allowed != ok { self.allowed = ok; self.onAllowedChange?() }
            }
        }
    }

    /// 시스템 설정 → 알림 → Railpunch
    static let settingsURL = URL(string: "x-apple.systempreferences:com.apple.Notifications-Settings.extension?id=ch.railpun.bar")!

    /// 확인 필요(서버 웹 푸시와 같은 제목 「번호 · 확인 필요」)
    func post(_ s: Session) {
        guard let center, let wait = s.wait else { return }
        let c = UNMutableNotificationContent()
        c.title = String(localized: "\(s.ticket) · 확인 필요")
        c.subtitle = Text.truncate(s.title, 60)
        c.body = wait.text
        c.sound = self.sound("ask", "punch-needs")
        c.categoryIdentifier = wait.kind == "permission" && wait.answerable ? Notifier.permissionCategory : Notifier.plainCategory
        c.userInfo = ["session": s.id, "ticket": s.ticket]
        c.threadIdentifier = s.id
        // 같은 세션 알림은 하나만 남긴다
        add(center, "wait-\(s.id)", c)
    }

    /// 답을 마침: 쉬는 중이 됨(서버 notifyMsg와 같은 문구, 12/5 S13). 본문은 이름 → 요청 글 → 첫 요청
    func postDone(_ s: Session) {
        guard let center else { return }
        let what = [s.name, s.meta?.text, s.prompt].compactMap { $0?.trimmingCharacters(in: .whitespacesAndNewlines) }.first { !$0.isEmpty } ?? ""
        let c = UNMutableNotificationContent()
        c.title = String(localized: "\(s.ticket) · 답을 마쳤습니다")
        c.body = what.isEmpty ? String(localized: "다음 지시를 기다립니다") : Text.truncate(what, 40) + String(localized: " · 다음 지시를 기다립니다")
        c.sound = self.sound("done", "punch-done")
        c.categoryIdentifier = Notifier.plainCategory
        c.userInfo = ["session": s.id, "ticket": s.ticket]
        c.threadIdentifier = s.id
        add(center, "done-\(s.id)", c)
    }

    /// 이지 모드(1.4.1, DESIGN 「이지 모드 알림은 일 하나에 하나」): 차장이 연 작업 세션의 알림을 그 일(진행 카드) 하나로.
    /// 제목은 일 이름, 본문 「{name} · 확인할 것이 있습니다」/「{name} · 맡긴 일을 마쳤습니다」. 세션 번호·에이전트 이름은 싣지 않는다.
    /// 같은 카드는 같은 식별자(easy-<카드 ticket>)로 바꿔 끼운다. 누르면 확인할 것은 /?ticket=<물은 세션> → 승인 시트, 마침은 /?ticket=<카드> → 그 카드
    enum EasyKind { case ask, done }
    func postEasy(card ticket: String, title: String, kind: EasyKind, session s: Session) {
        guard let center else { return }
        let name = String(localized: "차장")
        let c = UNMutableNotificationContent()
        c.title = Text.truncate(title, 60)
        c.body = kind == .ask ? String(localized: "\(name) · 확인할 것이 있습니다") : String(localized: "\(name) · 맡긴 일을 마쳤습니다")
        c.sound = kind == .ask ? self.sound("ask", "punch-needs") : self.sound("done", "punch-done")
        // 권한 줄이면 허락·거절 단추는 그 작업 세션에(지금 알림과 같은 길)
        c.categoryIdentifier = kind == .ask && s.wait?.kind == "permission" && s.wait?.answerable == true ? Notifier.permissionCategory : Notifier.plainCategory
        // 누르면 열 곳: 확인할 것은 물은 그 작업 세션 번호(이지 화면이 그 승인 줄을 찾음, 일꾼이 물어도), 마침은 카드(그 일의 카드로). 식별자는 카드라 일 하나에 하나
        c.userInfo = ["session": s.id, "ticket": kind == .ask ? s.ticket : ticket]
        c.threadIdentifier = "easy-\(ticket)"
        add(center, "easy-\(ticket)", c)
    }
    func clearEasy(_ ticket: String) {
        center?.removeDeliveredNotifications(withIdentifiers: ["easy-\(ticket)"])
    }

    /// 메시지함: 받은 메시지가 늘었거나, 보내기 전 확인이 생겼을 때
    func postMessages(_ s: Session, unread: Int, pending: Int) {
        guard let center else { return }
        let c = UNMutableNotificationContent()
        if pending > 0 {
            c.title = String(localized: "\(s.ticket) · 보내기 전 확인 \(pending)건")
            c.body = String(localized: "이 세션이 다른 세션에 보낼 메시지가 확인을 기다립니다")
        } else {
            c.title = String(localized: "\(s.ticket) · 받은 메시지")
            c.body = String(localized: "안 읽은 메시지 \(unread)개")
        }
        c.subtitle = Text.truncate(s.title, 60)
        c.sound = self.sound("msg", pending > 0 ? "punch-needs" : "punch-msg")
        c.categoryIdentifier = Notifier.plainCategory
        c.userInfo = ["session": s.id, "ticket": s.ticket]
        c.threadIdentifier = s.id
        add(center, "msg-\(s.id)", c)
    }

    /// 체험 안내(M7, 배포판): 끝나기 3일 전 1회, 끝난 날 1회. 누르면 전용 창
    func postLicense(id: String, title: String, body: String) {
        guard let center else { return }
        let c = UNMutableNotificationContent()
        c.title = title
        c.body = body
        c.sound = .default
        c.categoryIdentifier = Notifier.plainCategory
        c.userInfo = ["session": "", "ticket": ""]
        add(center, id, c)
    }

    /// 휴대폰이 짝을 맺어 승인을 기다릴 때(DESIGN 「짝 맺기 정리」 알림). 누르면 「휴대폰 연결」 창을 연다
    func postDevice(_ d: Device) {
        guard let center else { return }
        let c = UNMutableNotificationContent()
        if d.isMac {   // 여러 Mac(MM1): 서버가 features.multiMac일 때만 kind mac 짝을 받는다
            c.title = String(localized: "다른 컴퓨터에서 이 Mac 제어 요청")
            c.body = String(localized: "‘\(d.name)’에서 이 Mac을 다루려 합니다. 메뉴바에서 두 화면 번호를 맞춰 본 뒤 허락하거나 거절하세요.")
        } else {
            c.title = String(localized: "휴대폰 승인 기다림")
            c.body = String(localized: "\(d.name) · 「휴대폰 연결」 창에서 지문을 보고 승인하세요")
            c.userInfo = ["session": "", "ticket": "", "pair": true]
        }
        c.sound = self.sound("device", "punch-up")
        c.categoryIdentifier = Notifier.plainCategory
        add(center, "device-\(d.id)", c)
    }

    private func add(_ center: UNUserNotificationCenter, _ id: String, _ c: UNMutableNotificationContent) {
        center.add(UNNotificationRequest(identifier: id, content: c, trigger: nil)) { err in
            Notifier.log.notice("알림 \(id, privacy: .public) 「\(c.title, privacy: .public)」 소리 \(c.sound == nil ? "없음" : "있음", privacy: .public) \(err == nil ? "보냄" : "실패: " + String(describing: err!), privacy: .public)")
        }
    }

    /// 중대 결정 확인(1.3.0 ⑦): 알림 단추 없음 — 누르면 Touch ID 창(onDecide). 서명 없는 「허용」 단추는 두지 않는다
    func postDecide(_ d: DecideItem) {
        guard let center else { return }
        let c = UNMutableNotificationContent()
        c.title = String(localized: "\(d.ticket ?? d.sess) · 중대 결정 확인")
        let rules = (d.rules ?? []).map(\.text).joined(separator: ", ")
        c.body = Text.truncate((rules.isEmpty ? "" : rules + " — ") + d.text, 180)
            + (d.tooLong == true ? String(localized: "\n명령이 너무 길어 허용할 수 없습니다 — 메뉴에서 거부") : String(localized: "\n누르면 Touch ID로 허용합니다"))
        c.sound = sound("ask", "punch-needs")
        c.categoryIdentifier = Notifier.plainCategory
        c.userInfo = ["session": d.sess, "ticket": d.ticket ?? d.sess, "decide": d.id]
        add(center, "decide-\(d.id)", c)
    }

    /// 휴대폰 입력 본인 확인 끄기 신청(Mac 화면에서) — 누르면 Touch ID로 끄기(onPGOff)
    func postPGOff(_ p: PGOffItem) {
        guard let center else { return }
        let c = UNMutableNotificationContent()
        c.title = String(localized: "휴대폰 입력 본인 확인 끄기")
        c.body = Text.truncate(p.name ?? p.project, 60) + String(localized: " — 누르면 Touch ID로 끕니다. 내가 한 일이 아니면 웹 설정에서 취소하세요")
        c.sound = sound("ask", "punch-needs")
        c.categoryIdentifier = Notifier.plainCategory
        c.userInfo = ["session": "", "ticket": "", "pgoff": p.project]
        add(center, "pgoff-\(p.project)", c)
    }

    func clearPGOff(_ project: String) {
        center?.removeDeliveredNotifications(withIdentifiers: ["pgoff-\(project)"])
    }

    func clearDecide(_ id: String) {
        center?.removeDeliveredNotifications(withIdentifiers: ["decide-\(id)"])
    }

    /// 답이 끝났거나 세션이 사라지면 알림을 거둔다
    func clear(_ sessionID: String) {
        center?.removeDeliveredNotifications(withIdentifiers: ["wait-\(sessionID)"])
    }

    // 앱이 앞에 있어도(메뉴바 앱은 늘 그렇다) 배너를 보인다
    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification,
                                withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void) {
        completionHandler([.banner, .sound, .list])
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
                                withCompletionHandler completionHandler: @escaping () -> Void) {
        let info = response.notification.request.content.userInfo
        let id = info["session"] as? String ?? ""
        let ticket = info["ticket"] as? String ?? id
        let action = response.actionIdentifier
        let pair = info["pair"] as? Bool == true
        let decide = info["decide"] as? String
        let pgoff = info["pgoff"] as? String
        Task { @MainActor in
            if pair { if action == UNNotificationDefaultActionIdentifier { WebWindow.shared.showPair() }; return }
            if let decide { if action == UNNotificationDefaultActionIdentifier { self.onDecide?(decide) }; return }
            if let pgoff { if action == UNNotificationDefaultActionIdentifier { self.onPGOff?(pgoff) }; return }
            switch action {
            case "allow", "deny": self.onAnswer?(id, action)
            case UNNotificationDefaultActionIdentifier: self.onOpen?(ticket)
            default: break
            }
        }
        completionHandler()
    }
}

enum Text {
    /// 한 줄로 만들고 길면 … 으로 자른다
    static func truncate(_ s: String, _ n: Int) -> String {
        let one = s.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }
            .filter { !$0.isEmpty }.joined(separator: " ")
        return one.count > n ? String(one.prefix(n - 1)) + "…" : one
    }
}

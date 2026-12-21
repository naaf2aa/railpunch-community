import AppKit
import LidCore
import os
import ServiceManagement

// MARK: - 뚜껑 닫아도 계속(1.2.0): 메뉴바 앱 쪽. 배포판에서만(개발판은 ad hoc 서명이라 도우미가 받지 않는다)
// 설계 문서(검토 반영 절이 앞선다)
//  - 켜는 조건: 스위치 켬 + 어댑터(배터리 20% 이상) + 일하는 세션(working·waiting) 1개 이상. 일이 끝나면 2분 뒤 끈다.
//  - 켜진 동안 30초마다 연장. 앱이 끝날 때 끈다. 앱이 죽으면 도우미가 연결 끊김·연장 없음으로 끈다.
//  - 도우미 등록은 SMAppService.daemon. 허용은 사용자가 시스템 설정에서 누른다(우리가 대신 누르지 않는다).
//  - 서버·세션이 켜는 길은 없다: 스위치는 이 메뉴에만 있다. 기록은 도우미 os_log만.

@MainActor
final class LidControl {
    static let shared = LidControl()
    private let log = Logger(subsystem: "ch.railpun.bar", category: "lid")
    private let key = "lid.switch"

    /// 배포판에서만 쓸 수 있다
    var available: Bool { Railpunch.release }
    var service: SMAppService { SMAppService.daemon(plistName: Lid.plistName) }
    /// 등록 상태(목록 고리가 2초마다 보므로 5초 담아 둔다. 등록·풀기·허용 안내 뒤에는 바로 다시 읽는다)
    private var statusCache: (at: Date, value: SMAppService.Status)?
    var status: SMAppService.Status {
        if let c = statusCache, Date().timeIntervalSince(c.at) < 5 { return c.value }
        let v = service.status
        statusCache = (Date(), v)
        return v
    }
    private func freshStatus() -> SMAppService.Status { statusCache = nil; return status }

    /// 사용자 스위치(UserDefaults: 같은 사용자 프로세스가 바꿀 수 있음 — 결과가 같아 받아들인 위험, 설계 8절)
    var switchOn: Bool {
        get { UserDefaults.standard.bool(forKey: key) }
        set { UserDefaults.standard.set(newValue, forKey: key) }
    }
    /// 도우미가 알려 준 지금 상태(잠자기 막기 켜짐)
    private(set) var on = false
    private(set) var reason = ""
    private(set) var working = 0
    /// 앱이 시작할 때 SleepDisabled=1인데 도우미는 꺼짐이라고 한 경우(남은 1)
    private(set) var leftover = false
    var onChange: (() -> Void)?

    private var want = LidWant()
    private var conn: NSXPCConnection?
    private var busy = false
    private var lastRenew = Date.distantPast
    private var refusedUntil = Date.distantPast

    var approvalNeeded: Bool { available && switchOn && status == .requiresApproval }

    // MARK: 연결

    private func connection() -> NSXPCConnection {
        if let c = conn { return c }
        let c = NSXPCConnection(machServiceName: Lid.machName, options: .privileged)
        c.remoteObjectInterface = NSXPCInterface(with: LidHelperXPC.self)
        c.setCodeSigningRequirement(Lid.helperRequirement)   // 도우미도 같은 꼴로 확인
        c.invalidationHandler = { Task { @MainActor in LidControl.shared.dropped(invalid: true) } }
        c.interruptionHandler = { Task { @MainActor in LidControl.shared.dropped(invalid: false) } }   // 도우미가 다시 뜨면 0부터
        c.resume()
        conn = c
        return c
    }

    private func dropped(invalid: Bool) {
        log.notice("lid xpc \(invalid ? "invalidated" : "interrupted", privacy: .public) on=\(self.on, privacy: .public)")
        if invalid { conn = nil }
        busy = false
        if on { on = false; reason = "conn-lost"; onChange?() }
    }

    private func proxy() -> LidHelperXPC? {
        connection().remoteObjectProxyWithErrorHandler { err in
            Task { @MainActor in
                let s = LidControl.shared
                s.log.error("lid xpc: \(err.localizedDescription, privacy: .public)")
                s.busy = false
            }
        } as? LidHelperXPC
    }

    private func set(_ v: Bool) {
        guard !busy, let p = proxy() else { return }
        busy = true
        p.setOn(v) { now, why in
            Task { @MainActor in
                let s = LidControl.shared
                s.busy = false
                if v && !now { s.refusedUntil = Date().addingTimeInterval(30) }   // 거절(배터리 등): 30초 뒤 다시
                if now { s.lastRenew = Date() }
                let changed = s.on != now || s.reason != why
                s.on = now; s.reason = why
                if !now { s.leftover = false }
                if changed { s.onChange?() }
            }
        }
    }

    private func renew() {
        lastRenew = Date()
        proxy()?.renew { now in
            Task { @MainActor in
                let s = LidControl.shared
                if s.on != now { s.on = now; s.onChange?() }
            }
        }
    }

    // MARK: 목록 고리(2초)마다

    /// 일하는 세션 수로 켜 둘지 정한다. 서버에 닿지 못하면 0으로 본다(2분 뒤 끔)
    func tick(working n: Int) {
        let before = working
        working = n
        guard available, status == .enabled else { return }
        let p = Power.current()
        let w = want.want(switchOn: switchOn, powerOK: LidRule.refuse(p) == nil, working: n, isOn: on, now: Date())
        if w && !on { if Date() >= refusedUntil { set(true) } }
        else if !w && on { set(false) }
        else if on && Date().timeIntervalSince(lastRenew) >= Lid.renewEvery { renew() }
        if before != n && on { onChange?() }
    }

    // MARK: 시작·끝

    /// 앱이 켜질 때: SleepDisabled가 1로 남았는지 본다. 도우미가 등록돼 있으면 상태를 물어 맞춘다
    func start() {
        guard available else { return }
        let left = Self.sleepDisabledNow() == true
        guard left else { return }
        if freshStatus() == .enabled, let p = proxy() {
            p.status { now, why in
                Task { @MainActor in
                    let s = LidControl.shared
                    s.on = now; s.reason = why
                    s.leftover = !now && Self.sleepDisabledNow() == true
                    s.onChange?()
                }
            }
        } else {
            leftover = true
            onChange?()
        }
    }

    /// 앱이 끝날 때: 켜져 있으면 끄고(답을 기다림) 연결을 닫는다
    func shutdown() {
        guard available, let c = conn else { return }
        if on, let p = c.synchronousRemoteObjectProxyWithErrorHandler({ _ in }) as? LidHelperXPC {
            p.setOn(false) { _, _ in }
        }
        c.invalidate()
        conn = nil
    }

    // MARK: 메뉴 동작

    /// 스위치 켜기·끄기. 처음 켤 때 도우미를 등록하고, 허용이 필요하면 안내한다
    func toggle() {
        guard available else { return }
        if switchOn {
            switchOn = false
            if on { set(false) }
            onChange?()
            return
        }
        switchOn = true
        if freshStatus() == .notRegistered || status == .notFound {
            do { try service.register() } catch {
                log.error("lid register: \(error.localizedDescription, privacy: .public)")
                switchOn = false   // 등록 실패: 스위치를 되돌리고 한 줄 알림
                statusCache = nil
                let a = NSAlert()
                a.messageText = String(localized: "뚜껑 도우미를 등록하지 못했습니다")
                a.informativeText = error.localizedDescription
                NSApp.activate(ignoringOtherApps: true)
                a.runModal()
                onChange?()
                return
            }
        }
        if freshStatus() == .requiresApproval { askApproval() }
        onChange?()
    }

    func askApproval() {
        let a = NSAlert()
        a.messageText = String(localized: "뚜껑 도우미를 허용해 주세요")
        a.informativeText = String(localized: "시스템 설정 → 일반 → 로그인 항목의 「백그라운드에서 허용」에서 Railpunch를 켜 주세요(관리자 암호가 필요합니다). 이 도우미는 잠자기 막기를 켜고 끄는 일만 합니다.")   // 칸 이름은 12/14 실기에서 실제 화면과 맞춘다
        a.addButton(withTitle: String(localized: "시스템 설정 열기"))
        a.addButton(withTitle: String(localized: "나중에")).keyEquivalent = "\u{1b}"   // 기본은 [시스템 설정 열기](Return), Esc는 나중에
        NSApp.activate(ignoringOtherApps: true)
        if a.runModal() == .alertFirstButtonReturn { SMAppService.openSystemSettingsLoginItems() }
    }

    /// 남은 잠자기 막기를 끈다(경고 줄의 [끄기]). 도우미가 없으면 안내만
    func clearLeftover() {
        if freshStatus() == .enabled { set(false); return }
        let a = NSAlert()
        a.messageText = String(localized: "잠자기 막기가 남아 있습니다")
        a.informativeText = String(localized: "뚜껑 도우미가 없어 Railpunch가 끄지 못합니다. 터미널에서 sudo pmset -a disablesleep 0 을 한 번 실행해 주세요.")
        a.runModal()
    }

    /// 「뚜껑 기록 보기」: 도우미 os_log 하루치를 글로 열어 보인다(사용자 권한 `log show`, 고정 인자)
    func showLog() {
        Task.detached(priority: .userInitiated) {
            let p = Process()
            p.executableURL = URL(fileURLWithPath: "/usr/bin/log")
            p.arguments = ["show", "--last", "1d", "--style", "compact", "--predicate", "subsystem == \"\(Lid.subsystem)\" || (subsystem == \"ch.railpun.bar\" AND category == \"lid\")"]   // 도우미 + 앱 쪽(등록 실패·XPC 끊김, 검토)
            let pipe = Pipe()
            p.standardOutput = pipe
            p.standardError = FileHandle.nullDevice
            var text = ""
            if (try? p.run()) != nil {
                let data = pipe.fileHandleForReading.readDataToEndOfFile()
                p.waitUntilExit()
                text = String(decoding: data, as: UTF8.self)
            }
            if text.split(separator: "\n").count <= 1 { text += String(localized: "\n(지난 하루 동안 뚜껑 기록이 없습니다)\n") }
            let url = FileManager.default.temporaryDirectory.appendingPathComponent(String(localized: "Railpunch 뚜껑 기록.txt"))
            try? text.write(to: url, atomically: true, encoding: .utf8)
            await MainActor.run { _ = NSWorkspace.shared.open(url) }
        }
    }

    enum RemoveError: Error { case stillOn }
    private final class Box: @unchecked Sendable { var value: Bool? }

    /// 「뚜껑 도우미 지우기」·「완전히 끄기·제거」: 끄기 → 상태가 꺼짐인지 확인 → 등록 풀기(검토 질문 3)
    /// 꺼짐이 확인되지 않으면 풀지 않는다(남은 1을 끌 길이 없어지므로)
    func remove() throws {
        guard available else { return }
        let st = freshStatus()
        if st == .notRegistered || st == .notFound { switchOn = false; return }
        if st == .enabled {
            // 답마다 3초 한도: 도우미가 멈춰도 메뉴바가 굳지 않게(넘으면 stillOn, 검토). 답은 XPC 큐에서 오므로 main에서 기다려도 된다
            let c = connection()
            func ask(_ call: (LidHelperXPC, @escaping (Bool) -> Void) -> Void) -> Bool? {
                let sem = DispatchSemaphore(value: 0)
                let box = Box()
                guard let p = c.remoteObjectProxyWithErrorHandler({ _ in sem.signal() }) as? LidHelperXPC else { return nil }
                call(p) { v in box.value = v; sem.signal() }
                return sem.wait(timeout: .now() + 3) == .success ? box.value : nil
            }
            _ = ask { p, done in p.setOn(false) { now, _ in done(now) } }
            let now = ask { p, done in p.status { now, _ in done(now) } }
            guard now == false else {
                log.error("lid remove: off not confirmed (\(now == nil ? "timeout/error" : "still on", privacy: .public))")
                throw RemoveError.stillOn
            }
            c.invalidate()
            conn = nil
        }
        try service.unregister()
        statusCache = nil
        switchOn = false
        on = false
        onChange?()
    }

    /// 지금 `pmset -g`의 SleepDisabled(읽지 못하면 nil)
    nonisolated static func sleepDisabledNow() -> Bool? {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/pmset")
        p.arguments = ["-g"]
        let pipe = Pipe()
        p.standardOutput = pipe
        p.standardError = FileHandle.nullDevice
        guard (try? p.run()) != nil else { return nil }
        let data = pipe.fileHandleForReading.readDataToEndOfFile()
        p.waitUntilExit()
        return sleepDisabled(inPmsetOutput: String(decoding: data, as: UTF8.self))
    }

    // MARK: 메뉴 글

    /// 맨 위에 늘 보이는 켜짐 줄(켜진 동안만)
    var onLine: String? { on ? String(localized: "● 뚜껑 닫아도 계속 켜짐 · 일하는 세션 \(working)") : nil }

    /// 하위 메뉴 머리 글
    var summary: String {
        guard available else { return String(localized: "배포판에서만") }
        if !switchOn { return String(localized: "꺼짐") }
        if status == .requiresApproval { return String(localized: "허용 필요") }
        if on { return String(localized: "켜짐") }
        return String(localized: "기다림")   // 「대기」는 세션 상태 이름과 겹침
    }

    /// 스위치는 켰지만 지금 꺼진 까닭(회색 한 줄)
    var waitLine: String? {
        guard available, switchOn, !on, status == .enabled else { return nil }
        if LidRule.refuse(Power.current()) != nil { return String(localized: "전원 어댑터를 연결하면 켭니다") }
        return String(localized: "일이 생기면 켭니다")
    }
}

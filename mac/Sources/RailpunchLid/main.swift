import Foundation
import IOKit.ps
import LidCore
import os

// MARK: - railpunch-lid: 「뚜껑 닫아도 계속」 root 도우미(SMAppService.daemon, 라벨 ch.railpun.app.lid)
// 하는 일은 하나: 잠자기 막기 켜기·끄기(/usr/bin/pmset -a disablesleep 1|0, 고정 인자, 셸·환경 변수 없음).
// 부르는 쪽은 Developer ID로 서명된 배포판 Railpunch 앱만(listener 코드 서명 요구 사항, audit token 기준).
// 스스로 끄는 때: 시작할 때 · 연결 하나라도 끊김 · 연장 90초 없음 · 어댑터 빠짐 · 배터리 20% 아래 · SIGTERM.
// 기록은 os_log(subsystem ch.railpun.app.lid)만. 파일은 쓰지 않는다.
// 상태는 모두 직렬 큐 q에서만 바꾼다(켜기와 연결 끊김 끄기가 엇갈리지 않게).

let log = Logger(subsystem: Lid.subsystem, category: "helper")
let q = DispatchQueue(label: "ch.railpun.app.lid.state")

final class Helper: NSObject, NSXPCListenerDelegate, LidHelperXPC {
    private var on = false
    private var reason = "start"
    private var lastRenew = Date.distantPast
    private var lastActive = Date()
    private var conns: [ObjectIdentifier: NSXPCConnection] = [:]

    /// 고정 명령 하나를 돌린다(q에서만). 켜기에 실패하면 끄기로 되돌린다
    func apply(_ v: Bool, _ why: String) {
        dispatchPrecondition(condition: .onQueue(q))
        var ok = run(v)
        if v && !ok { _ = run(false) }
        if !v && !ok { ok = run(false) }   // 끄기는 한 번 더
        on = v && ok
        reason = ok ? why : "pmset-failed"
        lastActive = Date()
        log.notice("lid \(v ? "on" : "off", privacy: .public) reason=\(why, privacy: .public) ok=\(ok, privacy: .public) conns=\(self.conns.count, privacy: .public)")
    }

    private func run(_ v: Bool) -> Bool {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: Lid.pmset)
        p.arguments = Lid.args(v)
        p.environment = [:]
        p.standardInput = FileHandle.nullDevice
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        do { try p.run() } catch { return false }
        p.waitUntilExit()
        return p.terminationStatus == 0
    }

    // MARK: 주기 점검(20초)·전원 바뀜

    func check() {
        dispatchPrecondition(condition: .onQueue(q))
        let now = Date()
        if let why = LidRule.check(on: on, power: Power.current(), lastRenew: lastRenew, now: now) { apply(false, why) }
        if LidRule.mayExit(on: on, connections: conns.count, lastActive: lastActive, now: now) {
            log.notice("lid idle exit")
            exit(0)   // KeepAlive SuccessfulExit=false: 0으로 나가면 다시 띄우지 않는다
        }
    }

    func terminate() {
        dispatchPrecondition(condition: .onQueue(q))
        apply(false, "term")
        exit(0)
    }

    // MARK: XPC

    func listener(_ listener: NSXPCListener, shouldAcceptNewConnection c: NSXPCConnection) -> Bool {
        // 코드 서명 확인은 listener의 setConnectionCodeSigningRequirement가 audit token으로 이미 했다(pid는 쓰지 않는다)
        c.exportedInterface = NSXPCInterface(with: LidHelperXPC.self)
        c.exportedObject = self
        let id = ObjectIdentifier(c)
        let lost: () -> Void = { [weak self] in q.async { self?.lost(id) } }
        c.invalidationHandler = lost
        c.interruptionHandler = lost
        q.sync { conns[id] = c; lastActive = Date() }
        c.resume()
        return true
    }

    private func lost(_ id: ObjectIdentifier) {
        dispatchPrecondition(condition: .onQueue(q))
        guard conns.removeValue(forKey: id) != nil else { return }
        if on { apply(false, "conn-lost") }   // 연결이 여럿이어도 하나만 끊기면 끈다
        lastActive = Date()
    }

    func setOn(_ v: Bool, reply: @escaping (Bool, String) -> Void) {
        q.async {
            if v {
                if let why = LidRule.refuse(Power.current()) {   // 도우미도 전원을 직접 본다(검토 권장)
                    if self.on { self.apply(false, why) } else { self.reason = why; log.notice("lid refuse reason=\(why, privacy: .public)") }
                    reply(self.on, why)
                    return
                }
                self.lastRenew = Date()
                if !self.on { self.apply(true, "app-on") }
            } else {
                self.apply(false, "app-off")   // 꺼져 있어도 0을 다시 쓴다(남은 1 정리, 지우기 전 확인)
            }
            reply(self.on, self.reason)
        }
    }

    func renew(reply: @escaping (Bool) -> Void) {
        q.async {
            if self.on { self.lastRenew = Date(); self.lastActive = Date() }
            reply(self.on)
        }
    }

    func status(reply: @escaping (Bool, String) -> Void) {
        q.async { self.lastActive = Date(); reply(self.on, self.reason) }
    }
}

let helper = Helper()

// 시작할 때 늘 끈다(부팅·크래시 뒤 다시 뜸: 남은 1을 지운다)
q.sync { helper.apply(false, "start") }

// SIGTERM(지우기·launchd 내림): 끄고 나간다
signal(SIGTERM, SIG_IGN)
let term = DispatchSource.makeSignalSource(signal: SIGTERM, queue: q)
term.setEventHandler { helper.terminate() }
term.resume()

// 20초 점검: 연장·전원·나가기
let timer = DispatchSource.makeTimerSource(queue: q)
timer.schedule(deadline: .now() + 20, repeating: 20)
timer.setEventHandler { helper.check() }
timer.resume()

// 전원이 바뀌면 바로 점검(어댑터 빠짐)
if let src = IOPSNotificationCreateRunLoopSource({ _ in q.async { helper.check() } }, nil)?.takeRetainedValue() {
    CFRunLoopAddSource(CFRunLoopGetMain(), src, .defaultMode)
}

let listener = NSXPCListener(machServiceName: Lid.machName)
listener.setConnectionCodeSigningRequirement(Lid.appRequirement)
listener.delegate = helper
listener.resume()
RunLoop.main.run()

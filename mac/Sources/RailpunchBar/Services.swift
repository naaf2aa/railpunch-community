import os
import Foundation
import ServiceManagement

// MARK: - launchd로 도는 Railpunch 서비스 3개
// 등록(bootstrap)은 하지 않는다. 상태 보기와 다시 켜기(kickstart -k)만.

struct Service: Sendable {
    let label: String
    let name: String

    /// 개발판: 사용자가 install-autostart.sh로 올린 서버·웹(Vite). 배포판: 앱이 SMAppService로 등록한 서버 도우미 하나(화면은 서버가 내준다)
    static let all = Railpunch.release
        ? [Service(label: ServerHelper.label, name: String(localized: "서버"))]
        : [Service(label: "ch.railpun.server", name: String(localized: "서버")), Service(label: "ch.railpun.web", name: String(localized: "웹 화면"))]

    static var domain: String { "gui/\(getuid())" }
    var target: String { "\(Service.domain)/\(label)" }
}

enum ServiceState: Equatable, Sendable {
    case running(pid: Int?)
    case stopped        // 등록은 됐지만 안 도는 중
    case notLoaded      // launchd에 없음
    case unknown

    var label: String {
        switch self {
        case .running: String(localized: "켜짐")
        case .stopped: String(localized: "꺼짐")
        case .notLoaded: String(localized: "등록 안 됨")
        case .unknown: String(localized: "확인 중")
        }
    }
    var isRunning: Bool { if case .running = self { true } else { false } }
}

enum Launchctl {
    /// 명령을 돌리고 (종료 코드, 출력)을 돌려준다
    static func run(_ args: [String]) -> (Int32, String) {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/launchctl")
        p.arguments = args
        let pipe = Pipe()
        p.standardOutput = pipe
        p.standardError = pipe
        do { try p.run() } catch { return (-1, "") }
        let data = pipe.fileHandleForReading.readDataToEndOfFile()
        p.waitUntilExit()
        return (p.terminationStatus, String(data: data, encoding: .utf8) ?? "")
    }

    static func state(_ s: Service) -> ServiceState {
        let (code, out) = run(["print", s.target])
        guard code == 0 else { return .notLoaded }
        var running = false
        var pid: Int?
        for line in out.split(separator: "\n") {
            let t = line.trimmingCharacters(in: .whitespaces)
            if t == "state = running" { running = true }
            if t.hasPrefix("pid = "), let n = Int(t.dropFirst(6)) { pid = n }
        }
        return running ? .running(pid: pid) : .stopped
    }

    /// 다시 켜기. 도는 중이면 끄고 다시 띄운다.
    @discardableResult
    static func restart(_ s: Service) -> Bool {
        run(["kickstart", "-k", s.target]).0 == 0
    }
}

// MARK: - 배포판 서버 도우미(M4): 묶음 안 Contents/Library/LaunchAgents/ch.railpun.app.server.plist를 SMAppService로 등록한다.
// launchd가 살려 두므로 앱을 꺼도 서버와 세션(holder)은 산다. ~/Library/LaunchAgents에는 쓰지 않는다.
enum ServerHelper {
    static let label = "ch.railpun.app.server"
    static let log = Logger(subsystem: "ch.railpun.bar", category: "helper")
    static var service: SMAppService { SMAppService.agent(plistName: "\(label).plist") }
    static var status: SMAppService.Status { service.status }

    /// 등록 안 됐으면 등록한다. 사용자가 로그인 항목에서 꺼 두었으면(requiresApproval) 건드리지 않고 상태만 돌려준다
    @discardableResult
    static func ensure() -> SMAppService.Status {
        guard Railpunch.release else { return .notRegistered }
        if service.status == .notRegistered || service.status == .notFound { try? service.register() }
        return service.status
    }

    /// 자가 복구(M8): 등록됨인데 서버가 10초 안에 응답하지 않으면 등록을 풀고 다시 한 번만 등록한다.
    /// (같은 번들 id의 옛 등록 기록 탓에 launchd가 Launch Constraint Violation으로 실행을 막는 경우 — 설계 문서)
    /// 앱이 켜질 때 한 번만 부른다(반복 없음). 그래도 안 되면 false → 메뉴에 안내
    static func repairIfStuck() async -> Bool {
        guard Railpunch.release else { return true }
        if await alive(within: 10) { return true }
        guard service.status == .enabled else { return true }   // 사용자가 꺼 둠(requiresApproval) 등은 건드리지 않는다
        log.notice("서버 도우미가 응답 없음 → 다시 등록")
        try? await service.unregister()
        try? await Task.sleep(for: .seconds(1))
        try? service.register()
        let ok = await alive(within: 10)
        log.notice("서버 도우미 다시 등록 뒤 \(ok ? "응답함" : "여전히 응답 없음", privacy: .public)")
        return ok
    }

    /// 서버가 몇 초 안에 HTTP로 답하는지(상태 코드는 묻지 않음)
    static func alive(within seconds: Int) async -> Bool {
        var req = URLRequest(url: Railpunch.server)
        req.timeoutInterval = 1
        for _ in 0..<seconds {
            if (try? await URLSession.shared.data(for: req)) != nil { return true }
            try? await Task.sleep(for: .seconds(1))
        }
        return false
    }

    /// 「완전히 끄기」: 서버 도우미 등록을 푼다(launchd가 서버를 내린다)
    static func remove() throws { try service.unregister() }
}

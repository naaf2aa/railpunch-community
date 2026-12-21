import AppKit
import WebKit
import ServiceManagement

// MARK: - 배포판 첫 실행·도구 길·제거(M4 2단계)

/// launchd로 뜬 서버는 Homebrew·nvm·~/.local/bin 같은 로그인 셸 PATH를 모른다(M4 노트 ⑩a).
/// 앱이 켜질 때 로그인 셸에서 PATH와 claude·codex 위치를 한 번 읽어 <state>/env.json(0600)에 둔다. 서버와 첫 실행 화면이 읽는다.
enum ShellEnv {
    struct Found: Codable { let shell: String; let path: String; let claude: String?; let codex: String?; let at: Date }

    static var file: URL { Railpunch.stateDir.appendingPathComponent("env.json") }

    /// 로그인 셸(-l, 대화형 -i: .zshrc의 PATH도 읽음)을 5초 안에 돌려 PATH·도구 위치를 읽는다. 셸이 찍는 다른 글은 표시줄로 거른다
    static func read() -> Found? {
        let shell = ProcessInfo.processInfo.environment["SHELL"].flatMap { $0.isEmpty ? nil : $0 } ?? "/bin/zsh"
        let p = Process()
        p.executableURL = URL(fileURLWithPath: shell)
        p.arguments = ["-lic", "printf '\\n__RP_PATH__%s\\n' \"$PATH\"; printf '__RP_CLAUDE__%s\\n' \"$(/usr/bin/which claude 2>/dev/null)\"; printf '__RP_CODEX__%s\\n' \"$(/usr/bin/which codex 2>/dev/null)\""]
        let out = Pipe()
        p.standardOutput = out
        p.standardError = FileHandle.nullDevice
        p.standardInput = FileHandle.nullDevice
        do { try p.run() } catch { return nil }
        // 읽기를 먼저 시작한다: .zshrc가 파이프 버퍼(64KB)보다 많이 찍으면 셸이 쓰기에서 멈춰 끝나지 않는다
        final class Box: @unchecked Sendable { var data = Data() }
        let box = Box(), done = DispatchSemaphore(value: 0)
        Thread.detachNewThread { box.data = out.fileHandleForReading.readDataToEndOfFile(); done.signal() }
        if done.wait(timeout: .now() + 5) == .timedOut { p.terminate(); return nil }
        p.waitUntilExit()
        let text = String(data: box.data, encoding: .utf8) ?? ""
        func value(_ tag: String) -> String? {
            guard let line = text.split(separator: "\n").last(where: { $0.hasPrefix(tag) }) else { return nil }
            let v = String(line.dropFirst(tag.count)).trimmingCharacters(in: .whitespaces)
            return v.hasPrefix("/") || tag == "__RP_PATH__" ? (v.isEmpty ? nil : v) : nil   // 별칭(alias)·함수 등 경로가 아닌 답은 버린다
        }
        guard let path = value("__RP_PATH__") else { return nil }
        return Found(shell: shell, path: path, claude: value("__RP_CLAUDE__"), codex: value("__RP_CODEX__"), at: Date())
    }

    /// 읽어서 저장(배포판만). 바깥 스레드에서 부른다
    static func refresh() {
        guard Railpunch.release, let f = read() else { return }
        let fm = FileManager.default
        try? fm.createDirectory(at: Railpunch.stateDir, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        let enc = JSONEncoder()
        enc.dateEncodingStrategy = .iso8601
        enc.outputFormatting = [.prettyPrinted, .sortedKeys]
        guard let data = try? enc.encode(f) else { return }
        // 원자적으로: 같은 폴더 임시 파일(0600)에 쓰고 rename. 서버가 쓰는 도중의 반쪽 파일을 읽지 않게(S37)
        let tmp = Railpunch.stateDir.appendingPathComponent(".env.json.\(getpid()).tmp")
        guard fm.createFile(atPath: tmp.path, contents: data, attributes: [.posixPermissions: 0o600]) else { return }
        if rename(tmp.path, file.path) != 0 { try? fm.removeItem(at: tmp) }
    }
}

/// 첫 실행: 배포판을 처음 켜면 전용 창에 첫 실행 안내(웹 화면 /?welcome=1)를 연다. 한 번 열면 다시 열지 않는다
enum Welcome {
    private static let key = "welcomeShown"
    static var pending: Bool { Railpunch.release && !UserDefaults.standard.bool(forKey: key) }
    static func markShown() { UserDefaults.standard.set(true, forKey: key) }
}

/// 「Railpunch 완전히 끄기·제거」(배포판): 서버 도우미·로그인 자동 실행 등록을 풀고, 원하면 데이터 폴더와 앱을 휴지통으로.
/// 데이터 폴더를 고르면 앱 설정(UserDefaults 도메인 전체: 첫 실행 표시·창 크기·업데이트 설정)과 전용 창 WebKit 저장소
/// (localStorage·sessionStorage·쿠키·캐시)도 지운다. 다시 설치하면 첫 실행 안내·둘러보기가 처음처럼 뜬다(U1, 12/8). 키체인은 건드리지 않는다
@MainActor
enum Uninstall {
    static func run() {
        let a = NSAlert()
        a.messageText = String(localized: "Railpunch를 완전히 끌까요?")
        a.informativeText = String(localized: "서버 도우미와 로그인 자동 실행 등록을 풉니다. 열려 있는 세션은 모두 끝납니다.")
        a.addButton(withTitle: String(localized: "완전히 끄기"))
        a.addButton(withTitle: String(localized: "취소"))
        let data = NSButton(checkboxWithTitle: String(localized: "데이터 폴더도 휴지통으로(토큰·세션 목록·짝 기기, ~/Library/Application Support/Railpunch)"), target: nil, action: nil)
        // Mac id는 데이터 폴더의 device.json 열쇠에서 나온다 → 데이터까지 지우면 다시 설치할 때 새 Mac으로 센다(접속지당 하루 3대, 12/9)
        let dataNote = NSTextField(wrappingLabelWithString: String(localized: "다시 설치하면 새 Mac으로 등록됩니다(같은 인터넷에서 하루 3대까지)"))   // 언어 분기는 Localizable.xcstrings로(전에는 ko/영어 두 갈래)
        dataNote.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
        dataNote.textColor = .secondaryLabelColor
        dataNote.preferredMaxLayoutWidth = 440
        let app = NSButton(checkboxWithTitle: String(localized: "앱도 휴지통으로"), target: nil, action: nil)
        app.state = .on
        let noteRow = NSStackView(views: [dataNote])
        noteRow.edgeInsets = NSEdgeInsets(top: 0, left: 20, bottom: 0, right: 0)   // 체크박스 글자 줄에 맞춤
        let box = NSStackView(views: [data, noteRow, app])
        box.orientation = .vertical
        box.alignment = .leading
        box.spacing = 4
        box.setCustomSpacing(10, after: noteRow)
        box.frame = NSRect(x: 0, y: 0, width: 460, height: 70)
        a.accessoryView = box
        NSApp.activate(ignoringOtherApps: true)
        guard a.runModal() == .alertFirstButtonReturn else { return }

        var problems: [String] = []
        do { try LidControl.shared.remove() } catch { problems.append(String(localized: "뚜껑 도우미(잠자기 막기를 끈 것을 확인하지 못함)")) }   // 끄기 → 확인 → 등록 풀기
        do { try ServerHelper.remove() } catch { problems.append(String(localized: "서버 도우미")) }
        if SMAppService.mainApp.status == .enabled { do { try SMAppService.mainApp.unregister() } catch { problems.append(String(localized: "로그인 자동 실행")) } }
        var trash: [URL] = []
        if data.state == .on, FileManager.default.fileExists(atPath: Railpunch.stateDir.path) { trash.append(Railpunch.stateDir) }
        if app.state == .on { trash.append(Bundle.main.bundleURL) }
        let finish = {
            if !problems.isEmpty {
                let w = NSAlert()
                w.messageText = String(localized: "일부를 풀지 못했습니다: ") + problems.joined(separator: ", ")
                w.informativeText = String(localized: "시스템 설정 → 일반 → 로그인 항목에서 Railpunch를 꺼 주세요.")
                w.runModal()
            }
            NSApp.terminate(nil)
        }
        let wipe = data.state == .on
        Task { @MainActor in
            if wipe { await clearAppData() }
            if trash.isEmpty { finish(); return }
            NSWorkspace.shared.recycle(trash) { _, err in
                if err != nil { problems.append(String(localized: "휴지통으로 옮기기")) }
                MainActor.assumeIsolated { finish() }
            }
        }
    }

    /// 이 앱의 WebKit 저장소 전부와 UserDefaults 도메인 전체를 지운다(데이터 폴더를 고른 경우만)
    static func clearAppData() async {
        let store = WKWebsiteDataStore.default()
        await store.removeData(ofTypes: WKWebsiteDataStore.allWebsiteDataTypes(), modifiedSince: .distantPast)
        if let id = Bundle.main.bundleIdentifier {
            UserDefaults.standard.removePersistentDomain(forName: id)
            UserDefaults.standard.synchronize()
        }
    }
}

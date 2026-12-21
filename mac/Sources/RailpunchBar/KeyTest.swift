import AppKit
import Carbon
import WebKit

// MARK: - 개발용 키 입력 시험(-keytest <폴더>): 전용 창 안 입력칸(textarea)과 xterm에 실제 키 이벤트를 넣고 받은 값을 파일로.
// 실제 세션 터미널에 치지 않도록, 시험용 쪽(같은 웹 서버의 xterm 파일을 불러 쓴다)을 따로 연다. 클립보드·입력기는 끝나면 되돌린다.
@MainActor
enum KeyTest {
    static var dir: URL? {
        let a = ProcessInfo.processInfo.arguments
        guard let i = a.firstIndex(of: "-keytest"), i + 1 < a.count else { return nil }
        return URL(fileURLWithPath: a[i + 1])
    }

    struct K { let code: UInt16; let ch: String; var mods: NSEvent.ModifierFlags = [] }
    static func k(_ s: String) -> [K] {
        let map: [Character: UInt16] = ["a": 0, "s": 1, "d": 2, "f": 3, "h": 4, "g": 5, "z": 6, "x": 7, "c": 8, "v": 9, "b": 11, "q": 12, "w": 13,
                                        "e": 14, "r": 15, "y": 16, "t": 17, "1": 18, "2": 19, "3": 20, "o": 31, "u": 32, "i": 34, "p": 35,
                                        "l": 37, "j": 38, "k": 40, "n": 45, "m": 46, " ": 49]
        return s.map { K(code: map[$0]!, ch: String($0)) }
    }
    static let enter = K(code: 36, ch: "\r"), back = K(code: 51, ch: "\u{7f}")
    static let left = K(code: 123, ch: String(Character(UnicodeScalar(NSLeftArrowFunctionKey)!)), mods: [.function, .numericPad])
    static let ctrlC = K(code: 8, ch: "\u{3}", mods: .control)
    static let cmdV = K(code: 9, ch: "v", mods: .command)

    // 두벌식 「특정 키」 = x m r w j d ␣ z l, 그다음 영어·숫자·지우기·왼쪽·⌘V·Enter·Ctrl+C
    static var seq: [K] { k("xmrwjd zl ab12") + [back, left, cmdV, enter, ctrlC] }

    static let page = """
    <!doctype html><html><head><meta charset="utf-8"><link rel="stylesheet" href="/node_modules/@xterm/xterm/css/xterm.css">
    <script src="/node_modules/@xterm/xterm/lib/xterm.js"></script></head>
    <body style="margin:20px;font:14px -apple-system"><textarea id="ta" rows="3" cols="40"></textarea><div id="t" style="width:600px;height:200px"></div>
    <script>window.out='';window.t=new Terminal();t.open(document.getElementById('t'));t.onData(d=>{window.out+=d});</script></body></html>
    """

    /// 키는 바깥(시험 스크립트)이 실제 HID 이벤트로 친다. 앱은 칸을 맞추고 신호 파일로 차례를 주고받는다.
    ///  ready-<칸> → (스크립트가 침) → done-<칸> → 값 기록. -keyua safari면 Safari 이름표로.
    static func run(web: WKWebView, window: NSWindow, dir: URL) async {
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let pb = NSPasteboard.general
        let savedClip = pb.string(forType: .string)
        pb.clearContents(); pb.setString("P", forType: .string)
        let savedSource = TISCopyCurrentKeyboardInputSource()?.takeRetainedValue()
        if ProcessInfo.processInfo.arguments.contains("safari") {
            web.customUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15"
        }
        if ProcessInfo.processInfo.arguments.contains("reopen") {   // 창 닫기(→ 메뉴바 전용) 뒤 다시 열기 경우
            window.performClose(nil)
            try? await Task.sleep(for: .seconds(1.5))
            WebWindow.shared.show()
            try? await Task.sleep(for: .seconds(1.5))
        }
        web.loadHTMLString(page, baseURL: Railpunch.web)
        try? await Task.sleep(for: .seconds(2.5))
        let ua = (try? await web.evaluateJavaScript("navigator.userAgent") as? String) ?? "?"
        var lines = ["isSafari=\(ua.range(of: "^((?!chrome|android).)*safari", options: [.regularExpression, .caseInsensitive]) != nil)"]
        for (name, sel) in [("textarea", "#ta"), ("xterm", ".xterm-helper-textarea")] {
            window.makeFirstResponder(web)   // 사용자가 화면을 누른 것과 같게(활성화는 앱 코드에 맡긴다)
            _ = try? await web.evaluateJavaScript("document.querySelector('\(sel)').focus(); window.out=''; true")
            if !ProcessInfo.processInfo.arguments.contains("nosel") { selectKorean() }
            try? await Task.sleep(for: .milliseconds(400))
            let done = dir.appendingPathComponent("done-\(name)")
            try? "".write(to: dir.appendingPathComponent("ready-\(name)"), atomically: true, encoding: .utf8)
            for _ in 0..<300 where !FileManager.default.fileExists(atPath: done.path) { try? await Task.sleep(for: .milliseconds(100)) }
            try? await Task.sleep(for: .milliseconds(500))
            let v = (try? await web.evaluateJavaScript(name == "xterm" ? "JSON.stringify(window.out)" : "JSON.stringify(document.querySelector('#ta').value)") as? String) ?? "?"
            lines.append("\(name): \(v)")
        }
        web.customUserAgent = nil
        if let s = savedSource { TISSelectInputSource(s) }
        pb.clearContents(); if let c = savedClip { pb.setString(c, forType: .string) }
        try? lines.joined(separator: "\n").write(to: dir.appendingPathComponent("keys.txt"), atomically: true, encoding: .utf8)
        web.load(URLRequest(url: WebWindow.url()))
    }

    static func press(_ key: K, _ window: NSWindow) async {
        for type in [NSEvent.EventType.keyDown, .keyUp] {
            guard let e = NSEvent.keyEvent(with: type, location: .zero, modifierFlags: key.mods, timestamp: ProcessInfo.processInfo.systemUptime,
                                           windowNumber: window.windowNumber, context: nil, characters: key.ch,
                                           charactersIgnoringModifiers: key.mods.contains(.control) ? "c" : key.ch, isARepeat: false, keyCode: key.code) else { continue }
            NSApp.postEvent(e, atStart: false)
            try? await Task.sleep(for: .milliseconds(60))
        }
    }

    static func selectKorean() {
        let f = [kTISPropertyInputSourceID as String: "com.apple.inputmethod.Korean.2SetKorean"] as CFDictionary
        if let list = TISCreateInputSourceList(f, false)?.takeRetainedValue() as? [TISInputSource], let s = list.first { TISSelectInputSource(s) }
    }
}

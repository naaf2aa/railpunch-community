import AppKit
import CryptoKit

// MARK: - 여러 Mac 1.2.0 메뉴바 일꾼 쪽(MM1, 12/9). 설계 문서 3·4절, DESIGN.md 「여러 Mac」 일꾼 Mac 메뉴바.
//  서버 features.multiMac이 true일 때만 쓴다(배포판 1.2.0 전에는 입구가 없다 — StatusBar가 거른다).
//  - 승인 카드: 「새 Mac이 이 Mac을 다루려 합니다」, 지문 둘(「이 Mac」 = 서버 selfFp만, 「다룰 Mac」 = 기기 열쇠의 keyFP).
//    둘 중 하나라도 모르면 「…」 + [허락] 꺼짐. [거절] 왼쪽 · [허락] 오른쪽, Return 기본 단추 없음(실수로 허락 금지).
//  - 「이 Mac을 다루는 Mac」: 이름 · 연결됨 / 연결 끊김 · 마지막 연결 N분 전, 보는 중 · 입력 중(기본 글자색).
//  - [일꾼 연결 끊기…]: destructive 확인 뒤 DELETE /api/rtc/devices/{id}.

enum MultiMac {
    /// 열쇠 지문(server keyFP·web keyFP와 같은 식): SPKI(base64)의 SHA-256 앞 4바이트 「XXXX-XXXX」
    static func keyFP(_ pubB64: String?) -> String? {
        guard let pubB64, let der = Data(base64Encoded: pubB64), !der.isEmpty else { return nil }
        let h = Array(SHA256.hash(data: der))
        let hex = { (b: ArraySlice<UInt8>) in b.map { String(format: "%02X", $0) }.joined() }
        return hex(h[0..<2]) + "-" + hex(h[2..<4])
    }

    /// 「연결됨」 또는 「연결 끊김 · 마지막 연결 3분 전」(마지막 연결은 끊겼을 때만)
    static func linkText(online: Bool, lastSeen: Date?, now: Date = Date()) -> String {
        if online { return String(localized: "연결됨") }
        guard let t = lastSeen, t.timeIntervalSince1970 > 946_684_800 else { return String(localized: "연결 끊김") }   // Go 빈 시각(0001년) 거름
        let m = Int(now.timeIntervalSince(t) / 60)
        let ago = m < 1 ? String(localized: "방금") : m < 60 ? String(localized: "\(m)분 전") : m < 60 * 24 ? String(localized: "\(m / 60)시간 전") : String(localized: "\(m / 60 / 24)일 전")
        return String(localized: "연결 끊김 · 마지막 연결 \(ago)")
    }

    /// 보는 중 · 입력 중 줄(없으면 빈 배열). 입력 중 = 10초 안에 입력
    static func activityLines(_ a: DeviceActivity?, now: Date = Date()) -> [(symbol: String, text: String)] {
        guard let a else { return [] }
        var out: [(String, String)] = []
        if a.viewing > 0 { out.append(("eye", String(localized: "지금 보는 중 · 세션 \(a.viewing)개"))) }
        if a.typingAt > 0, now.timeIntervalSince1970 * 1000 - Double(a.typingAt) < 10_000 { out.append(("keyboard", String(localized: "입력 중"))) }
        return out
    }

    /// SF Symbol + 글(기본 글자색)인 메뉴 줄
    static func symbolItem(_ symbol: String, _ text: String, indent: Int = 1) -> NSMenuItem {
        let it = NSMenuItem(title: text, action: nil, keyEquivalent: "")
        it.image = NSImage(systemSymbolName: symbol, accessibilityDescription: nil)?
            .withSymbolConfiguration(.init(pointSize: 12, weight: .regular))
        it.attributedTitle = NSAttributedString(string: text, attributes: [.font: NSFont.menuFont(ofSize: 12), .foregroundColor: NSColor.labelColor])
        it.indentationLevel = indent
        it.isEnabled = false
        return it
    }

    // MARK: 승인 카드

    enum Answer { case allow, reject }

    /// 승인 카드(모달). fingerprints는 열려 있는 동안 1초마다 다시 묻는다(서버 selfFp가 늦게 와도 허락할 수 있게)
    @MainActor
    static func approvalCard(name: String, fingerprints: @escaping () async -> (mine: String?, theirs: String?)) async -> Answer {
        let a = NSAlert()
        a.alertStyle = .warning
        a.messageText = String(localized: "다른 컴퓨터에서 이 Mac 제어를 요청했습니다")
        a.informativeText = String(localized: "‘\(name)’에서 이 Mac을 다루려 합니다. 이 Mac의 세션을 모두 보고, 새 세션을 열고, 입력할 수 있습니다(터미널 전체 권한). 두 화면 번호가 같을 때만 허락하세요.")
        // NSAlert는 처음 넣은 단추가 오른쪽 → [허락] 먼저, [거절] 왼쪽. 어느 것도 Return을 받지 않고 둘 다 보통 모양이다
        // (파란 단추는 macOS에서 「Return으로 눌림」이라는 뜻이라 칠하지 않는다, 검토)
        let allow = a.addButton(withTitle: String(localized: "허락"))
        allow.keyEquivalent = ""
        allow.isEnabled = false
        let reject = a.addButton(withTitle: String(localized: "거절"))
        reject.keyEquivalent = "\u{1b}"   // Esc = 거절(안전한 쪽)

        let mineVal = mono("…"), theirsVal = mono("…")
        let note = NSTextField(wrappingLabelWithString: String(localized: "지문을 불러오는 중… 지문 둘이 보여야 허락할 수 있습니다."))
        note.font = .systemFont(ofSize: 13)
        note.textColor = .secondaryLabelColor
        note.preferredMaxLayoutWidth = 300
        let grid = NSGridView(views: [[label(String(localized: "이 Mac")), mineVal], [label(String(localized: "제어하는 컴퓨터")), theirsVal]])
        grid.rowSpacing = 6
        grid.columnSpacing = 16
        grid.rowAlignment = .firstBaseline
        // 승인 경고(1.3.0, DESIGN 「짝 승인 경고」 ①): 지문 아래·단추 바로 위, 13 기본색 글 + 왼쪽 exclamationmark.shield stamp-ink, 바탕·빨간 글 없음
        let shield = NSImageView(image: NSImage(systemSymbolName: "exclamationmark.shield", accessibilityDescription: nil) ?? NSImage())
        shield.symbolConfiguration = .init(pointSize: 13, weight: .regular)
        shield.contentTintColor = AppDelegate.stampInk
        shield.setContentHuggingPriority(.required, for: .horizontal)
        let warnText = NSTextField(wrappingLabelWithString: String(localized: "상대 컴퓨터에 이 Mac의 모든 세션과 셸을 제어할 권한을 부여합니다. 본인의 컴퓨터만 허용하세요."))
        warnText.font = .systemFont(ofSize: 13)
        warnText.textColor = .labelColor
        warnText.preferredMaxLayoutWidth = 280
        let warn = NSStackView(views: [shield, warnText])
        warn.orientation = .horizontal
        warn.alignment = .firstBaseline
        warn.spacing = 6
        let box = NSStackView(views: [grid, note, warn])
        box.orientation = .vertical
        box.alignment = .leading
        box.spacing = 10
        box.frame = NSRect(x: 0, y: 0, width: 300, height: 140)
        a.accessoryView = box

        func apply(_ f: (mine: String?, theirs: String?)) {
            mineVal.stringValue = f.mine ?? "…"
            theirsVal.stringValue = f.theirs ?? "…"
            let ok = f.mine != nil && f.theirs != nil
            allow.isEnabled = ok
            note.isHidden = ok
        }
        apply(await fingerprints())
        // 모달 동안에도 도는 타이머(.modalPanel)로 지문을 다시 묻는다
        var asking = false
        let timer = Timer(timeInterval: 1, repeats: true) { _ in
            MainActor.assumeIsolated {
                guard !asking, !allow.isEnabled else { return }
                asking = true
                Task { @MainActor in apply(await fingerprints()); asking = false }
            }
        }
        RunLoop.main.add(timer, forMode: .modalPanel)
        defer { timer.invalidate() }

        NSApp.activate(ignoringOtherApps: true)
        switch a.runModal() {
        case .alertFirstButtonReturn where allow.isEnabled: return .allow
        default: return .reject
        }
    }

    /// 「<이름> Mac의 연결을 끊을까요?」 — destructive
    @MainActor
    static func confirmDisconnect(name: String) -> Bool {
        let a = NSAlert()
        a.alertStyle = .warning
        a.messageText = String(localized: "\(name)의 연결을 끊을까요?")   // 이름 뒤에 「Mac」·받침 조사를 붙이지 않는다(검토 (C), 「작업실 iMac Mac」 겹침)
        a.informativeText = String(localized: "바로 끊기고, 다시 다루려면 짝을 새로 맺어야 합니다.")
        let cut = a.addButton(withTitle: String(localized: "연결 끊기"))
        cut.hasDestructiveAction = true
        cut.keyEquivalent = ""
        let cancel = a.addButton(withTitle: String(localized: "취소"))
        cancel.keyEquivalent = "\u{1b}"
        NSApp.activate(ignoringOtherApps: true)
        return a.runModal() == .alertFirstButtonReturn
    }

    private static func label(_ s: String) -> NSTextField {
        let t = NSTextField(labelWithString: s)
        t.font = .systemFont(ofSize: 12)
        t.textColor = .secondaryLabelColor
        return t
    }
    private static func mono(_ s: String) -> NSTextField {
        let t = NSTextField(labelWithString: s)
        t.font = NSFont(name: "GeistMono-Regular", size: 15) ?? .monospacedSystemFont(ofSize: 15, weight: .regular)
        t.textColor = .labelColor
        t.isSelectable = true
        return t
    }
}

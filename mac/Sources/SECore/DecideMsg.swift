// 중대 결정 관문 Mac 「Touch ID로 허용」(1.3.0 ⑦ 서버 decide.go와 맞춤, 메뉴바 Decide.swift가 씀).
// 설계 문서 A-3. SSH SE 키와는 다른 키(용도별 분리) — 여기는 계산만.
import CryptoKit
import Foundation

public enum DecideMsg {
    /// 서명할 32바이트: sha256("railpunch-decide-mac1\n" + id + "\n" + nonce(b64url 그대로) + "\n" + hashHex).
    /// 앱은 이것을 CryptoKit signature(for:)에 넣는다(안에서 한 번 더 SHA-256 — 서버는 sha256(msg)로 VerifyASN1).
    public static func message(id: String, nonce: String, hashHex: String) -> Data {
        Data(SHA256.hash(data: Data("railpunch-decide-mac1\n\(id)\n\(nonce)\n\(hashHex)".utf8)))
    }

    /// 서버 macFP: hex(sha256(X9.63 65B)) 앞 16자.
    public static func fingerprint(x963: Data) -> String {
        String(SHA256.hash(data: x963).map { String(format: "%02x", $0) }.joined().prefix(16))
    }

    /// 지문 보이기(휴대폰 신청 카드와 나란히 맞춰 봄): 앞 16자리 소문자 hex를 4자리씩 띄움 「ab12 cd34 ef56 7890」.
    /// hex가 아니면 nil(서버 값을 그대로 보이지 않는다).
    public static func groupedFP(_ fp: String) -> String? {
        let h = String(fp.lowercased().prefix(16))
        guard h.count == 16, h.allSatisfy({ "0123456789abcdef".contains($0) }) else { return nil }
        return stride(from: 0, to: 16, by: 4).map { i in
            String(h[h.index(h.startIndex, offsetBy: i)..<h.index(h.startIndex, offsetBy: i + 4)])
        }.joined(separator: " ")
    }

    /// 서버가 준 값 모양 검사(이상하면 서명하지 않는다): id·nonce는 b64url/영숫자 1–128자, hash는 소문자 hex 64자.
    public static func validRef(id: String, nonce: String, hashHex: String) -> Bool {
        let tok = CharacterSet(charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_=:")
        func ok(_ s: String) -> Bool { (1...128).contains(s.count) && s.unicodeScalars.allSatisfy(tok.contains) }
        let hex = CharacterSet(charactersIn: "0123456789abcdef")
        return ok(id) && ok(nonce) && hashHex.count == 64 && hashHex.unicodeScalars.allSatisfy(hex.contains)
    }

    /// Touch ID 창 이유 문구: 제어·양방향 문자는 ⟪U+XXXX⟫로 보이게 바꾸고(숨기지 않음), 줄은 공백 하나로, n자에서 자름.
    public static func reason(_ text: String, max n: Int = 160) -> String {
        var out = ""
        var lastSpace = false
        for sc in text.unicodeScalars {
            let v = sc.value
            if v == 0x0a || v == 0x0d || v == 0x09 || v == 0x20 {
                if !lastSpace { out.append(" ") }
                lastSpace = true
                continue
            }
            lastSpace = false
            if v < 0x20 || v == 0x7f || (0x80..<0xa0).contains(v) || v == 0x200e || v == 0x200f
                || (0x202a...0x202e).contains(v) || (0x2066...0x2069).contains(v) {
                out += String(format: "⟪U+%04X⟫", v)
            } else {
                out.unicodeScalars.append(sc)
            }
        }
        let t = out.trimmingCharacters(in: .whitespaces)
        return t.count > n ? String(t.prefix(n - 1)) + "…" : t
    }

    /// 중대 결정 Touch ID 사유 글(DESIGN, 개발총괄 결정 12/10): 「Railpunch 중대 결정 · <번호> · <규칙 이름> · <명령>」.
    /// 거르기는 reason 그대로(줄바꿈 → 빈칸, 제어·양방향 → ⟪U+XXXX⟫, 160자). 명령이 맨 뒤라 넘치면 명령 뒤만 「…」.
    /// 규칙이 없으면 그 칸을 뺀다.
    static let fullOnScreen = "(전체는 화면에서)"

    public static func decideReason(ticket: String, rules: [String], command: String, max n: Int = 160) -> String {
        var parts = ["Railpunch 중대 결정", ticket]
        let r = rules.filter { !$0.isEmpty }.joined(separator: ", ")
        if !r.isEmpty { parts.append(r) }
        parts.append(command)
        let full = reason(parts.joined(separator: " · "), max: Int.max)
        guard full.count > n else { return full }
        // 서버 요약이 「(전체는 화면에서)」로 끝나면 그 꼬리는 남기고 명령 쪽만 「…」(⑦ reason)
        if full.hasSuffix(fullOnScreen), n > fullOnScreen.count + 1 {
            let body = full.dropLast(fullOnScreen.count).trimmingCharacters(in: .whitespaces)
            return String(body.prefix(n - fullOnScreen.count - 1)) + "…" + fullOnScreen
        }
        return String(full.prefix(n - 1)) + "…"
    }
}

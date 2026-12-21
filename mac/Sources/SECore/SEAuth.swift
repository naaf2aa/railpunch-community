// Secure Enclave SSH 키 도우미(1.3.0 ⑧)가 쓰는 순수 판단. 설계 문서.
// 도우미는 이 모양이 맞는 데이터만 서명한다: 임의 데이터 서명기가 되지 않게.
import Foundation

public enum SEAuth {
    public static let keyAlgo = "ecdsa-sha2-nistp256"
    static let curve = "nistp256"
    static let msgUserAuthRequest: UInt8 = 50

    /// SSH 공개 키 blob: string "ecdsa-sha2-nistp256" ‖ string "nistp256" ‖ string Q(x9.63, 65바이트).
    public static func publicKeyBlob(x963: Data) -> Data {
        var b = Data()
        putString(&b, Data(keyAlgo.utf8))
        putString(&b, Data(curve.utf8))
        putString(&b, x963)
        return b
    }

    public struct Request: Equatable {
        public let user: String
        public let publicKeyBlob: Data
    }

    public enum ParseError: Error, Equatable {
        case shape(String)
    }

    /// RFC 4252 §7 publickey 인증 서명 데이터:
    ///   string session id ‖ byte 50 ‖ string user ‖ string "ssh-connection" ‖ string "publickey" ‖ bool TRUE
    ///   ‖ string "ecdsa-sha2-nistp256" ‖ string 공개 키 blob
    /// 남는 바이트가 있거나 하나라도 다르면 거부한다.
    public static func parseUserAuth(_ d: Data) throws -> Request {
        var r = Reader(d)
        let sid = try r.string()
        // 세션 id = 키 교환 해시 출력(SHA-1 20, SHA-256 32, SHA-384 48, SHA-512 64)
        guard [20, 32, 48, 64].contains(sid.count) else { throw ParseError.shape("session id") }
        guard try r.byte() == msgUserAuthRequest else { throw ParseError.shape("message") }
        let user = try r.string()
        // user도 Touch ID 이유 문구에 들어간다: host와 같은 규칙(제어·C1·양방향 제어 없음), 1–256바이트
        guard (1...256).contains(user.count), let u = String(data: user, encoding: .utf8), safeText(u, max: 256) else {
            throw ParseError.shape("user")
        }
        guard try r.string() == Data("ssh-connection".utf8) else { throw ParseError.shape("service") }
        guard try r.string() == Data("publickey".utf8) else { throw ParseError.shape("method") }
        guard try r.byte() == 1 else { throw ParseError.shape("has signature") }
        guard try r.string() == Data(keyAlgo.utf8) else { throw ParseError.shape("algorithm") }
        let blob = try r.string()
        guard r.atEnd else { throw ParseError.shape("trailing") }
        return Request(user: u, publicKeyBlob: blob)
    }

    /// Touch ID 사유 글 전체(서버 seReasonLabel이 만든다). 화면을 속이지 않게 엄격히 본다:
    /// 1–600자, 제어 문자·C1·양방향 표시·제어(U+061C, U+200E/F, U+202A–202E, U+2066–2069)·폭 없는 문자(U+200B–200D, U+2060–2064, U+FEFF)·줄 구분(U+2028/9) 없음. 서버도 같은 규칙으로 먼저 거른다.
    public static func validLabel(_ s: String) -> Bool { safeText(s, max: 600) }

    /// 사유 글이 「Railpunch 원격 접속…」로 시작하고, 마지막 「 · 」 뒤가 서명 데이터의 「user@」로 시작해 비지 않은 주소가 붙는지.
    /// 서버가 고른 글을 그대로 보이되, 창에 보이는 사용자는 실제로 서명하는 userauth의 사용자와 같아야 한다.
    public static func reasonMatches(_ label: String, user: String) -> Bool {
        guard label.hasPrefix("Railpunch 원격 접속"), let r = label.range(of: " · ", options: .backwards) else { return false }
        let tail = label[r.upperBound...]
        let want = user + "@"
        return tail.hasPrefix(want) && tail.count > want.count
    }

    /// 1–max 글자, 제어 문자·C1·양방향 표시·제어·폭 없는 문자·줄 구분 없음(label·user 공용, 서버 seHiddenRune과 같은 목록).
    static func safeText(_ s: String, max: Int) -> Bool {
        guard !s.isEmpty, s.unicodeScalars.count <= max else { return false }
        return !s.unicodeScalars.contains { sc in
            let v = sc.value
            return v < 0x20 || v == 0x7f || (0x80..<0xa0).contains(v)
                || v == 0x061c || v == 0x200e || v == 0x200f || (0x202a...0x202e).contains(v) || (0x2066...0x2069).contains(v)
                || (0x200b...0x200d).contains(v) || (0x2060...0x2064).contains(v) || v == 0xfeff || v == 0x2028 || v == 0x2029
        }
    }

    static func putString(_ b: inout Data, _ s: Data) {
        var n = UInt32(s.count).bigEndian
        b.append(Data(bytes: &n, count: 4))
        b.append(s)
    }

    struct Reader {
        let d: [UInt8]
        var i = 0
        init(_ data: Data) { d = [UInt8](data) }
        var atEnd: Bool { i == d.count }
        mutating func byte() throws -> UInt8 {
            guard i < d.count else { throw ParseError.shape("short") }
            defer { i += 1 }
            return d[i]
        }
        mutating func string() throws -> Data {
            guard d.count - i >= 4 else { throw ParseError.shape("short") }
            let n = Int(d[i]) << 24 | Int(d[i + 1]) << 16 | Int(d[i + 2]) << 8 | Int(d[i + 3])
            i += 4
            guard n <= d.count - i else { throw ParseError.shape("length") }
            defer { i += n }
            return Data(d[i..<(i + n)])
        }
    }
}

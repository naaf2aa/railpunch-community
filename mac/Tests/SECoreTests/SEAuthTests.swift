import XCTest
@testable import SECore

final class SEAuthTests: XCTestCase {
    let q = Data([0x04] + [UInt8](repeating: 7, count: 64))

    func put(_ b: inout Data, _ s: Data) { SEAuth.putString(&b, s) }
    func put(_ b: inout Data, _ s: String) { SEAuth.putString(&b, Data(s.utf8)) }

    func userauth(sid: Int = 32, msg: UInt8 = 50, user: String = "qa", service: String = "ssh-connection",
                  method: String = "publickey", has: UInt8 = 1, algo: String = SEAuth.keyAlgo, blob: Data? = nil, tail: Data = Data()) -> Data {
        var b = Data()
        put(&b, Data(repeating: 1, count: sid))
        b.append(msg)
        put(&b, user)
        put(&b, service)
        put(&b, method)
        b.append(has)
        put(&b, algo)
        put(&b, blob ?? SEAuth.publicKeyBlob(x963: q))
        b.append(tail)
        return b
    }

    func testGood() throws {
        let r = try SEAuth.parseUserAuth(userauth())
        XCTAssertEqual(r.user, "qa")
        XCTAssertEqual(r.publicKeyBlob, SEAuth.publicKeyBlob(x963: q))
    }

    func testRejects() {
        let bad: [Data] = [
            Data(), Data("hello".utf8), Data(repeating: 0, count: 32),
            userauth(sid: 8), userauth(sid: 33), userauth(sid: 65), userauth(msg: 51), userauth(user: ""),
            userauth(user: "a\u{1b}b"), userauth(user: "qa\u{202E}evil"), userauth(user: "qa\u{2066}x"), userauth(user: "qa\u{85}"),
            userauth(user: "qa\u{200F}"), userauth(user: String(repeating: "a", count: 257)), userauth(service: "ssh-userauth"), userauth(method: "password"),
            userauth(has: 0), userauth(algo: "ssh-ed25519"), userauth(tail: Data([0])),
        ]
        for (i, d) in bad.enumerated() {
            XCTAssertThrowsError(try SEAuth.parseUserAuth(d), "case \(i)")
        }
        // 길이가 남은 바이트보다 큰 문자열
        var b = Data([0, 0, 0, 200]); b.append(Data(repeating: 1, count: 10))
        XCTAssertThrowsError(try SEAuth.parseUserAuth(b))
    }

    func testBlobShape() {
        let b = SEAuth.publicKeyBlob(x963: q)
        XCTAssertEqual(b.count, 4 + 19 + 4 + 8 + 4 + 65)
    }

    func testSessionIDLengths() throws {
        for n in [20, 32, 48, 64] { XCTAssertNoThrow(try SEAuth.parseUserAuth(userauth(sid: n)), "\(n)") }
    }

    func testLabel() {
        XCTAssertTrue(SEAuth.validLabel("web1.example.com:22"))
        XCTAssertTrue(SEAuth.validLabel("[::1]:2222"))
        for bad in ["", "web\u{202e}1:22", "a\nb", "a\u{1b}[31m", "x\u{2066}", "\u{85}", "a\u{61c}b", "a\u{200b}b", "a\u{200d}b", "a\u{2060}b", "a\u{2064}b", "a\u{feff}b", "a\u{2028}b", "a\u{2029}b", String(repeating: "a", count: 601)] {
            XCTAssertFalse(SEAuth.validLabel(bad), bad.debugDescription)
        }
    }

    func testReasonBindsUser() {
        XCTAssertTrue(SEAuth.reasonMatches("Railpunch 원격 접속 · Air · qa@air.local:22", user: "qa"))
        XCTAssertTrue(SEAuth.reasonMatches("Railpunch 원격 접속 1/2 · a · b · j@h:22", user: "j"))
        XCTAssertTrue(SEAuth.reasonMatches("Railpunch 원격 접속 · qa@h:22", user: "qa"))
        for bad in ["Railpunch 원격 접속 · Air · root@air.local:22", "Railpunch 원격 접속 · Air · qa", "Railpunch 원격 접속 · Air · dgx@h:22",
                    "Railpunch: qa@h:22 원격 접속", "다른 앱 · qa@h:22", "Railpunch 원격 접속 · qa@"] {
            XCTAssertFalse(SEAuth.reasonMatches(bad, user: "qa"), bad)
        }
    }
}

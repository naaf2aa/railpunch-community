import CryptoKit
import XCTest
@testable import SECore

final class DecideMsgTests: XCTestCase {
    func testMessageMatchesServer() {
        // 서버 decide.go macSigMsg와 같은 계산(Go: sha256.Sum256([]byte("railpunch-decide-mac1\n"+id+"\n"+nonce+"\n"+hashHex)))
        let m = DecideMsg.message(id: "d1", nonce: "n_-1", hashHex: String(repeating: "a", count: 64))
        let want = Data(SHA256.hash(data: Data("railpunch-decide-mac1\nd1\nn_-1\n\(String(repeating: "a", count: 64))".utf8)))
        XCTAssertEqual(m, want)
        XCTAssertEqual(m.count, 32)
    }

    func testSignatureVerifiesLikeServer() throws {
        // 서버: ecdsa.VerifyASN1(pk, sha256(msg), sig) — CryptoKit은 signature(for: msg)가 sha256(msg)를 서명
        let k = P256.Signing.PrivateKey()
        let msg = DecideMsg.message(id: "x", nonce: "y", hashHex: String(repeating: "0", count: 64))
        let sig = try k.signature(for: msg)
        let digest = SHA256.hash(data: msg)
        XCTAssertTrue(k.publicKey.isValidSignature(try P256.Signing.ECDSASignature(derRepresentation: sig.derRepresentation), for: digest))
    }

    func testFingerprint() {
        let x = Data([4] + [UInt8](repeating: 1, count: 64))
        let full = SHA256.hash(data: x).map { String(format: "%02x", $0) }.joined()
        XCTAssertEqual(DecideMsg.fingerprint(x963: x), String(full.prefix(16)))
    }

    func testValidRef() {
        let h = String(repeating: "f", count: 64)
        XCTAssertTrue(DecideMsg.validRef(id: "d-1", nonce: "abc_-=", hashHex: h))
        XCTAssertFalse(DecideMsg.validRef(id: "d\n1", nonce: "a", hashHex: h))
        XCTAssertFalse(DecideMsg.validRef(id: "d", nonce: "", hashHex: h))
        XCTAssertFalse(DecideMsg.validRef(id: "d", nonce: "a", hashHex: String(repeating: "F", count: 64)))
        XCTAssertFalse(DecideMsg.validRef(id: "d", nonce: "a", hashHex: "ab"))
    }

    func testReason() {
        XCTAssertEqual(DecideMsg.reason("rm -rf\n  build"), "rm -rf build")
        XCTAssertEqual(DecideMsg.reason("a\u{202e}b"), "a⟪U+202E⟫b")
        XCTAssertEqual(DecideMsg.reason("\u{1b}[31m"), "⟪U+001B⟫[31m")
        XCTAssertEqual(DecideMsg.reason(String(repeating: "가", count: 300)).count, 160)
    }

    func testGroupedFP() {
        XCTAssertEqual(DecideMsg.groupedFP("AB12cd34ef567890ffff"), "ab12 cd34 ef56 7890")
        XCTAssertNil(DecideMsg.groupedFP("ab12"))
        XCTAssertNil(DecideMsg.groupedFP("zz12cd34ef567890"))
    }

    func testDecideReason() {
        XCTAssertEqual(DecideMsg.decideReason(ticket: "R-12", rules: ["되돌릴 수 없는 삭제"], command: "rm -rf /tmp/x\n && ls"),
                       "Railpunch 중대 결정 · R-12 · 되돌릴 수 없는 삭제 · rm -rf /tmp/x && ls")
        XCTAssertEqual(DecideMsg.decideReason(ticket: "R-1", rules: [], command: "a\u{202e}b"), "Railpunch 중대 결정 · R-1 · a⟪U+202E⟫b")
        let long = DecideMsg.decideReason(ticket: "R-9", rules: ["del", "push"], command: String(repeating: "x", count: 300))
        XCTAssertEqual(long.count, 160)
        XCTAssertTrue(long.hasPrefix("Railpunch 중대 결정 · R-9 · del, push · xxx"))
        XCTAssertTrue(long.hasSuffix("x…"))
        let srv = String(repeating: "y", count: 150) + "…(전체는 화면에서)"   // ⑦ reason이 이미 잘린 경우
        let r = DecideMsg.decideReason(ticket: "R-9", rules: ["del"], command: srv)
        XCTAssertEqual(r.count, 160)
        XCTAssertTrue(r.hasSuffix("y…(전체는 화면에서)"), r)
    }
}

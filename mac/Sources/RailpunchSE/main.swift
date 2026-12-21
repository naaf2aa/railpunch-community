// railpunch-se: Secure Enclave SSH 키 도우미(1.3.0 ⑧). 설계 문서(⑥ 감사 반영판).
//
// 약속(좁게):
//   - 하위 명령은 인자 하나: probe | create [--presence] | sign. 다른 인자는 거부.
//   - 입력은 표준 입력 JSON 한 줄(sign만), 출력은 표준 출력 JSON 한 줄, 그리고 끝. 상주·소켓 없음.
//   - 키 덩어리(SE가 감싼 개인 키, 이 Mac의 SE에서만 풀림)는 **이 도우미만** 다룬다: 자기 키체인 항목
//     (서비스 「Railpunch se key」, 계정 「ssh-p256」, 파일 기반 로그인 키체인)에 쓰고 읽는다. 기본 ACL = 만든 앱 =
//     이 도우미의 코드 서명이라, 바꿔치기한 도우미가 읽으려 하면 macOS가 사람에게 묻는다. 덩어리는 밖으로 내보내지 않는다.
//   - sign은 SSH publickey 인증 데이터(RFC 4252 §7)이고 그 안의 공개 키가 이 키일 때만 서명한다(SECore.SEAuth).
//   - 배포판(팀 서명)이면 부모 프로세스가 같은 팀으로 서명된 것일 때만 동작한다. ad hoc(개발판)은 이 검사를 건너뛴다.
//   - 데이터·서명 값은 어디에도 기록하지 않는다.
import CryptoKit
import Foundation
import LocalAuthentication
import SECore
import Security

struct Fail: Error { let code: String }

func out(_ obj: [String: Any]) {
    let d = (try? JSONSerialization.data(withJSONObject: obj, options: [.sortedKeys])) ?? Data("{\"error\":\"internal\"}".utf8)
    FileHandle.standardOutput.write(d)
    FileHandle.standardOutput.write(Data("\n".utf8))
}

func fail(_ code: String) -> Never {
    out(["error": code])
    exit(1)
}

// MARK: 서명 확인

/// 자기 서명의 팀 ID(ad hoc이면 nil).
func teamID(of code: SecCode) -> String? {
    var st: SecStaticCode?
    guard SecCodeCopyStaticCode(code, [], &st) == errSecSuccess, let st else { return nil }
    var info: CFDictionary?
    guard SecCodeCopySigningInformation(st, SecCSFlags(rawValue: kSecCSSigningInformation), &info) == errSecSuccess,
          let d = info as? [String: Any] else { return nil }
    return d[kSecCodeInfoTeamIdentifier as String] as? String
}

/// 배포판: 부모가 같은 팀 Developer ID 서명이어야 한다. 개발판(ad hoc)은 통과.
func checkParent() {
    var me: SecCode?
    guard SecCodeCopySelf([], &me) == errSecSuccess, let me else { fail("bad-caller") }
    guard let team = teamID(of: me) else { return }
    guard team.allSatisfy({ $0.isLetter || $0.isNumber }) else { fail("bad-caller") }
    let ppid = getppid()
    guard ppid > 1 else { fail("bad-caller") }
    var parent: SecCode?
    let attrs = [kSecGuestAttributePid: NSNumber(value: ppid)] as CFDictionary
    guard SecCodeCopyGuestWithAttributes(nil, attrs, [], &parent) == errSecSuccess, let parent else { fail("bad-caller") }
    var req: SecRequirement?
    let text = "anchor apple generic and certificate leaf[subject.OU] = \"\(team)\""
    guard SecRequirementCreateWithString(text as CFString, [], &req) == errSecSuccess, let req,
          SecCodeCheckValidity(parent, [], req) == errSecSuccess else { fail("bad-caller") }
}

// MARK: 입력

/// 표준 입력 한 줄(64KiB까지). 줄 끝 없이 닫혀도 받는다.
func readLine64K() -> Data {
    var buf = Data()
    let h = FileHandle.standardInput
    while buf.count <= 65536 {
        let chunk = h.availableData
        if chunk.isEmpty { break }
        if let nl = chunk.firstIndex(of: 0x0a) {
            buf.append(chunk[chunk.startIndex..<nl])
            return buf
        }
        buf.append(chunk)
    }
    if buf.count > 65536 { fail("bad-request") }
    return buf
}

// MARK: 명령

func probe() {
    out(["available": SecureEnclave.isAvailable])
}

// MARK: 키체인(이 도우미의 항목)

let kcService = "Railpunch se key"
let kcAccount = "ssh-p256"

func kcQuery() -> [String: Any] {
    // kSecUseDataProtectionKeychain을 쓰지 않는다: 파일 기반 로그인 키체인, 기본 ACL = 만든 앱(이 도우미)
    [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: kcService, kSecAttrAccount as String: kcAccount]
}

func kcFail(_ st: OSStatus) -> Never {
    switch st {
    case errSecItemNotFound: fail("se-key-none")
    case errSecUserCanceled, errSecAuthFailed, errSecInteractionNotAllowed: fail("keychain-denied")
    default: fail("keychain-error")
    }
}

func kcReadBlob() -> Data {
    var q = kcQuery()
    q[kSecReturnData as String] = true
    q[kSecMatchLimit as String] = kSecMatchLimitOne
    var out: CFTypeRef?
    let st = SecItemCopyMatching(q as CFDictionary, &out)
    guard st == errSecSuccess, let d = out as? Data, !d.isEmpty else { kcFail(st == errSecSuccess ? errSecItemNotFound : st) }
    return d
}

func kcWriteBlob(_ d: Data) {
    let del = SecItemDelete(kcQuery() as CFDictionary)
    guard del == errSecSuccess || del == errSecItemNotFound else { kcFail(del) }
    var q = kcQuery()
    q[kSecValueData as String] = d
    q[kSecAttrLabel as String] = "Railpunch Secure Enclave SSH 키"
    let st = SecItemAdd(q as CFDictionary, nil)
    guard st == errSecSuccess else { kcFail(st) }
    guard kcReadBlob() == d else { fail("keychain-error") }
}

// MARK: 명령

/// create: 새 SE 키를 만들어 자기 키체인 항목에 쓴다(있던 키는 갈아 끼움). 내보내는 것은 공개 키뿐.
func create(presence: Bool) {
    guard SecureEnclave.isAvailable else { fail("se-unavailable") }
    var flags: SecAccessControlCreateFlags = [.privateKeyUsage]
    if presence { flags.insert(.userPresence) }
    // AfterFirstUnlock: Mac 화면이 잠겨 있어도(휴대폰에서 열기) 쓸 수 있게. ThisDeviceOnly: 백업·이전으로 안 옮겨짐.
    guard let ac = SecAccessControlCreateWithFlags(nil, kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly, flags, nil) else {
        fail("internal")
    }
    let k: SecureEnclave.P256.Signing.PrivateKey
    do { k = try SecureEnclave.P256.Signing.PrivateKey(accessControl: ac) } catch { fail("internal") }
    kcWriteBlob(k.dataRepresentation)
    out(["pub": k.publicKey.x963Representation.base64EncodedString()])
}

/// 다른 확인 창이 이 확인을 취소했는지(LAError.systemCancel -4 「Canceled by another authentication」, 실기 C1 12/10).
/// CryptoKit이 CryptoTokenKit 오류로 감싸 올 수 있어 밑 오류까지 본다. 사용자가 거부한 것이 아니므로 "interrupted".
func isInterrupted(_ error: Error) -> Bool {
    var e: NSError? = error as NSError
    for _ in 0..<4 {
        guard let cur = e else { return false }
        if cur.domain == LAError.errorDomain && cur.code == LAError.Code.systemCancel.rawValue { return true }
        e = cur.userInfo[NSUnderlyingErrorKey] as? NSError
    }
    return false
}

func isDenied(_ error: Error) -> Bool {
    let e = error as NSError
    if e.domain == LAError.errorDomain { return true }
    // CryptoTokenKit: canceledByUser -4, authenticationFailed -5, authenticationNeeded -9
    if e.domain == "CryptoTokenKit" { return [-4, -5, -9].contains(e.code) }
    return false
}

/// sign: 입력 {data, label}. 키 덩어리는 입력으로 받지 않고 자기 항목에서 읽는다.
func sign() {
    guard SecureEnclave.isAvailable else { fail("se-unavailable") }
    struct In: Decodable { let data: String; let label: String }
    let line = readLine64K()
    // 칸은 data·label 둘뿐(키 덩어리 같은 다른 칸이 오면 무시하지 않고 거부)
    guard let obj = try? JSONSerialization.jsonObject(with: line) as? [String: Any], Set(obj.keys) == ["data", "label"],
          let req = try? JSONDecoder().decode(In.self, from: line),
          let data = Data(base64Encoded: req.data), !data.isEmpty, SEAuth.validLabel(req.label) else { fail("bad-request") }
    let ua: SEAuth.Request
    do { ua = try SEAuth.parseUserAuth(data) } catch { fail("not-userauth") }
    guard SEAuth.reasonMatches(req.label, user: ua.user) else { fail("bad-request") } // 창의 user = 서명하는 user

    let blob = kcReadBlob()
    let ctx = LAContext()
    ctx.localizedReason = req.label // 서버 seReasonLabel: 「Railpunch 원격 접속[ 1/2] · 이름 · user@주소:포트」
    let key: SecureEnclave.P256.Signing.PrivateKey
    do {
        key = try SecureEnclave.P256.Signing.PrivateKey(dataRepresentation: blob, authenticationContext: ctx)
    } catch {
        fail("key-invalid")
    }
    guard ua.publicKeyBlob == SEAuth.publicKeyBlob(x963: key.publicKey.x963Representation) else { fail("key-mismatch") }
    do {
        let sig = try key.signature(for: data) // SHA-256(data) — ecdsa-sha2-nistp256
        out(["sig": sig.rawRepresentation.base64EncodedString()])
    } catch {
        fail(isInterrupted(error) ? "interrupted" : isDenied(error) ? "denied" : "key-invalid")
    }
}

// MARK: 시작

let args = Array(CommandLine.arguments.dropFirst())
checkParent()
switch args {
case ["probe"]: probe()
case ["create"]: create(presence: false)
case ["create", "--presence"]: create(presence: true)
case ["sign"]: sign()
default: fail("bad-request")
}
exit(0)

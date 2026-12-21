import Foundation

// MARK: - Railpunch 서버와 주고받는 것
// 서버: http://127.0.0.1:4317, 토큰은 ~/.hatch/token (화면·로그에 절대 내지 않는다)

/// 이지 모드 스위치(12/13 사용자 결정 「이지 모드는 1.4.1로」): 1.4.0 동안 false, next-beta(1.4.1 줄)에서 true로 켬(사용자 12/13 「지금 켜자」).
/// 웹 web/src/features.ts `EASY_ENABLED`, iOS ios/Live/AskLive.swift `Feature.easyEnabled`와 같은 뜻·같은 이름.
/// 메뉴바에서 이지에만 쓰는 길은 ⌥Space 창의 이지 「답하기」(전용 창 /?ask=)와 이지 「진행 보기」(전용 창 /)뿐이다. 꺼져 있으면 웹이 mode "easy"를 보내도(옛 웹 판) 일반 길로 간다.
/// ⌥Space 부르기 창 자체는 일반 모드 기능이라 그대로다(모드 메뉴·브리핑·차장은 메뉴바에 없음)
enum Feature {
    static let easyEnabled = true
}

enum Railpunch {
    /// 판(M4): 앱 Info.plist의 RailpunchEdition이 release면 배포판, 없으면 개발판.
    ///  - 개발판: 서버 4317(launchd ch.railpun.server, 저장소의 hatch-server), 화면 Vite 5179, 상태 ~/.hatch
    ///  - 배포판: 서버 4318(앱 안 Helpers/railpunch-server, SMAppService 도우미), 화면도 서버가 같은 포트로, 상태 ~/Library/Application Support/Railpunch
    static let release = (Bundle.main.object(forInfoDictionaryKey: "RailpunchEdition") as? String) == "release"
    private static let home = FileManager.default.homeDirectoryForCurrentUser
    /// 상태 폴더(토큰 등). 서버 -state와 같은 곳
    static let stateDir = release ? home.appendingPathComponent("Library/Application Support/Railpunch") : home.appendingPathComponent(".hatch")
    /// 개발용: RAILPUNCH_URL 환경 변수로 다른 서버(가짜 서버 등)를 가리킬 수 있다
    static let server = ProcessInfo.processInfo.environment["RAILPUNCH_URL"].flatMap(URL.init(string:))
        ?? URL(string: release ? "http://127.0.0.1:4318" : "http://127.0.0.1:4317")!
    /// 웹 화면: 배포판은 서버가 같은 포트로 내준다
    static let web = release ? server : URL(string: "http://localhost:5179")!
    /// 오픈소스 고지(A30, 웹 W87 licenses.html). 배포판은 앱 안 웹 빌드라 설치된 판과 맞고 오프라인에서도 열린다
    static let licenses = web.appendingPathComponent("licenses.html")
    static let phone = "https://app.railpun.ch"   // 휴대폰 화면(M10: railpun.ch는 안내 사이트, 앱은 app.railpun.ch)
    static let tokenFile = stateDir.appendingPathComponent("token")
    static let serverBinary = release
        ? Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/railpunch-server")
        : home.appendingPathComponent("dev/Railpunch/server/hatch-server")
    static let logDir = release ? stateDir.appendingPathComponent("logs") : home.appendingPathComponent("Library/Logs/Railpunch")

    /// 웹 화면 주소. 토큰을 한 번 실어 보내면 화면이 로그인 세션으로 바꾸고 주소에서 지운다(이 Mac 안에서만 오간다).
    static func webURL(ticket: String? = nil) -> URL {
        var c = URLComponents(url: web, resolvingAgainstBaseURL: false)!
        var q: [URLQueryItem] = []
        if let raw = try? String(contentsOf: tokenFile, encoding: .utf8) {
            let t = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            if !t.isEmpty { q.append(URLQueryItem(name: "token", value: t)) }
        }
        if let ticket { q.append(URLQueryItem(name: "ticket", value: ticket)) }
        c.queryItems = q.isEmpty ? nil : q
        return c.url ?? web
    }

    /// 휴대폰 짝 맺기 화면(6자리 번호·QR)
    static func pairURL() -> URL {
        let base = webURL()
        var c = URLComponents(url: base, resolvingAgainstBaseURL: false)!
        c.path = "/rtc.html"
        return c.url ?? base
    }

    /// 티켓 하나를 웹 화면에서 바로 여는 주소
    static func ticketURL(_ ticket: String) -> URL { webURL(ticket: ticket) }
}

/// 세션이 사람에게 물은 질문(서버 SessionAsk). 메뉴바는 보여 주고 창으로 잇기만 한다(답하기는 창에서 — 휴대폰 입력 관문·결정 대기 검사가 서버에 있음)
struct SessionAsk: Decodable, Equatable {
    let id: String
    let question: String
    let options: [String]?
}

/// 사람의 답을 기다리는 내용
struct Wait: Decodable, Equatable {
    let kind: String          // permission | question | trust | hooks
    let text: String
    let options: [String]?
    let reqId: String?        // 답에 함께 보내야 서버가 받는다
    let manual: Bool?         // true면 버튼 없이 터미널에서 직접 답한다
    var answerable: Bool { manual != true && !(reqId ?? "").isEmpty }
}

/// 짝 맺은 휴대폰
struct Device: Decodable, Equatable, Identifiable {
    let id: String
    let name: String
    let pairedAt: Date
    let pending: Bool?
    let via: String?
    /// 기기 열쇠(SPKI DER, base64). 「다룰 Mac」 지문을 여기서 계산한다(MM1)
    let pub: String?
    /// web | app | mac(이 Mac을 다루는 Mac, 여러 Mac 1.2.0) | 빈 값
    let kind: String?
    /// 마지막 연결(Go 빈 시각이면 1970 이전 값)
    let lastSeen: Date?
    var isMac: Bool { kind == "mac" }
}

/// 이 Mac을 다루는 Mac이 지금 하는 일(서버 macActivity): 보는 세션 수, 마지막 입력(ms)
struct DeviceActivity: Decodable, Equatable {
    let viewing: Int
    let typingAt: Int64
}

struct DeviceList: Decodable, Equatable {
    let devices: [Device]
    let online: [String: Bool]
    let remote: Bool
    let activity: [String: DeviceActivity]?
    /// 이 Mac 기기 열쇠 지문(서버 keyFP). features.multiMac일 때만 온다. 승인 카드 「이 Mac」 줄은 이것만 쓴다
    let selfFp: String?
}

/// 웹 화면이 붙여 둔 티켓 정보(필요한 것만 읽는다)
struct Meta: Decodable, Equatable {
    let id: String?
    let text: String?

    // 웹 화면이 meta 모양을 바꿔도 목록 전체가 깨지지 않도록 하나씩 느슨하게 읽는다
    private enum K: String, CodingKey { case id, text }
    init(from decoder: Decoder) throws {
        let c = try? decoder.container(keyedBy: K.self)
        id = (try? c?.decodeIfPresent(String.self, forKey: .id)) ?? nil
        text = (try? c?.decodeIfPresent(String.self, forKey: .text)) ?? nil
    }
}

struct Session: Decodable, Identifiable, Equatable {
    let id: String
    let project: String
    let agent: String
    let prompt: String
    let meta: Meta?
    let createdAt: Date
    let lastOutput: Date?
    let exited: Bool
    let ended: Bool?          // 사람이 「끝」으로 정함(서버 Session.ended, 없으면 false)
    let state: String?        // working | waiting | idle (셸은 비어 있음)
    let wait: Wait?
    let stateAt: Date?
    let name: String?         // Claude /rename 이름
    let msgUnread: Int?       // 받은 안 읽은 메시지(서버 목록에서 채움)
    let msgPending: Int?      // 보내기 전 확인을 기다리는 메시지
    let ask: SessionAsk?      // railpunch_ask·railpunch_decide로 물은 열린 질문(서버 Session.ask, 1.2.0). 권한 창(wait)과 따로 오고 state는 working 그대로
    let easyWork: Bool?       // 이지 비서(차장)가 연 작업 세션(서버 Session.easyWork, 1.4.1): 이지 모드면 알림을 그 일 하나로 묶는다

    /// 화면에 보이는 티켓 번호(D-03 같은 것)
    var ticket: String { meta?.id ?? id }
    /// 요청 내용 한 줄
    var title: String {
        let t = meta?.text ?? prompt
        return t.isEmpty ? agent : t
    }
    /// 끝남: 프로그램이 닫혔거나 사람이 끝으로 정함(웹 live.ts와 같은 기준)
    var isDone: Bool { exited || ended == true }
    var isWaiting: Bool { !isDone && state == "waiting" && wait != nil }
    /// 열린 질문(railpunch_ask)이 있음: 웹 live.ts처럼 확인 필요로 센다(A13)
    var hasAsk: Bool { !isDone && ask != nil }
    /// 확인 필요: 권한 창을 기다리거나 열린 질문이 있음
    var needsYou: Bool { isWaiting || hasAsk }
    var isWorking: Bool { !isDone && state == "working" }
    /// 쉬는 중: 답을 마치고 다음 지시를 기다림(살아 있음, 끝남이 아님)
    var isResting: Bool { !isDone && state == "idle" }
    /// 마지막으로 무언가 바뀐 때(최근에 끝난 것을 고를 때 쓴다)
    var lastChange: Date {
        [createdAt, lastOutput, stateAt].compactMap { $0 }.filter { $0.timeIntervalSince1970 > 0 }.max() ?? createdAt
    }
}

enum APIError: Error {
    case unreachable, unauthorized, noToken, http(Int, String)
}

/// 서버 요청 담당. 토큰은 처음 한 번 읽고, 401이 오면 파일을 다시 읽어 한 번 더 시도한다.
actor APIClient {
    private var token: String?
    private let session: URLSession = {
        let c = URLSessionConfiguration.ephemeral
        c.timeoutIntervalForRequest = 3
        c.timeoutIntervalForResource = 5
        c.requestCachePolicy = .reloadIgnoringLocalCacheData
        return URLSession(configuration: c)
    }()
    /// 긴 대기(GET /api/decide/touch/wait, 서버가 최대 25초 붙잡음) 전용
    private let longSession: URLSession = {
        let c = URLSessionConfiguration.ephemeral
        c.timeoutIntervalForRequest = 35
        c.timeoutIntervalForResource = 40
        c.requestCachePolicy = .reloadIgnoringLocalCacheData
        return URLSession(configuration: c)
    }()
    private let decoder: JSONDecoder = {
        let d = JSONDecoder()
        // Go가 보내는 시각: 소수점 초가 붙기도 하고 안 붙기도 한다
        let withFrac = Date.ISO8601FormatStyle(includingFractionalSeconds: true)
        let plain = Date.ISO8601FormatStyle()
        d.dateDecodingStrategy = .custom { dec in
            let s = try dec.singleValueContainer().decode(String.self)
            if let t = (try? withFrac.parse(s)) ?? (try? plain.parse(s)) { return t }
            return Date(timeIntervalSince1970: 0)
        }
        return d
    }()

    private func readToken() -> String? {
        guard let raw = try? String(contentsOf: Railpunch.tokenFile, encoding: .utf8) else { return nil }
        let t = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        return t.isEmpty ? nil : t
    }

    private func send(_ path: String, method: String = "GET", body: Data? = nil, retry: Bool = true,
                      query: [URLQueryItem] = [], long: Bool = false) async throws -> Data {
        if token == nil { token = readToken() }
        guard let token else { throw APIError.noToken }
        var url = Railpunch.server.appendingPathComponent(path)
        if !query.isEmpty { url.append(queryItems: query) }
        var req = URLRequest(url: url)
        req.httpMethod = method
        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        if let body {
            req.httpBody = body
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        let data: Data, resp: URLResponse
        do { (data, resp) = try await (long ? longSession : session).data(for: req) } catch { throw APIError.unreachable }
        let code = (resp as? HTTPURLResponse)?.statusCode ?? 0
        if code == 401 {
            // 서버를 다시 켜면서 토큰이 바뀌었을 수 있다
            self.token = nil
            if retry { return try await send(path, method: method, body: body, retry: false, query: query, long: long) }
            throw APIError.unauthorized
        }
        guard (200..<300).contains(code) else {
            throw APIError.http(code, String(data: data, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? "")
        }
        return data
    }

    /// 이지 진행 카드(서버 easyCardView에서 알림에 쓰는 것만)
    struct EasyCard: Decodable { let ticket: String; let title: String; let state: String; let workers: Int? }
    /// 그 작업 세션이 속한 일(진행 카드). 카드 ticket이 곧 첫 작업 세션이고, 작업 세션이 둘 이상인 일은 일꾼 목록에서 찾는다. 없으면 nil
    func easyCard(of sessionID: String) async -> EasyCard? {
        struct Today: Decodable { let working: [EasyCard]?; let queued: [EasyCard]?; let done: [EasyCard]? }
        struct Workers: Decodable { struct W: Decodable { let id: String }; let workers: [W]? }
        guard let t = try? decoder.decode(Today.self, from: try await send("api/easy/today")) else { return nil }
        let cards = (t.working ?? []) + (t.queued ?? []) + (t.done ?? [])
        if let c = cards.first(where: { $0.ticket == sessionID }) { return c }
        for c in cards where (c.workers ?? 0) >= 2 {
            guard let w = try? decoder.decode(Workers.self, from: try await send("api/easy/cards/\(c.ticket)/workers")) else { continue }
            if (w.workers ?? []).contains(where: { $0.id == sessionID }) { return c }
        }
        return nil
    }

    func sessions() async throws -> [Session] {
        try decoder.decode([Session].self, from: try await send("api/sessions"))
    }

    /// choice: allow | always | deny | option(index와 함께). reqId는 지금 기다리는 요청 번호
    func answer(_ id: String, choice: String, index: Int = 0, reqId: String) async throws {
        let body = try JSONSerialization.data(withJSONObject: ["choice": choice, "index": index, "reqId": reqId])
        _ = try await send("api/sessions/\(id)/answer", method: "POST", body: body)
    }

    /// 라이선스·체험 상태(배포판). 서버 license.go licenseStatus에서 필요한 것만
    struct License: Decodable { let state: String; let daysLeft: Int?; let trialEnd: Int64?; let updatesUntil: Int64?; let kind: String? }
    /// 업데이트 기간 갱신 결제 주소(이 라이선스에 묶인 결제, 서버가 Mac 서명으로 안내 서버에서 받음 — 웹 LicensePrefs와 같은 길)
    func licenseRenewURL() async throws -> URL? {
        struct R: Decodable { let url: String? }
        let r = try decoder.decode(R.self, from: try await send("api/license/renew", method: "POST", body: Data("{}".utf8)))
        return r.url.flatMap(URL.init(string:))
    }
    func license() async throws -> License {
        try decoder.decode(License.self, from: try await send("api/license"))
    }

    /// 알림 설정(웹 설정 화면과 같은 값): 끈 종류(ask·done·ticket·health)
    func pushOff() async throws -> Set<String> {
        struct P: Decodable { let off: [String: Bool]? }
        let p = try decoder.decode(P.self, from: try await send("api/push/prefs"))
        return Set((p.off ?? [:]).filter(\.value).map(\.key))
    }

    func devices() async throws -> DeviceList {
        try decoder.decode(DeviceList.self, from: try await send("api/rtc/devices"))
    }

    /// GET /api/system에서 메뉴바가 쓰는 것: 감춘 기능 multiMac(true일 때만 여러 Mac 입구), 위키 열쇠 키체인 상태 wikiKey. 실패면 둘 다 없음
    func system() async -> SystemFlags {
        struct F: Decodable { let multiMac: Bool? }
        struct S: Decodable { let features: F?; let wikiKey: SystemFlags.WikiKey? }
        guard let d = try? await send("api/system"), let s = try? decoder.decode(S.self, from: d) else { return SystemFlags(multiMac: false, wikiKey: nil) }
        return SystemFlags(multiMac: s.features?.multiMac == true, wikiKey: s.wikiKey.flatMap { $0.state.isEmpty ? nil : $0 })
    }

    func approve(_ id: String) async throws {
        _ = try await send("api/rtc/devices/\(id)/approve", method: "POST", body: Data("{}".utf8))
    }

    func forget(_ id: String) async throws {
        _ = try await send("api/rtc/devices/\(id)", method: "DELETE")
    }

    /// 킬 스위치: false면 휴대폰 연결을 모두 끊고 원격 요청을 거절한다
    func setRemote(_ on: Bool) async throws {
        let body = try JSONSerialization.data(withJSONObject: ["on": on])
        _ = try await send("api/remote", method: "POST", body: body)
    }
}

// MARK: 위키 열쇠 받기(1.2.0, WikiKey.swift) — 일꾼 쪽 API. 감춤 스위치가 꺼지면 StatusBar가 부르지 않는다
extension APIClient {
    /// GET /api/peer/wiki. 경로가 없거나(404, 옛 서버·감춤) 실패면 nil
    func peerWiki() async -> PeerWiki? {
        if let m = WikiKeyMock.shared { return m.get() }
        guard let d = try? await send("api/peer/wiki") else { return nil }
        return try? JSONDecoder().decode(PeerWiki.self, from: d)
    }
    /// [받기] → 두 화면에 띄울 번호
    func wikiKeyAccept() async throws -> String {
        if let m = WikiKeyMock.shared { return m.accept() }
        struct R: Decodable { let fp: String }
        return try JSONDecoder().decode(R.self, from: try await send("api/peer/wiki/key/accept", method: "POST", body: Data("{}".utf8))).fp
    }
    func wikiKeyDecline() async throws {
        if let m = WikiKeyMock.shared { m.decline(); return }
        _ = try await send("api/peer/wiki/key/decline", method: "POST", body: Data("{}".utf8))
    }
}

/// GET /api/system 가운데 메뉴바가 보는 칸
struct SystemFlags {
    /// 위키 열쇠 키체인 문제(server/keychain.go wikiKeyState): state denied | waiting | error, msg는 사람에게 보일 한 줄
    struct WikiKey: Decodable, Equatable { let state: String; let msg: String }
    let multiMac: Bool
    let wikiKey: WikiKey?
}

// MARK: 중대 결정 관문(1.3.0 ⑦, 서버 decide.go) — Mac 「Touch ID로 허용」(Decide.swift). 서명 없는 허용 경로는 없다
struct DecideItem: Decodable, Equatable, Identifiable {
    struct Rule: Decodable, Equatable { let id: String; let text: String }
    let id: String
    let sess: String
    let ticket: String?
    let text: String
    let rules: [Rule]?
    let nonce: String
    let hash: String
    let reason: String?     // 서버가 만든 Touch ID 사유 글용 한 줄(160자, 잘렸으면 「(전체는 화면에서)」). 없으면 text
    let tooLong: Bool?      // 명령이 8192바이트를 넘어 허용할 수 없음 — Touch ID 허용을 띄우지 않고 거부만
    let touch: Int64?       // Mac 화면 [Touch ID로 허용]이 남긴 창 요청 번호(열려 있을 때만). 이 번호를 처음 보면 Touch ID 창을 띄운다
}

/// GET /api/decide/touch/wait 한 항목: Touch ID 창을 띄워 달라는 결정과 요청 번호
struct DecideTouchItem: Decodable, Equatable { let id: String; let seq: Int64 }

/// 휴대폰 입력 본인 확인 끄기 신청(⑦ phonegate.go). nonce는 Mac 키가 효력 있을 때만 온다
struct PGOffItem: Decodable, Equatable, Identifiable {
    let project: String
    let name: String?
    let nonce: String?
    let hash: String
    let until: Date?
    var id: String { project }
    var ref: String { "pg:" + project }
}

struct DecideKeyState: Decodable, Equatable {
    struct Pending: Decodable, Equatable { let fp: String; let until: Date?; let phoneOnly: Bool? }
    let state: String          // none | active
    let fp: String?
    let broken: Bool?
    let pending: Pending?
}

extension APIClient {
    /// GET /api/decide/pending. 404(옛 서버·⑦ 없음)면 nil
    func decidePending() async throws -> [DecideItem]? {
        do { return try decoder.decode([DecideItem].self, from: try await send("api/decide/pending")) }
        catch APIError.http(404, _) { return nil }
    }
    func decideKey() async throws -> DecideKeyState? {
        do { return try decoder.decode(DecideKeyState.self, from: try await send("api/decide/mackey")) }
        catch APIError.http(404, _) { return nil }
    }
    /// 공개 키 등록 「신청」(효력은 휴대폰 관문 통과 또는 10분 뒤 — 서버가 정함)
    func decideKeyRequest(pub: String) async throws {
        _ = try await send("api/decide/mackey", method: "POST", body: try JSONSerialization.data(withJSONObject: ["pub": pub]))
    }
    func decideKeyCancel() async throws {
        _ = try await send("api/decide/mackey/cancel", method: "POST", body: Data("{}".utf8))
    }
    func decideAllow(_ id: String, nonce: String, sig: String) async throws {
        _ = try await send("api/decide/\(id)/mac", method: "POST", body: try JSONSerialization.data(withJSONObject: ["nonce": nonce, "sig": sig]))
    }
    /// GET /api/decide/pgoff: Mac 화면에서 신청한 「휴대폰 입력 본인 확인 끄기」. 404(그 경로 없는 서버)면 nil
    func decidePGOff() async throws -> [PGOffItem]? {
        do { return try decoder.decode([PGOffItem].self, from: try await send("api/decide/pgoff")) }
        catch APIError.http(404, _) { return nil }
    }
    /// Touch ID 서명으로 바로 끄기(서명 메시지 id = "pg:" + 프로젝트)
    func phonegateOff(_ project: String, nonce: String, sig: String) async throws {
        let p = project.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed.subtracting(CharacterSet(charactersIn: "/"))) ?? project
        _ = try await send("api/projects/\(p)/phonegate", method: "POST",
                           body: try JSONSerialization.data(withJSONObject: ["on": false, "nonce": nonce, "sig": sig]))
    }
    func decideDeny(_ id: String) async throws {
        _ = try await send("api/decide/\(id)/deny", method: "POST", body: Data("{}".utf8))
    }
    /// Mac 화면이 남긴 Touch ID 창 요청을 기다린다(서버가 요청이 오면 바로, 없으면 25초 뒤 빈 목록). 404면 nil(그 경로 없는 서버)
    func decideTouchWait(after: Int64) async throws -> [DecideTouchItem]? {
        struct Out: Decodable { let items: [DecideTouchItem] }
        do { return try decoder.decode(Out.self, from: try await send("api/decide/touch/wait", query: [URLQueryItem(name: "after", value: String(after))], long: true)).items }
        catch APIError.http(404, _) { return nil }
    }
    /// Touch ID 창을 취소했거나(cancel) 서명하지 못함(fail): Mac 화면이 다시 누를 수 있게. 허용은 이 길로 알리지 않는다(서명이 결정을 끝냄)
    func decideTouchEnd(_ id: String, seq: Int64, why: String) async throws {
        _ = try await send("api/decide/\(id)/touch/end", method: "POST", body: try JSONSerialization.data(withJSONObject: ["seq": seq, "why": why]))
    }
}

import Foundation

/// Mac 화면 [Touch ID로 허용] 요청 중 이 메뉴바가 이미 처리한 것(서버 decide_touch.go, 12/11).
/// 번호 하나(가장 큰 seq)만 들고 비교하면 서버를 다시 켜 번호가 앞보다 작아졌을 때 새 요청을 「이미 본 것」으로 여겨
/// 카드가 90초 「Touch ID를 대 주세요」에 멈췄다. 그래서 처리 여부는 결정 id와 번호의 짝으로 가리고,
/// 긴 대기에 보내는 after는 마지막으로 새로 받은 번호를 따라간다(작아져도 따라 내려감).
/// 서버도 번호를 시각(µs) 바닥으로 매겨 재시작 뒤에도 보통은 앞 번호보다 크다(시계가 뒤로 간 경우까지 여기서 받는다).
public struct TouchSeen: Sendable {
    /// GET /api/decide/touch/wait?after= 에 보낼 번호
    public private(set) var after: Int64 = 0
    private var done: [String] = []
    private let keep: Int

    public init(keep: Int = 64) { self.keep = keep }

    /// 처음 보는 요청이면 기록하고 true(Touch ID 창을 띄울 차례). 한 번에 여럿이면 seq가 작은 것부터 넣는다.
    public mutating func take(id: String, seq: Int64) -> Bool {
        let key = "\(id)#\(seq)"
        guard !done.contains(key) else { return false }
        done.append(key)
        if done.count > keep { done.removeFirst(done.count - keep) }
        after = seq
        return true
    }
}

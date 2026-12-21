import XCTest
@testable import SECore

final class TouchSeenTests: XCTestCase {
    func testSameRequestOnce() {
        var s = TouchSeen()
        XCTAssertTrue(s.take(id: "d1", seq: 1_765_000_000_000_001))
        XCTAssertFalse(s.take(id: "d1", seq: 1_765_000_000_000_001), "긴 대기와 2초 pending이 같은 요청을 실어도 창은 한 번")
        XCTAssertEqual(s.after, 1_765_000_000_000_001)
        XCTAssertTrue(s.take(id: "d1", seq: 1_765_000_000_000_002), "같은 결정을 다시 누른 새 요청")
    }

    // 서버 재시작 뒤 첫 요청을 받는다: 번호가 앞 서버보다 작아도(옛 서버 0부터·시계가 뒤로 감) 새 짝이면 받고, after도 따라 내려간다
    func testFirstRequestAfterServerRestart() {
        var s = TouchSeen()
        XCTAssertTrue(s.take(id: "old", seq: 5))
        XCTAssertTrue(s.take(id: "new", seq: 1))
        XCTAssertEqual(s.after, 1, "after가 5에 남으면 서버 긴 대기가 새 요청을 걸러 냄")
        XCTAssertTrue(s.take(id: "old", seq: 1), "다른 결정의 같은 번호도 새 요청")
    }

    func testKeepsRecentOnly() {
        var s = TouchSeen(keep: 2)
        _ = s.take(id: "a", seq: 1); _ = s.take(id: "b", seq: 2); _ = s.take(id: "c", seq: 3)
        XCTAssertFalse(s.take(id: "c", seq: 3))
        XCTAssertTrue(s.take(id: "a", seq: 1), "오래된 기록은 잊음(목록 크기 제한)")
    }
}

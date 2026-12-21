import Foundation
import ObjectiveC
import XCTest
@testable import LidCore

/// 뚜껑 도우미 약속·판단 시험(설계 9절 단위 시험 + 검토 ②)
final class LidCoreTests: XCTestCase {
    /// XPC 규약: 메서드 셋뿐, 받는 값은 Bool 하나(setOn)와 응답 블록뿐
    func testProtocolSurface() {
        var n: UInt32 = 0
        guard let list = protocol_copyMethodDescriptionList(LidHelperXPC.self, true, true, &n) else { return XCTFail("메서드 목록 없음") }
        defer { free(list) }
        let names = (0..<Int(n)).compactMap { list[$0].name.map(NSStringFromSelector) }.sorted()
        XCTAssertEqual(names, ["renewWithReply:", "setOn:reply:", "statusWithReply:"])
        for i in 0..<Int(n) {
            let sig = String(cString: list[i].types!)
            // 인자에 객체(@, 글·경로 등)가 없다: 응답 블록(@?)만 객체다
            let objs = sig.components(separatedBy: "@").count - 1
            let blocks = sig.components(separatedBy: "@?").count - 1
            XCTAssertEqual(objs, blocks + 1, "\(sig): self·응답 블록 말고 객체 인자가 있음")
        }
    }

    func testFixedCommand() {
        XCTAssertEqual(Lid.pmset, "/usr/bin/pmset")
        XCTAssertEqual(Lid.args(true), ["-a", "disablesleep", "1"])
        XCTAssertEqual(Lid.args(false), ["-a", "disablesleep", "0"])
    }

    /// Developer ID 표식 두 줄 + 팀 OU + identifier, 양쪽 같은 꼴
    func testRequirements() {
        for (r, id) in [(Lid.appRequirement, "ch.railpun.app.mac"), (Lid.helperRequirement, "ch.railpun.app.lid")] {
            XCTAssertTrue(r.hasPrefix("anchor apple generic and identifier \"\(id)\""), r)
            XCTAssertTrue(r.contains("certificate 1[field.1.2.840.113635.100.6.2.6] exists"), r)
            XCTAssertTrue(r.contains("certificate leaf[field.1.2.840.113635.100.6.1.13] exists"), r)
            XCTAssertTrue(r.hasSuffix("certificate leaf[subject.OU] = \"7JA7W72477\""), r)
        }
        // 문법 확인: Security가 받아들이는 요구 사항인지
        for r in [Lid.appRequirement, Lid.helperRequirement] {
            var req: SecRequirement?
            XCTAssertEqual(SecRequirementCreateWithString(r as CFString, [], &req), errSecSuccess, r)
        }
    }

    /// release-mac.sh의 lidreq(서명 뒤 확인)가 Swift 요구 사항과 같은 글인지(둘이 어긋나면 서명 확인이 엉뚱한 것을 본다)
    func testReleaseScriptRequirementMatches() throws {
        let script = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .appendingPathComponent("../../../scripts/lid-requirement.sh").standardized
        let text = try String(contentsOf: script, encoding: .utf8)
        guard let line = text.split(separator: "\n").first(where: { $0.contains("lidreq() {") }),
              let a = line.range(of: "echo \""), let b = line.range(of: "\"; }", options: .backwards) else { return XCTFail("lidreq 줄 없음") }
        let tmpl = String(line[a.upperBound..<b.lowerBound]).replacingOccurrences(of: "\\\"", with: "\"")
        XCTAssertEqual(tmpl.replacingOccurrences(of: "$1", with: Lid.appId), Lid.appRequirement)
        XCTAssertEqual(tmpl.replacingOccurrences(of: "$1", with: Lid.machName), Lid.helperRequirement)
    }

    func testRefuse() {
        XCTAssertEqual(LidRule.refuse(Power(ac: false, percent: 90)), "battery")
        XCTAssertEqual(LidRule.refuse(Power(ac: true, percent: 19)), "low-battery")
        XCTAssertNil(LidRule.refuse(Power(ac: true, percent: 20)))
        XCTAssertNil(LidRule.refuse(Power(ac: true, percent: nil)))   // 데스크톱
    }

    func testCheck() {
        let now = Date(), ok = Power(ac: true, percent: 80)
        XCTAssertNil(LidRule.check(on: false, power: Power(ac: false, percent: 5), lastRenew: .distantPast, now: now))
        XCTAssertNil(LidRule.check(on: true, power: ok, lastRenew: now.addingTimeInterval(-89), now: now))
        XCTAssertEqual(LidRule.check(on: true, power: ok, lastRenew: now.addingTimeInterval(-91), now: now), "lease")
        XCTAssertEqual(LidRule.check(on: true, power: Power(ac: false, percent: 80), lastRenew: now, now: now), "battery")
        XCTAssertEqual(LidRule.check(on: true, power: Power(ac: true, percent: 10), lastRenew: now, now: now), "low-battery")
    }

    func testMayExit() {
        let now = Date()
        XCTAssertTrue(LidRule.mayExit(on: false, connections: 0, lastActive: now.addingTimeInterval(-60), now: now))
        XCTAssertFalse(LidRule.mayExit(on: true, connections: 0, lastActive: .distantPast, now: now))
        XCTAssertFalse(LidRule.mayExit(on: false, connections: 1, lastActive: .distantPast, now: now))
        XCTAssertFalse(LidRule.mayExit(on: false, connections: 0, lastActive: now.addingTimeInterval(-10), now: now))
    }

    func testWant() {
        var w = LidWant()
        let t0 = Date()
        XCTAssertFalse(w.want(switchOn: false, powerOK: true, working: 3, isOn: false, now: t0))
        XCTAssertFalse(w.want(switchOn: true, powerOK: false, working: 3, isOn: true, now: t0))
        XCTAssertFalse(w.want(switchOn: true, powerOK: true, working: 0, isOn: false, now: t0))   // 일 없으면 켜지 않음
        XCTAssertTrue(w.want(switchOn: true, powerOK: true, working: 1, isOn: false, now: t0))
        // 켜진 채 일이 끝나면 2분 동안은 그대로, 그 뒤 끔
        XCTAssertTrue(w.want(switchOn: true, powerOK: true, working: 0, isOn: true, now: t0))
        XCTAssertTrue(w.want(switchOn: true, powerOK: true, working: 0, isOn: true, now: t0.addingTimeInterval(119)))
        XCTAssertFalse(w.want(switchOn: true, powerOK: true, working: 0, isOn: true, now: t0.addingTimeInterval(120)))
        // 다시 일이 생기면 시계가 처음부터
        XCTAssertTrue(w.want(switchOn: true, powerOK: true, working: 2, isOn: false, now: t0.addingTimeInterval(130)))
        XCTAssertNil(w.idleSince)
    }

    func testSleepDisabledParse() {
        XCTAssertEqual(sleepDisabled(inPmsetOutput: "System-wide power settings:\n SleepDisabled\t\t1\nCurrently in use:\n"), true)
        XCTAssertEqual(sleepDisabled(inPmsetOutput: " SleepDisabled  0\n"), false)
        XCTAssertNil(sleepDisabled(inPmsetOutput: "Currently in use:\n sleep 1\n"))
    }
}

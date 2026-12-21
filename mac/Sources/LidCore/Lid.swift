import Foundation
import IOKit.ps

// MARK: - 뚜껑 닫아도 계속(1.2.0): 메뉴바 앱과 root 도우미(railpunch-lid)가 같이 쓰는 약속과 판단.
// 설계·보안 검토: 설계 문서(검토 반영 절이 앞선다)
//  - 도우미는 고정 명령 두 개(pmset disablesleep 1/0)만 돌린다. XPC로 받는 값은 Bool 하나뿐이다.
//  - 서로 코드 서명 요구 사항(Developer ID 표식 + 팀 OU)으로 확인한다. 같은 팀 개발 서명 빌드는 붙지 못한다.
//  - 판단(켜 둘지·끌지)은 아래 순수 함수로 두고 시험한다(Tests/LidCoreTests).

/// 도우미가 받는 것 전부. 경로·명령·숫자·글을 받는 메서드를 더하지 않는다(시험이 막는다).
@objc public protocol LidHelperXPC {
    /// 켜기·끄기. 돌려주는 것: 지금 켜짐, 까닭 코드(app-on·app-off·battery·low-battery·pmset-failed …)
    func setOn(_ on: Bool, reply: @escaping (Bool, String) -> Void)
    /// 켜진 동안 앱이 30초마다. 90초 동안 없으면 도우미가 끈다
    func renew(reply: @escaping (Bool) -> Void)
    /// 지금 켜짐과 마지막 까닭
    func status(reply: @escaping (Bool, String) -> Void)
}

public enum Lid {
    public static let machName = "ch.railpun.app.lid"          // 도우미 라벨·Mach 서비스·서명 identifier
    public static let plistName = "ch.railpun.app.lid.plist"    // Contents/Library/LaunchDaemons/
    public static let appId = "ch.railpun.app.mac"              // 배포판 메뉴바 앱
    public static let team = "7JA7W72477"
    public static let subsystem = "ch.railpun.app.lid"          // os_log. 기준 기록(파일은 쓰지 않는다, 검토 ①)

    public static let renewEvery: TimeInterval = 30
    public static let lease: TimeInterval = 90
    public static let idleOff: TimeInterval = 120               // 일하는 세션이 0인 채로 2분이면 끈다
    public static let minBattery = 20                           // 도우미 안 상수. 앱이 바꾸지 못한다
    public static let helperIdleExit: TimeInterval = 60         // 꺼짐·연결 없음 60초면 도우미가 나간다(다음 요청 때 launchd가 띄움)

    public static let pmset = "/usr/bin/pmset"
    /// 도우미가 돌리는 명령의 인자 전부(두 가지뿐)
    public static func args(_ on: Bool) -> [String] { ["-a", "disablesleep", on ? "1" : "0"] }

    /// Developer ID Application(중간 인증서 표식 6.2.6 + 잎 표식 6.1.13) + 팀 OU + identifier. 검토 ②
    public static func requirement(_ identifier: String) -> String {
        "anchor apple generic and identifier \"\(identifier)\""
            + " and certificate 1[field.1.2.840.113635.100.6.2.6] exists"
            + " and certificate leaf[field.1.2.840.113635.100.6.1.13] exists"
            + " and certificate leaf[subject.OU] = \"\(team)\""
    }
    /// 도우미가 부르는 쪽(앱)에 거는 것
    public static var appRequirement: String { requirement(appId) }
    /// 앱이 도우미에 거는 것
    public static var helperRequirement: String { requirement(machName) }
}

/// 지금 전원: 어댑터에서 받는지, 내장 배터리 %(없으면 nil — 데스크톱 Mac)
public struct Power: Equatable, Sendable {
    public var ac: Bool
    public var percent: Int?
    public init(ac: Bool, percent: Int?) { self.ac = ac; self.percent = percent }

    /// IOPS로 읽는다. 읽지 못하면 배터리로 본다(켜지 않는 쪽)
    public static func current() -> Power {
        guard let info = IOPSCopyPowerSourcesInfo()?.takeRetainedValue() else { return Power(ac: false, percent: nil) }
        let type = IOPSGetProvidingPowerSourceType(info)?.takeUnretainedValue() as String?
        var pct: Int?
        if let list = IOPSCopyPowerSourcesList(info)?.takeRetainedValue() as? [CFTypeRef] {
            for ps in list {
                guard let d = IOPSGetPowerSourceDescription(info, ps)?.takeUnretainedValue() as? [String: Any],
                      d[kIOPSTypeKey] as? String == kIOPSInternalBatteryType,
                      let cur = d[kIOPSCurrentCapacityKey] as? Int, let max = d[kIOPSMaxCapacityKey] as? Int, max > 0 else { continue }
                pct = cur * 100 / max
            }
        }
        return Power(ac: type == kIOPMACPowerKey, percent: pct)
    }
}

/// 도우미 쪽 판단(앱이 틀리거나 죽어도 지키는 2차 방어)
public enum LidRule {
    /// 켜면 안 되는 까닭(없으면 nil): 어댑터가 아니거나 배터리가 문턱 아래
    public static func refuse(_ p: Power) -> String? {
        if !p.ac { return "battery" }
        if let n = p.percent, n < Lid.minBattery { return "low-battery" }
        return nil
    }
    /// 켜진 동안 점검: 끌 까닭(없으면 nil)
    public static func check(on: Bool, power: Power, lastRenew: Date, now: Date) -> String? {
        guard on else { return nil }
        if let r = refuse(power) { return r }
        if now.timeIntervalSince(lastRenew) > Lid.lease { return "lease" }
        return nil
    }
    /// 할 일이 없어 나가도 되는지(꺼짐·연결 없음·60초)
    public static func mayExit(on: Bool, connections: Int, lastActive: Date, now: Date) -> Bool {
        !on && connections == 0 && now.timeIntervalSince(lastActive) >= Lid.helperIdleExit
    }
}

/// 앱 쪽 판단: 스위치·전원·일하는 세션 → 켜 둘지. 셋이 다 맞을 때만, 일이 끝나면 2분 뒤 끈다
public struct LidWant: Sendable {
    public private(set) var idleSince: Date?
    public init() {}
    public mutating func want(switchOn: Bool, powerOK: Bool, working: Int, isOn: Bool, now: Date) -> Bool {
        guard switchOn, powerOK else { idleSince = nil; return false }
        if working > 0 { idleSince = nil; return true }
        guard isOn else { idleSince = nil; return false }   // 꺼진 채 일도 없으면 켜지 않는다
        let since = idleSince ?? now
        idleSince = since
        return now.timeIntervalSince(since) < Lid.idleOff
    }
}

/// `pmset -g` 출력에서 SleepDisabled 값(없으면 nil). 앱이 시작할 때 남은 1을 찾는 데 쓴다
public func sleepDisabled(inPmsetOutput s: String) -> Bool? {
    for line in s.split(separator: "\n") {
        let parts = line.split(whereSeparator: { $0 == " " || $0 == "\t" })
        if parts.first == "SleepDisabled", parts.count >= 2 { return parts[1] == "1" }
    }
    return nil
}

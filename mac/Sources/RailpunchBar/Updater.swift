import AppKit
import os
import Sparkle

// MARK: - 배포판 자동 업데이트(M9, 설계 문서)
// appcast: Info.plist SUFeedURL(dl.railpun.ch/appcast.xml, R2), 서명 확인: SUPublicEDKey(공개 키만). 개발판은 켜지 않는다.
@MainActor
final class Updater: NSObject, SPUUpdaterDelegate {
    static let shared = Updater()
    nonisolated static let log = Logger(subsystem: "ch.railpun.bar", category: "update")

    private var controller: SPUStandardUpdaterController?
    /// 라이선스(서버 /api/license): 업데이트 기간 끝(밀리초)·종류. 체험·모름이면 거르지 않는다
    private var updatesUntil: Int64?
    private var kind: String?
    /// 업데이트 기간이 지나 내놓지 않은 새 판이 있었는지(메뉴 「업데이트 기간 갱신」)
    private(set) var renewNeeded = false
    var onChange: (() -> Void)?

    var enabled: Bool { controller != nil }

    func start() {
        guard Railpunch.release, controller == nil,
              Bundle.main.object(forInfoDictionaryKey: "SUFeedURL") != nil,
              Bundle.main.object(forInfoDictionaryKey: "SUPublicEDKey") != nil else { return }
        controller = SPUStandardUpdaterController(startingUpdater: true, updaterDelegate: self, userDriverDelegate: nil)
    }

    /// 메뉴 「업데이트 확인…」
    func checkNow() { controller?.checkForUpdates(nil) }

    /// StatusBar가 라이선스를 읽을 때마다 알려 준다
    func note(_ l: APIClient.License) {
        if l.state == "trial" || l.state == "dev" { updatesUntil = nil } else { updatesUntil = l.updatesUntil.flatMap { $0 > 0 ? $0 : nil } }
        kind = l.kind
    }

    // MARK: SPUUpdaterDelegate

    nonisolated func allowedChannels(for updater: SPUUpdater) -> Set<String> {
        MainActor.assumeIsolated { kind == "beta" ? ["beta"] : [] }
    }

    /// 업데이트 기간(updatesUntil)보다 늦게 만든 판(pubDate)은 내놓지 않는다 — 서버가 그런 판을 막아 설치하자마자 새 세션이 멈추기 때문.
    /// 거를 것이 없으면 nil(Sparkle 기본 고르기)
    nonisolated func bestValidUpdate(in appcast: SUAppcast, for updater: SPUUpdater) -> SUAppcastItem? {
        MainActor.assumeIsolated {
            guard let until = updatesUntil else { setRenew(false); return nil }
            let limit = Date(timeIntervalSince1970: TimeInterval(until) / 1000)
            let channels = kind == "beta" ? Set(["beta"]) : Set<String>()
            let usable = appcast.items.filter { i in
                (i.channel == nil || channels.contains(i.channel!)) && i.minimumOperatingSystemVersionIsOK && i.maximumOperatingSystemVersionIsOK
            }
            let ok = usable.filter { ($0.date ?? .distantFuture) <= limit }
            let cmp = SUStandardVersionComparator.default
            let best = ok.max { cmp.compareVersion($0.versionString, toVersion: $1.versionString) == .orderedAscending }
            let newest = usable.max { cmp.compareVersion($0.versionString, toVersion: $1.versionString) == .orderedAscending }
            let current = Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? "0"
            // 기간 안 판보다 새 판이 있고, 그것이 지금 판보다 새로우면 「갱신」 안내
            let blocked = newest.map { n in cmp.compareVersion(n.versionString, toVersion: best?.versionString ?? current) == .orderedDescending
                                          && cmp.compareVersion(n.versionString, toVersion: current) == .orderedDescending } ?? false
            setRenew(blocked)
            if blocked { Self.log.notice("업데이트 기간이 지나 새 판 \(newest?.versionString ?? "?", privacy: .public)을 내놓지 않음") }
            return best ?? SUAppcastItem.empty()
        }
    }

    private func setRenew(_ v: Bool) {
        guard v != renewNeeded else { return }
        renewNeeded = v
        onChange?()
    }
}

/// 업데이트 뒤 서버 도우미: Sparkle은 앱을 같은 자리에서 바꿔 끼우지만, 돌던 도우미는 옛 실행 파일로 계속 돈다.
/// 앱이 켜질 때 빌드 번호가 지난번과 다르면 도우미를 다시 켠다(launchctl kickstart -k). 처음 실행이면 기록만
enum HelperRestart {
    private static let key = "helperBuild"
    static func afterUpdate() {
        guard Railpunch.release, let build = Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String else { return }
        let d = UserDefaults.standard
        defer { d.set(build, forKey: key) }
        guard let last = d.string(forKey: key), last != build else { return }
        let (code, _) = Launchctl.run(["kickstart", "-k", "\(Service.domain)/\(ServerHelper.label)"])
        Updater.log.notice("빌드 \(last, privacy: .public) → \(build, privacy: .public): 서버 도우미 다시 켬(kickstart \(code))")
    }
}

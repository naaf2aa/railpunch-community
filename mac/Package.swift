// swift-tools-version:5.9
import PackageDescription

let package = Package(
    name: "RailpunchBar",
    platforms: [.macOS(.v14)],
    dependencies: [
        // 배포판 자동 업데이트(M9). 개발판도 링크는 하지만 업데이터를 켜지 않는다
        .package(url: "https://github.com/sparkle-project/Sparkle", exact: "2.10.1"),
    ],
    targets: [
        .executableTarget(
            name: "RailpunchBar",
            dependencies: [.product(name: "Sparkle", package: "Sparkle"), "LidCore", "SECore"],  // SECore: 중대 결정 Touch ID 서명 메시지(1.3.0 ⑦)
            path: "Sources/RailpunchBar",
            // 묶음 안 Contents/Frameworks/Sparkle.framework를 찾게(build.sh·release-mac.sh가 복사)
            linkerSettings: [.unsafeFlags(["-Xlinker", "-rpath", "-Xlinker", "@executable_path/../Frameworks"])]
        ),
        // 뚜껑 닫아도 계속(1.2.0): 앱과 root 도우미가 같이 쓰는 약속·판단(설계 문서)
        .target(name: "LidCore", path: "Sources/LidCore"),
        // root 도우미: 배포판 Contents/Library/HelperTools/railpunch-lid(release-mac.sh가 넣고 서명)
        .executableTarget(name: "RailpunchLid", dependencies: ["LidCore"], path: "Sources/RailpunchLid"),
        .testTarget(name: "LidCoreTests", dependencies: ["LidCore"], path: "Tests/LidCoreTests"),
        // Secure Enclave SSH 키 도우미(1.3.0 ⑧): 배포판 Contents/Helpers/railpunch-se, hold-ssh가 서명 한 번마다 띄운다
        // (설계 문서). 앱 코드와 따로, Sparkle 링크 없음
        .target(name: "SECore", path: "Sources/SECore"),
        .executableTarget(name: "RailpunchSE", dependencies: ["SECore"], path: "Sources/RailpunchSE"),
        .testTarget(name: "SECoreTests", dependencies: ["SECore"], path: "Tests/SECoreTests"),
    ]
)

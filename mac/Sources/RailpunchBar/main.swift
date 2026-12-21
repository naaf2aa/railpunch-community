import AppKit
import ServiceManagement

// MARK: - 앱 진입점: 메뉴바에 승차권 하나 + 전용 창(WebWindow, M2). 창을 닫으면 메뉴바만 남는다.

// 배포판 정리(시험·스크립트용): `Railpunch -unregister` → 서버 도우미와 로그인 자동 실행 등록을 풀고 끝낸다(창·메뉴바 없이).
// SMAppService 등록은 등록한 앱만 풀 수 있어서 둔다.
// 개발판에서는 아무것도 풀지 않는다(사용자 개발판의 로그인 자동 실행을 끄지 않게).
if CommandLine.arguments.contains("-unregister") {
    var code: Int32 = 0
    if Railpunch.release {
        MainActor.assumeIsolated { do { try LidControl.shared.remove() } catch { code = 1 } }   // 뚜껑 도우미: 끄기 → 확인 → 풀기
        do { try ServerHelper.remove() } catch { code = 1 }
        if SMAppService.mainApp.status == .enabled { do { try SMAppService.mainApp.unregister() } catch { code = 1 } }
    }
    print(!Railpunch.release ? "개발판이라 풀 것이 없습니다" : code == 0 ? "등록 해제 끝" : "일부 해제 실패")
    exit(code)
}

// 개발용 부르기 창 시험(-summontest <png> <정적 서버 주소> [-dark]): 메뉴바 칸·알림·단축키 없이 패널만(Summon.swift SummonTest)
if let t = MainActor.assumeIsolated({ SummonTest.args }) {
    MainActor.assumeIsolated {
        let app = NSApplication.shared
        SummonTest.run(out: t.out, base: t.base, dark: CommandLine.arguments.contains("-dark"))
        app.run()
    }
}

MainActor.assumeIsolated {
    let app = NSApplication.shared
    let delegate = AppDelegate()
    app.delegate = delegate
    // 보통 앱(.regular)으로 시작한다(LSUIElement 없음). 메뉴바만 둘 때(로그인 자동 실행·창 닫음)만 .accessory로 바꾼다.
    // 메뉴바 전용(.accessory)으로 시작해 창을 띄우며 .regular로 바꾸면 첫 키 입력이 사라지고 한글 조합이 깨졌다(M2b, 12/5)
    withExtendedLifetime(delegate) { app.run() }
}

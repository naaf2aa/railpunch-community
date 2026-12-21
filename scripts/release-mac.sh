#!/bin/zsh
# Build a local universal app with ad hoc signatures.
set -euo pipefail
unset RP_SIGN_ID RP_NOTARY_PROFILE
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
# DMG·Sparkle 표시·웹·노트는 전체 릴리스 번호를 쓰고, 앱 번들에는 앞 세 숫자만 넣는다.
VERSION="${1-1.5.3}"
source "$ROOT/scripts/mac-version.zsh"
BUNDLE_VERSION=$(mac_bundle_version "$VERSION")
BUILD=$(date +%y%m%d%H%M)
OUT="$ROOT/build/release"
APP="$OUT/Railpunch.app"
echo "Railpunch $VERSION ($BUILD)"

# 1) 서버: 두 아키텍처로 만들어 하나로 합친다
mkdir -p "$OUT/tmp"
#    buildDate: 만든 날(UTC). 서버 license.go가 업데이트 기간(updatesUntil)보다 늦게 만든 판을 막는 데 쓴다(server/README.md)
LDFLAGS="-X main.buildDate=$(date -u +%F)"
#    cgo 필수(위키 열쇠 키체인 Security 프레임워크, server/keychain_darwin.go). 교차 빌드도 켜고 clang에 아키텍처를 준다.
#    cgo가 꺼지면 server/keychain_nocgo.go에서 빌드가 멈춘다(옛 길로 조용히 떨어지지 않게).
( cd "$ROOT/server"
  CGO_ENABLED=1 CC="clang -arch arm64" GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "$LDFLAGS" -o "$OUT/tmp/server-arm64" .
  CGO_ENABLED=1 CC="clang -arch x86_64" GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS" -o "$OUT/tmp/server-amd64" . )
lipo -create -output "$OUT/tmp/railpunch-server" "$OUT/tmp/server-arm64" "$OUT/tmp/server-amd64"

# 2) 웹 화면
( cd "$ROOT/web" && RAILPUNCH_VERSION="$VERSION" npm run build >/dev/null )   # 웹이 앱 판을 화면에 묶는다(업데이트 노트 카드 판 칩·「마지막으로 본 판」, 1.1.4)

# 3) 메뉴바 앱(두 아키텍처)
( cd "$ROOT/mac" && swift build -c release --arch arm64 --arch x86_64 >/dev/null )
BINDIR="$(cd "$ROOT/mac" && swift build -c release --arch arm64 --arch x86_64 --show-bin-path)"   # SwiftPM 판마다 위치가 달라 물어본다
BAR="$BINDIR/RailpunchBar"
SPARKLE_PUBKEY=""
SPARKLE_FEED=""
# 4) 묶기
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Helpers" "$APP/Contents/Resources" "$APP/Contents/Library/LaunchAgents" "$APP/Contents/Library/LaunchDaemons" "$APP/Contents/Library/HelperTools" "$APP/Contents/Frameworks"
ditto "$BINDIR/Sparkle.framework" "$APP/Contents/Frameworks/Sparkle.framework"
rm -rf "$APP/Contents/Frameworks/Sparkle.framework/Versions/B/XPCServices" "$APP/Contents/Frameworks/Sparkle.framework/XPCServices"
cp "$BAR" "$APP/Contents/MacOS/Railpunch"
cp "$OUT/tmp/railpunch-server" "$APP/Contents/Helpers/railpunch-server"
cp -R "$ROOT/web/dist" "$APP/Contents/Resources/web"
cp "$ROOT/mac/Resources/AppIcon.icns" "$ROOT"/mac/Resources/menubar-{idle,idle@2x,working,working@2x,idle-lid,idle-lid@2x,working-lid,working-lid@2x}.png "$APP/Contents/Resources/"   # 이름으로만: menubar-dev-*·AppIcon-dev는 개발판 build.sh 것(12/10)
cp "$ROOT"/brand/sounds/punch-*.wav "$APP/Contents/Resources/"   # 알림 효과음(M6)
xcrun xcstringstool compile "$ROOT/mac/Resources/Localizable.xcstrings" --output-directory "$APP/Contents/Resources"   # 메뉴바·창 글 7개 언어(<언어>.lproj, mac/build.sh와 같음)
cp "$ROOT/mac/launchd/ch.railpun.app.server.plist" "$APP/Contents/Library/LaunchAgents/"
cp "$BINDIR/RailpunchLid" "$APP/Contents/Library/HelperTools/railpunch-lid"   # 뚜껑 root 도우미(1.2.0)
cp "$BINDIR/RailpunchSE" "$APP/Contents/Helpers/railpunch-se"   # Secure Enclave SSH 키 도우미(1.3.0 ⑧, 서버 옆에서 찾음)
cp "$ROOT/mac/launchd/ch.railpun.app.lid.plist" "$APP/Contents/Library/LaunchDaemons/"
cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>Railpunch</string>
  <key>CFBundleDisplayName</key><string>Railpunch</string>
  <key>CFBundleIdentifier</key><string>ch.railpun.app.mac</string>
  <key>CFBundleExecutable</key><string>Railpunch</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleDevelopmentRegion</key><string>ko</string>
  <key>CFBundleLocalizations</key><array><string>ko</string><string>en</string><string>ja</string><string>zh-Hans</string><string>zh-Hant</string><string>es</string><string>fr</string></array>
  <key>CFBundleShortVersionString</key><string>$BUNDLE_VERSION</string>
  <key>CFBundleVersion</key><string>$BUILD</string>
  <key>LSMinimumSystemVersion</key><string>14.0</string>
  <key>LSApplicationCategoryType</key><string>public.app-category.developer-tools</string>
  <key>NSHighResolutionCapable</key><true/>
  <key>NSAppTransportSecurity</key><dict><key>NSAllowsLocalNetworking</key><true/></dict>
  <key>RailpunchEdition</key><string>release</string>
$( [[ -n "$SPARKLE_PUBKEY" ]] && printf '  <key>SUFeedURL</key><string>%s</string>\n  <key>SUPublicEDKey</key><string>%s</string>\n' "$SPARKLE_FEED" "$SPARKLE_PUBKEY" )
</dict>
</plist>
PLIST
plutil -lint "$APP/Contents/Info.plist" >/dev/null
rm -rf "$OUT/tmp"

# 5) 서명: 안쪽(Helpers)부터, 앱은 마지막
#   entitlements는 두지 않는다: 서버(Go)·메뉴바 앱은 JIT·서명 안 된 라이브러리·Apple Events를 쓰지 않고(WKWebView의 JIT는 WebKit 자기 프로세스),
#   샌드박스도 아니다(세션이 사용자 파일을 다뤄야 함). 나중에 필요해지면 mac/Railpunch.entitlements를 만들어 --entitlements로 준다.
if [[ -n "${RP_SIGN_ID:-}" ]]; then
  SIGN=(codesign --force --options runtime --timestamp --sign "$RP_SIGN_ID")
else
  echo "서명: ad hoc(Developer ID 없음 — 이 Mac에서 시험용)"
  SIGN=(codesign --force --sign -)
fi
SP="$APP/Contents/Frameworks/Sparkle.framework/Versions/B"
"${SIGN[@]}" "$SP/Autoupdate"
"${SIGN[@]}" "$SP/Updater.app"
"${SIGN[@]}" "$APP/Contents/Frameworks/Sparkle.framework"
"${SIGN[@]}" "$APP/Contents/Helpers/railpunch-server"
"${SIGN[@]}" --identifier ch.railpun.app.lid "$APP/Contents/Library/HelperTools/railpunch-lid"   # 앱이 이 identifier로 도우미를 확인한다
"${SIGN[@]}" --identifier ch.railpun.app.se "$APP/Contents/Helpers/railpunch-se"   # 서버(ssh_se.go seHelperReq)가 이 identifier·팀으로 확인한다
"${SIGN[@]}" "$APP"
codesign --verify --deep --strict "$APP"
# 뚜껑 도우미 보안: 앱·도우미에 라이브러리 주입 길을 여는 entitlements가 없어야 한다. 있으면 멈춘다
for f in "$APP" "$APP/Contents/Library/HelperTools/railpunch-lid" "$APP/Contents/Helpers/railpunch-server" "$APP/Contents/Helpers/railpunch-se"; do
  if codesign -d --entitlements - --xml "$f" 2>/dev/null | grep -qE 'disable-library-validation|allow-dyld-environment-variables|get-task-allow'; then
    echo "$f 에 금지된 entitlements가 있습니다(멈춤)"; exit 1
  fi
done
echo "$APP"

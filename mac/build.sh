#!/bin/zsh
# 릴리스 빌드 → build/RailpunchBar.app 만들기
set -euo pipefail
cd "$(dirname "$0")"

# 판 번호(검토 권고, 12/12): 개발판이 「1.0 (1)」로 보이던 것을 저장소 판으로. 배포판(scripts/release-mac.sh)은 판을 인자로 받아 따로 쓴다.
#  - VERSION: RAILPUNCH_VERSION(release-mac.sh·웹 빌드와 같은 이름) → 없으면 notes/<판>.ko.md 중 가장 높은 판(웹 vite.config·notes.ts와 같은 규칙) → 없으면 0.0.0
#  - BUILD: release-mac.sh와 같은 꼴(yyMMddHHmm, 숫자만)
#  - RailpunchCommit: 이 빌드의 짧은 커밋, mac/·brand/에 커밋 안 한 고침이 있으면 -dirty(이 Mac 안 개발판에서만 쓰는 키)
source ../scripts/mac-version.zsh
VERSION="${RAILPUNCH_VERSION:-$(latest_note_version ../notes)}"
BUNDLE_VERSION=$(mac_bundle_version "$VERSION")
BUILD=$(date +%y%m%d%H%M)
COMMIT=$(git -C .. rev-parse --short HEAD 2>/dev/null || echo unknown)
[[ -n "$(git -C .. status --porcelain -- mac brand 2>/dev/null)" ]] && COMMIT="$COMMIT-dirty"

swift build -c release
APP=build/RailpunchBar.app
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
cp .build/release/RailpunchBar "$APP/Contents/MacOS/"
# 개발판 아이콘(12/10, 검토): brand/build.mjs가 뽑은 *-dev 파일을 배포판 이름 자리에 넣는다(앱 코드는 같은 이름만 찾는다).
# 배포판(scripts/release-mac.sh)은 dev 파일을 이름으로 빼고 옮기지 않는다.
cp Resources/AppIcon-dev.icns "$APP/Contents/Resources/AppIcon.icns"
for k in idle idle@2x working working@2x; do cp "Resources/menubar-dev-$k.png" "$APP/Contents/Resources/menubar-$k.png"; done
cp ../brand/sounds/punch-*.wav "$APP/Contents/Resources/"   # 알림 효과음(M6, brand/에서 다시 뽑음)
# 메뉴바·창 글 7개 언어(String(localized:), 원문 키 한국어). 묶음은 Bundle.main(<언어>.lproj) — SwiftPM 리소스 묶음은 .app 맨 위에 놓여 서명이 깨져 쓰지 않는다
xcrun xcstringstool compile Resources/Localizable.xcstrings --output-directory "$APP/Contents/Resources"
mkdir -p "$APP/Contents/Frameworks" && rm -rf "$APP/Contents/Frameworks/Sparkle.framework"
ditto "$(swift build -c release --show-bin-path)/Sparkle.framework" "$APP/Contents/Frameworks/Sparkle.framework"   # 링크만(개발판은 업데이터를 켜지 않음)

cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>Railpunch Dev</string>
  <key>CFBundleDisplayName</key><string>Railpunch Dev</string>
  <key>CFBundleIdentifier</key><string>ch.railpun.bar</string>
  <key>CFBundleExecutable</key><string>RailpunchBar</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleDevelopmentRegion</key><string>ko</string>
  <key>CFBundleLocalizations</key><array><string>ko</string><string>en</string><string>ja</string><string>zh-Hans</string><string>zh-Hant</string><string>es</string><string>fr</string></array>
  <key>CFBundleShortVersionString</key><string>$BUNDLE_VERSION</string>
  <key>CFBundleVersion</key><string>$BUILD</string>
  <key>RailpunchCommit</key><string>$COMMIT</string>
  <key>LSMinimumSystemVersion</key><string>14.0</string>
  <key>NSHighResolutionCapable</key><true/>
  <key>NSAppTransportSecurity</key><dict><key>NSAllowsLocalNetworking</key><true/></dict>
</dict>
</plist>
PLIST

codesign --force --sign - "$APP"
echo "빌드 완료: $PWD/$APP (Railpunch Dev $VERSION ($BUILD) · $COMMIT)"
# Secure Enclave SSH 키 도우미(1.3.0 ⑧): 개발 서버(server/hatch-server)는 자기 옆 railpunch-se만 찾는다.
# ad hoc 서명은 내용이 같으면 cdhash도 같다 — 코드가 바뀐 판만 키체인이 도우미 항목 접근을 한 번 다시 묻는다.
cp .build/release/RailpunchSE ../server/railpunch-se.tmp && chmod 755 ../server/railpunch-se.tmp
codesign --force --sign - --identifier ch.railpun.app.se ../server/railpunch-se.tmp && mv -f ../server/railpunch-se.tmp ../server/railpunch-se
echo "SE 도우미: $(cd ../server && pwd)/railpunch-se"

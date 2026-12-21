# Railpunch for Windows·Linux

Railpunch 서버를 Windows나 Linux 컴퓨터에서 돌리고, 같은 컴퓨터나 SSH 터널을 거친 브라우저로 씁니다. 화면은 항상 **http://127.0.0.1:14317** 로 엽니다. `localhost`로 열면 연결되지 않습니다. 14317 포트를 인터넷에 열지 마세요.

- 설치 폴더: Linux `~/.local/share/railpunch`, Windows `%LOCALAPPDATA%\Railpunch`
- 상태 폴더(로그인·기기 키·프로젝트 목록): Linux `~/.hatch`, Windows `%APPDATA%\Railpunch`. 업데이트하거나 되돌려도 이 폴더는 바뀌지 않습니다.
- 내부 시험판(railpunch-preview, RailpunchPreview)과는 설치 폴더·상태 폴더·서비스 이름이 다릅니다. 시험판의 상태는 정식판으로 옮겨지지 않습니다. 두 판은 같은 포트를 쓰므로 함께 켤 수 없습니다. 정식판을 켜기 전에 시험판 서버를 끕니다.
- 오픈소스 고지는 묶음의 THIRD-PARTY-NOTICES.html과 http://127.0.0.1:14317/licenses.html 에 있습니다.

## 시작 안내 · Quick start

설치기와 승인 도구는 Windows 표시 언어 또는 Linux 메시지 언어를 따릅니다. 직접 지정하려면 환경 변수 `RAILPUNCH_LANG`에 `ko`, `en`, `ja`, `es`, `fr`, `zh-Hans`, `zh-Hant` 중 하나를 설정하세요. 연결 화면은 브라우저 언어를 따릅니다. 지원하지 않는 언어에서는 영어로 표시됩니다.

### English

Extract the package into an empty folder. On Windows, run `install.cmd`. On Linux, run `./install.sh` as a regular user, open `http://127.0.0.1:14317/connect.html` and run `~/.local/bin/railpunch-approve`. Paste only the fingerprint from the page you opened into the approval window. Select **Connect** within two minutes. Keep port 14317 off the public internet.

### 日本語

空のフォルダーに展開します。Windows では `install.cmd` を実行します。Linux では一般ユーザーで `./install.sh` を実行し、`http://127.0.0.1:14317/connect.html` を開いて `~/.local/bin/railpunch-approve` を実行します。自分で開いた画面のフィンガープリントだけを承認画面に貼り付け、2 分以内に「接続」を押してください。ポート 14317 はインターネットに公開しないでください。

### Español

Extrae el paquete en una carpeta vacía. En Windows, ejecuta `install.cmd`. En Linux, ejecuta `./install.sh` como usuario normal, abre `http://127.0.0.1:14317/connect.html` y ejecuta `~/.local/bin/railpunch-approve`. Pega en la ventana de autorización solo la huella de la página que abriste personalmente. Pulsa **Conectar** en menos de dos minutos. No expongas el puerto 14317 a Internet.

### Français

Extrayez le paquet dans un dossier vide. Sous Windows, lancez `install.cmd`. Sous Linux, lancez `./install.sh` avec un compte standard, ouvrez `http://127.0.0.1:14317/connect.html` et lancez `~/.local/bin/railpunch-approve`. Dans la fenêtre d’autorisation, collez uniquement l’empreinte de la page que vous avez ouverte vous-même. Cliquez sur **Se connecter** dans les deux minutes. N’exposez pas le port 14317 à Internet.

### 简体中文

请解压到空文件夹。Windows 用户请运行 `install.cmd`。Linux 用户请以普通用户身份运行 `./install.sh`，打开 `http://127.0.0.1:14317/connect.html`，然后运行 `~/.local/bin/railpunch-approve`。请仅将您亲自打开的页面上的指纹粘贴到授权窗口，并在两分钟内点击“连接”。请勿向互联网开放 14317 端口。

### 繁體中文

請解壓縮到空資料夾。Windows 使用者請執行 `install.cmd`。Linux 使用者請以一般使用者身分執行 `./install.sh`，開啟 `http://127.0.0.1:14317/connect.html`，再執行 `~/.local/bin/railpunch-approve`。請只將您親自開啟的頁面上的指紋貼到授權視窗，並在兩分鐘內按下「連線」。請勿對網際網路開放連接埠 14317。

## 받은 파일 확인

SHA256SUMS에는 묶음 파일의 SHA-256 값이 있습니다. Linux에서는 `sha256sum -c SHA256SUMS`로 확인합니다. Windows에서는 `certutil -hashfile install.exe SHA256` 결과를 install.exe.sha256와 비교합니다. 설치기도 풀린 파일을 목록과 대조하고, 하나라도 틀리면 아무것도 바꾸지 않고 멈춥니다. 이 값은 손상을 확인할 뿐이고 서명이 아닙니다.

## Linux

1. CPU에 맞는 railpunch-linux-amd64.tar.gz나 railpunch-linux-arm64.tar.gz를 빈 폴더에 풀고, 일반 사용자로 `./install.sh`를 실행합니다. systemd 사용자 서비스(railpunch)가 필요합니다.
2. 업데이트할 때는 새 묶음을 빈 폴더에 풀고 같은 명령을 실행합니다. 새 버전이 시작되지 않으면 이전 설치로 자동으로 돌아갑니다. 직접 되돌릴 때는 `./install.sh --rollback`을 씁니다.
3. 로그인 때 자동 시작: 새로 설치하면 켜지고, 업데이트하면 기존 선택을 따릅니다. 바꿀 때는 `./install.sh --autostart`나 `./install.sh --no-autostart`를 씁니다. SSH 연결을 닫은 뒤에도 서버가 돌게 하려면 관리자가 `sudo loginctl enable-linger "$USER"`를 설정해야 합니다.
4. 다른 PC에서 쓸 때는 `ssh -N -L 127.0.0.1:14317:127.0.0.1:14317 사용자@호스트`로 터널을 엽니다.
5. 브라우저로 http://127.0.0.1:14317/connect.html 을 엽니다. 호스트에서 `~/.local/bin/railpunch-approve`를 실행하고, 그 브라우저 화면의 지문을 붙여 넣은 뒤 2분 안에 「연결」을 누릅니다.
6. 다시 시작: `systemctl --user restart railpunch` · 끄기: Railpunch에서 세션을 먼저 끝낸 뒤 `systemctl --user disable --now railpunch`.

Ubuntu 24.04에서 Codex 파일 작업이 막히면 `./codex-sandbox.sh check`로 원인을 확인합니다. 관리자용 예외(`sudo ./codex-sandbox.sh install`)는 정책을 검토한 뒤에만 씁니다. 회수할 때는 `remove`를 씁니다.

## Windows

1. 일반 사용자로 `install.exe`를 실행합니다. 서버 창과 브라우저가 열립니다.
2. 승인 창에 브라우저 지문을 붙여 넣고 2분 안에 「연결」을 누릅니다. 다시 실행할 때는 설치 폴더의 start-host.cmd를 씁니다. 서버가 이미 실행 중이면 approve.cmd만 씁니다.
3. 업데이트: 새 설치 파일로 `install.exe --install-only`를 실행합니다. 서버 창을 닫은 뒤 start-host.cmd로 다시 켭니다. 새 버전이 시작되지 않으면 설치 폴더의 rollback.cmd가 현재 버전과 직전 버전을 맞바꿉니다.
4. 로그인 때 자동 시작: `autostart.cmd on`, `autostart.cmd off`, `autostart.cmd status`. 기본값은 꺼짐입니다. 켜면 서버가 최소화된 창으로 시작합니다. 실패 원인은 설치 폴더의 start-host.log에 남습니다.

PowerShell만 터미널로 쓸 수 있습니다. claude.exe·codex.exe가 PATH에 있어야 하고, npm `.cmd` 방식과 WSL은 지원하지 않습니다. Windows 로그아웃·재부팅 뒤에는 셸이 유지되지 않습니다. 끊긴 세션은 Railpunch의 「복구」로 다시 엽니다.

## 만들기(개발자용)

화면과 설치기에 표시하는 버전은 `RAILPUNCH_VERSION`으로 정합니다. 기본값은 `1.5.0`입니다. 빌드 폴더의 `VERSION`과 묶음의 `web/host-version.txt`에서 확인할 수 있습니다. 자동 업데이트의 판정 기준은 서명 목록의 `RAILPUNCH_UPDATE_SERIAL`과 UTC 빌드 날짜입니다. Windows의 설치 폴더 이름은 파일 내용에서 구한 식별자를 유지합니다.

저장소 루트에서 `cd web && npm ci` 뒤 `scripts/host-release/build.sh`를 실행합니다. 결과물은 build/host-release에 생깁니다. 정식판 바이너리는 `-X main.buildDate=<UTC 날짜> -X main.hostReleaseBuild=1`로 따로 빌드하므로, 시험판 묶음(build/ports)과 바이너리를 같이 쓰지 않습니다. 설치·시작·승인·업데이트·롤백 스크립트는 scripts/host-preview의 것을 transform.pl로 바꿔 씁니다. 시험판 스크립트가 바뀌어 규칙이 맞지 않으면 빌드가 멈춥니다. 규칙만 확인할 때는 `scripts/host-release/transform.test.sh`를 씁니다(빌드 없음). Go 의존성이 오픈소스 고지(server/licenses.json)와 다르면 빌드가 멈춥니다. 기본은 미서명입니다. 서명(Authenticode·SHA256SUMS 분리 서명)은 배포 직전에 `RAILPUNCH_SIGN_WINDOWS=1`·`RAILPUNCH_SIGN_LINUX=1`로 켭니다. 켰는데 실패하면 빌드가 멈춥니다(scripts/signing/README.md).

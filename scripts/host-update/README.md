# 호스트 업데이트 피드 만들기

`feed.py`는 Linux 두 종류와 Windows 설치 묶음에서 업데이트 ZIP과 서명한 목록을 만든다. 로컬 파일만 쓰며 네트워크 요청이나 게시 작업은 하지 않는다. Python 3.9 이상과 Ed25519를 지원하는 OpenSSL 3 이상이 필요하다. macOS에서는 `openssl version`으로 PATH의 첫 실행 파일을 확인한다.

## 모의 시험

저장소 루트에서 실행한다.

```sh
(cd scripts/host-update && python3 -B -m unittest -v test_feed)
```

각 시험은 별도 임시 폴더에 OpenSSL로 일회용 키를 생성한다. 모의 설치 파일 세 개로 서명 원문, 변조 거부, ZIP 내용, 빌드 정보 오류, 키 불일치와 경로 검사를 확인한다. 종료하면 시험 키와 결과가 함께 삭제된다.

## 로컬 생성

승인된 서명 담당자가 신뢰할 수 있는 빌드 폴더에서 실행한다. 기본 입력은 `build/host-release/`이며 `--source`로 바꿀 수 있다.

- `SHA256SUMS`에는 `railpunch-linux-arm64.tar.gz`, `railpunch-linux-amd64.tar.gz`, `railpunch-windows-amd64.zip`의 소문자 SHA-256과 파일명이 공백 두 칸으로 구분돼 있어야 한다.
- `BUILD_DATE`는 UTC 기준 YYYY-MM-DD, `UPDATE_SERIAL`은 이전 배포보다 큰 양의 int64, `UPDATE_PUBLIC_KEY`는 32바이트 Ed25519 공개키의 표준 Base64다. 빌드가 만든 세 파일을 그대로 사용한다. 해시 대조만으로는 빌드 출처나 이 세 파일의 진위를 확인할 수 없다.
- `--key`에는 저장소와 출력 폴더 밖에 보관한 Ed25519 개인키 파일 경로를 지정한다. Python은 경로만 OpenSSL에 넘긴다. 빌드 공개키와 일치해야 하며 서명 직후 같은 공개키로 다시 확인한다.
- `--output`에는 아직 없는 폴더를 지정한다. `--days`는 생성 시각부터 1~30일이며 기본은 7일이다. 기한이 지나면 호스트가 업데이트를 거부한다.

```sh
python3 scripts/host-update/feed.py --key "$UPDATE_KEY_PATH" --output build/host-feed-local --days 7
```

세 대상의 검사가 모두 끝난 뒤 결과 폴더가 생긴다. 각 `linux-arm64/`, `linux-amd64/`, `windows-amd64/` 폴더에는 다음 두 파일이 있다.

- `<sha256>.zip`에는 실행 파일과 `web/` 아래 일반 파일만 담는다. 압축 크기는 128 MiB, 해제 크기는 512 MiB, 파일 수는 5,000개까지다.
- `latest.json`의 `payload`와 `signature`는 표준 Base64다. 서명 대상은 인코딩 전 UTF-8 JSON 원본 바이트다. 원문에는 target, serial, date, sha256, size(바이트), expires(Unix 초)가 들어간다.

서명된 목록은 설치 묶음 자체의 Windows 서명이나 Linux 체크섬 서명을 대신하지 않는다. 실제 게시와 키 관리는 별도 절차를 따른다.

## 호스트 설정과 복구

호스트를 빌드할 때 다음 세 환경 변수를 함께 지정한다. Windows나 Linux 배포 서명을 켠 경우 세 값이 모두 필요하다. 미서명 내부 시험본은 세 변수를 모두 생략하면 자동 업데이트가 꺼진다.

| 이름 | 내용 |
| --- | --- |
| `RAILPUNCH_UPDATE_URL` | 세 대상 폴더의 상위 HTTPS 주소. 리디렉션은 허용하지 않는다. |
| `RAILPUNCH_UPDATE_PUBLIC_KEY` | Ed25519 공개키 원본 32바이트의 표준 Base64 |
| `RAILPUNCH_UPDATE_SERIAL` | 모든 대상에 공통인 증가 순번. 1~18자리 양의 정수 |

시작 직후와 24시간마다 해당 대상의 목록을 확인한다. 빌드 날짜가 라이선스 업데이트 기간 안인지 확인한 뒤 ZIP을 받는다. 목록의 유효 기간이 끝나기 전에 같은 ZIP의 목록을 다시 서명할 수 있다. 호스트는 다음 시작 때 목록의 서명·기한·대상·순번과 ZIP 해시를 다시 확인한다. 작동 중인 서버를 강제 종료하지 않는다.

자동 교체 대상은 실행 파일과 web 폴더다. 실행기나 서비스 정의를 바꾸는 판은 전체 설치 묶음으로 갱신한다. 새 버전이 기동을 확인하지 못하면 다음 시작 때 직전 판을 복원한다. 실패한 순번은 다시 설치하지 않으므로 수정판에는 더 큰 순번을 부여한다. 설치 폴더에 `disable-auto-update` 파일을 만들면 확인과 새 버전 적용을 멈춘다. 이 파일을 지우면 다시 확인한다.

실제 게시 때는 ZIP을 먼저 놓고 그 뒤에 latest.json을 바꾼다. 자동 업데이트 키와 피드 주소는 출시 전 확정한다. 일회용 키와 시험용 주소가 들어간 묶음은 공개하지 않는다.

## 1.5 Linux 우선 배포

`scripts/host-release/build.sh --linux-only`로 만든 `build/host-release-linux`를 사용한다. 두 Linux 압축 파일만 들어 있는 SHA256SUMS와 분리 서명, 공개 키를 검증한다. Windows가 섞이거나 플랫폼이 누락되면 피드 생성이 실패한다.

`feed.py`에 `--linux-only --source build/host-release-linux`를 함께 지정한다. 암호화된 키를 쓸 때는 `--passphrase-stdin`으로 보안 저장소에서 한 줄을 직접 파이프로 넘긴다. 암호를 명령줄 인자나 로그에 쓰지 않는다. 게시 경로는 `https://dl.railpun.ch/hosts/{linux-amd64,linux-arm64}/`이다. 공개 직전에 서명 유효 기간과 배포 순번을 다시 확인한다. Windows 경로와 Mac의 기존 Sparkle 피드는 건드리지 않는다.

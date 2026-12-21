package main

// 휴대폰 관문 문구(display)의 언어(1.3.0, R-09 결정·R-58 지적).
//   - 서버가 요청 언어로 문장을 만든다. 화면 쪽에서 번역하지 않는다(보인 글 = 서버가 만든 글).
//   - 언어는 action 해시에 묶인다(targetAction·groupPlan.action): 언어만 바꿔 같은 통과를 다시 쓸 수 없다.
//   - 고정 낱말만 이 표에서 고르고, 이름·주소·명령·폴더 같은 사용자 값은 그대로 넣는다.

import (
	"fmt"
	"strings"
)

// gateLangs: 받는 언어. 글자까지 같아야 한다.
var gateLangs = []string{"ko", "en", "ja", "zh-Hans", "zh-Hant", "es", "fr"}

const gateLangPat = `ko|en|ja|zh-Hans|zh-Hant|es|fr`

// normGateLang: 요청 본문의 lang. 빈 값·모르는 값은 en(400 아님).
func normGateLang(s string) string {
	for _, l := range gateLangs {
		if s == l {
			return l
		}
	}
	return "en"
}

// gatePhrases: 문구 조각. 자리는 %[n]s·%[n]d로 차례를 바꿀 수 있다.
type gatePhrases struct {
	Via     string // 1 점프 이름, 2 user@host:port
	Open    string // 1 「이름 user@host:port(경유 포함)」, 2 실행
	Shell   string // 명령이 없을 때 실행 자리
	Folder  string // 1 폴더
	GHead   string // 1 그룹 이름, 2 구성원 수
	GMember string // 1 「이름 user@host:port(경유 포함)」, 2 실행
	GSep    string
	GSkip   string // 1 빠진 수
	// FullGap: Open·GMember의 %[1]s 뒤 빈칸을 서버가 붙인다. %[1]s 끝이 전각 「）」이면 붙이지 않는다(zh 관례, 검토)
	FullGap bool
}

var gateText = map[string]gatePhrases{
	"ko": {Via: " (경유 %[1]s %[2]s)", Open: "%[1]s에 접속하면 실행: %[2]s", Shell: "로그인 셸", Folder: " (폴더 %[1]s)",
		GHead: "그룹 %[1]s %[2]d곳: ", GMember: "%[1]s 실행 %[2]s", GSep: "; ", GSkip: " (빠짐 %[1]d곳: 다시 확인·호스트 키 승인 필요)"},
	"en": {Via: " (via %[1]s %[2]s)", Open: "Connect to %[1]s and run: %[2]s", Shell: "login shell", Folder: " (folder %[1]s)",
		GHead: "Group %[1]s, %[2]d remotes: ", GMember: "%[1]s run %[2]s", GSep: "; ", GSkip: " (%[1]d skipped: recheck or server key approval needed)"},
	"es": {Via: " (vía %[1]s %[2]s)", Open: "Conectar a %[1]s y ejecutar: %[2]s", Shell: "shell de inicio de sesión", Folder: " (carpeta %[1]s)",
		GHead: "Grupo %[1]s, %[2]d remotos: ", GMember: "%[1]s ejecuta %[2]s", GSep: "; ", GSkip: " (%[1]d omitidos: hay que volver a verificar o aprobar la clave del servidor)"},
	// fr: 「 :」 앞은 U+00A0(줄바꿈 없는 빈칸)
	"fr": {Via: " (via %[1]s %[2]s)", Open: "Connexion à %[1]s, puis exécution\u00a0: %[2]s", Shell: "shell de connexion", Folder: " (dossier %[1]s)",
		GHead: "Groupe %[1]s, %[2]d distants\u00a0: ", GMember: "%[1]s exécute %[2]s", GSep: "; ", GSkip: " (%[1]d ignorés\u00a0: revérification ou approbation de la clé du serveur requise)"},
	"ja": {Via: " (%[1]s %[2]s 経由)", Open: "%[1]s に接続して実行: %[2]s", Shell: "ログインシェル", Folder: " (フォルダ %[1]s)",
		GHead: "グループ %[1]s、リモート %[2]d 件: ", GMember: "%[1]s で %[2]s を実行", GSep: "; ", GSkip: " (%[1]d 件除外: 再確認・サーバー鍵の承認が必要)"},
	// zh: 전각 （）：，；, 전각 괄호 앞 빈칸 없음
	"zh-Hans": {Via: "（经由 %[1]s %[2]s）", Open: "连接 %[1]s后运行：%[2]s", Shell: "登录 Shell", Folder: "（文件夹 %[1]s）",
		GHead: "群组 %[1]s，%[2]d 个远程主机：", GMember: "%[1]s运行 %[2]s", GSep: "；", GSkip: "（跳过 %[1]d 个：需重新确认或批准服务器密钥）", FullGap: true},
	"zh-Hant": {Via: "（經由 %[1]s %[2]s）", Open: "連線至 %[1]s後執行：%[2]s", Shell: "登入 Shell", Folder: "（資料夾 %[1]s）",
		GHead: "群組 %[1]s，%[2]d 個遠端主機：", GMember: "%[1]s執行 %[2]s", GSep: "；", GSkip: "（略過 %[1]d 個：需重新確認或核准伺服器金鑰）", FullGap: true},
}

func gatePh(lang string) gatePhrases {
	if p, ok := gateText[lang]; ok {
		return p
	}
	return gateText["en"]
}

// lead: Open·GMember 첫 자리 값(FullGap이면 뒤 빈칸을 여기서, 전각 「）」로 끝나면 빈칸 없이).
func (p gatePhrases) lead(where string) string {
	if !p.FullGap || strings.HasSuffix(where, "）") {
		return where
	}
	return where + " "
}

func (p gatePhrases) f(format string, a ...any) string { return fmt.Sprintf(format, a...) }

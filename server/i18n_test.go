package main

import (
	"strings"
	"testing"
)

func TestTr(t *testing.T) {
	cases := map[string]string{
		"없는 세션입니다":                "No such session",
		"검토 세션을 열지 못했습니다: exit 1": "Couldn't open the review session: exit 1",
		"src/a.go 파일을 고칠까요?":      "Edit src/a.go?",
		"사전에 없는 말":                "사전에 없는 말",
	}
	for in, want := range cases {
		if got := tr("en", in); got != want {
			t.Errorf("tr(%q) = %q, want %q", in, got, want)
		}
	}
	if got := trParts("en", "D-01 · 확인 필요"); got != "D-01 · Needs attention" {
		t.Errorf("trParts = %q", got)
	}
	if tr("ko", "주인") != "주인" {
		t.Error("ko must pass through")
	}
}

// ⑦ 휴대폰 오류 문장(12/10, 검토 확인): 7개 언어에 모두 있고 한국어로 새지 않는다.
func TestTrPhoneErrors(t *testing.T) {
	msgs := []string{
		"이 휴대폰은 다른 Mac 세션을 볼 수 없습니다. 짝을 맺은 Mac의 설정 → Mac → 「휴대폰에서 다른 Mac 세션도 보기」에서 이 휴대폰을 켜 주세요.",
		"휴대폰에서는 할 수 없는 일입니다. 그 세션이 있는 Mac 화면에서 해 주세요.",
		"그 Mac이 다른 Mac을 거친 휴대폰 접속을 막아 두었습니다. 그 Mac의 설정 → Mac → 「다루는 Mac을 거친 휴대폰도 받기」에서 켤 수 있습니다.",
		"그 Mac과 연결이 끊겨 있습니다. 다시 연결되면 이어서 할 수 있습니다.",
		"Mac의 「휴대폰 연결」 창에서 이 휴대폰을 승인해 주세요.",
	}
	for _, lang := range []string{"en", "ja", "es", "fr", "zh-Hans", "zh-Hant"} {
		for _, m := range msgs {
			if got := tr(lang, m); got == m || strings.ContainsAny(got, "휴폰맥") {
				t.Errorf("%s 번역 없음: %q", lang, m)
			}
		}
	}
}

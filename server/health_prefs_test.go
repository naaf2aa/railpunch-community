package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// S28: Mac 상태 기준 설정. 기본은 S7 값, 고친 값은 health.json(0600)에 남고 판정이 그 값을 쓴다.
// 범위 밖이면 400이고 아무것도 바뀌지 않는다. 파일의 다른 값(스왑 문턱)은 남는다.
func TestSystemPrefs(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "health.json"), []byte(`{"swapWarnPct":70}`), 0o600)
	s := &Server{state: dir, audit: newAudit(dir)}
	s.health = &health{cfg: loadHealthCfg(dir)}
	call := func(method, body string) (int, systemPrefs) {
		w := httptest.NewRecorder()
		s.systemPrefs(w, httptest.NewRequest(method, "/api/system/prefs", strings.NewReader(body)))
		var p systemPrefs
		_ = json.Unmarshal(w.Body.Bytes(), &p)
		return w.Code, p
	}
	if c, p := call("GET", ""); c != 200 || p != (systemPrefs{true, 20, 5, 10, nil, nil, tipState{}}) {
		t.Fatalf("기본값: %d %+v", c, p)
	}
	if c, p := call("PATCH", `{"batteryPct":30,"diskGB":2,"recoverNotify":false}`); c != 200 || p != (systemPrefs{false, 30, 5, 2, nil, nil, tipState{}}) {
		t.Fatalf("고치기: %d %+v", c, p)
	}
	for _, bad := range []string{`{"batteryPct":4}`, `{"batteryPct":51}`, `{"diskPct":0}`, `{"diskGB":501}`, `{"batteryPct":40,"diskPct":99}`} {
		if c, _ := call("PATCH", bad); c != 400 {
			t.Fatalf("%s를 받음: %d", bad, c)
		}
	}
	if _, p := call("GET", ""); p.BatteryPct != 30 {
		t.Fatalf("틀린 요청에 일부가 바뀜: %+v", p)
	}
	fi, _ := os.Stat(filepath.Join(dir, "health.json"))
	c2 := loadHealthCfg(dir)
	if fi.Mode().Perm() != 0o600 || c2.BattWarn != 30 || *c2.Recover || c2.SwapWarn != 70 {
		t.Fatalf("저장이 틀림: %v %+v", fi.Mode().Perm(), c2)
	}
	// 판정이 새 값을 쓴다: 경고를 2GB로 낮추면 위험 문턱(3GB)도 2GB로 내려와, 30GB 중 2.5GB(8%)는 ok(예전 기본이면 위험)
	h := s.health.cfg
	x := sysSample{Disks: []diskStat{{Path: "/", Total: 30 << 30, Free: 5 << 29}}, Batt: &battStat{Pct: 25}}
	if old := evaluate(healthCfg{}.effective(), x, false); old[0].State != stBad {
		t.Fatalf("기본 문턱에서 2.5GB가 위험이 아님: %+v", old)
	}
	for _, m := range evaluate(h, x, false) {
		if strings.HasPrefix(m.Name, "disk:") && m.State != stOK {
			t.Fatalf("디스크 %s", m.State)
		}
		if m.Name == "battery" && m.State != stWarn {
			t.Fatalf("배터리 25%% < 30%%인데 %s", m.State)
		}
	}
}

// T1s: 둘러보기 tour 저장·덮어쓰기·지우기, 다른 값은 그대로, 범위 밖 400
func TestSystemPrefsTour(t *testing.T) {
	dir := t.TempDir()
	s := &Server{state: dir, audit: newAudit(dir)}
	s.health = &health{cfg: loadHealthCfg(dir)}
	call := func(method, body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		s.systemPrefs(w, httptest.NewRequest(method, "/api/system/prefs", strings.NewReader(body)))
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m
	}
	if _, m := call("GET", ""); m["tour"] != nil {
		t.Fatalf("처음인데 tour: %v", m)
	}
	if c, m := call("PATCH", `{"tour":{"done":false,"step":3}}`); c != 200 || m["tour"].(map[string]any)["step"] != float64(3) {
		t.Fatalf("저장: %d %v", c, m)
	}
	call("PATCH", `{"batteryPct":30}`)
	s.health = &health{cfg: loadHealthCfg(dir)} // 다시 켠 것처럼 파일에서
	if _, m := call("GET", ""); m["tour"].(map[string]any)["step"] != float64(3) || m["batteryPct"] != float64(30) {
		t.Fatalf("다른 값 고친 뒤·다시 읽은 뒤: %v", m)
	}
	if _, m := call("PATCH", `{"tour":{"done":true,"step":6}}`); m["tour"].(map[string]any)["done"] != true {
		t.Fatalf("끝남: %v", m)
	}
	for _, bad := range []string{`{"tour":{"step":21}}`, `{"tour":{"step":-1}}`, `{"tour":"x"}`} {
		if c, _ := call("PATCH", bad); c != 400 {
			t.Fatalf("%s를 받음: %d", bad, c)
		}
	}
	if c, m := call("PATCH", `{"tour":null}`); c != 200 || m["tour"] != nil {
		t.Fatalf("지우기: %d %v", c, m)
	}
}

// 설치 도우미 「다시 묻지 않기」 setupAsk: tour와 같은 꼴(없음 = 그대로, null = 지움), 다시 읽어도 남음, 잘못된 꼴 400
func TestSystemPrefsSetupAsk(t *testing.T) {
	dir := t.TempDir()
	s := &Server{state: dir, audit: newAudit(dir)}
	s.health = &health{cfg: loadHealthCfg(dir)}
	call := func(method, body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		s.systemPrefs(w, httptest.NewRequest(method, "/api/system/prefs", strings.NewReader(body)))
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m
	}
	if _, m := call("GET", ""); m["setupAsk"] != nil {
		t.Fatalf("처음인데 setupAsk: %v", m)
	}
	if c, m := call("PATCH", `{"setupAsk":{"never":true}}`); c != 200 || m["setupAsk"].(map[string]any)["never"] != true {
		t.Fatalf("저장: %d %v", c, m)
	}
	call("PATCH", `{"tour":{"done":true,"step":2}}`)
	s.health = &health{cfg: loadHealthCfg(dir)}
	if _, m := call("GET", ""); m["setupAsk"].(map[string]any)["never"] != true || m["tour"] == nil {
		t.Fatalf("다른 값 고친 뒤·다시 읽은 뒤: %v", m)
	}
	if c, _ := call("PATCH", `{"setupAsk":"x"}`); c != 400 {
		t.Fatalf("잘못된 꼴: %d", c)
	}
	if c, m := call("PATCH", `{"setupAsk":null}`); c != 200 || m["setupAsk"] != nil || m["tour"] == nil {
		t.Fatalf("지우기: %d %v", c, m)
	}
}

// ⌥Space 처음 안내 카드 summonTip(1.4.0 ui34): GET에 늘 실림(처음 done false), PATCH {done:true}만, 되돌리기·잘못된 꼴은 400이고 그대로, 다시 읽어도 남음
func TestSystemPrefsSummonTip(t *testing.T) {
	dir := t.TempDir()
	s := &Server{state: dir, audit: newAudit(dir)}
	s.health = &health{cfg: loadHealthCfg(dir)}
	call := func(method, body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		s.systemPrefs(w, httptest.NewRequest(method, "/api/system/prefs", strings.NewReader(body)))
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m
	}
	done := func(m map[string]any) any { tip, _ := m["summonTip"].(map[string]any); return tip["done"] }
	if _, m := call("GET", ""); done(m) != false {
		t.Fatalf("처음: %v", m)
	}
	for _, b := range []string{`{"summonTip":{"done":false}}`, `{"summonTip":null}`, `{"summonTip":"x"}`, `{"summonTip":{}}`, `{"summonTip":true}`} {
		if c, _ := call("PATCH", b); c != 400 {
			t.Fatalf("%s: %d", b, c)
		}
	}
	if _, m := call("GET", ""); done(m) != false {
		t.Fatalf("거절된 PATCH가 바꿈: %v", m)
	}
	if c, m := call("PATCH", `{"summonTip":{"done":true}}`); c != 200 || done(m) != true {
		t.Fatalf("닫기: %d %v", c, m)
	}
	// 다른 칸을 고쳐도·다시 읽어도 남고, 되돌릴 수 없다
	call("PATCH", `{"setupAsk":{"never":true}}`)
	s.health = &health{cfg: loadHealthCfg(dir)}
	if c, _ := call("PATCH", `{"summonTip":{"done":false},"batteryPct":30}`); c != 400 {
		t.Fatalf("되돌리기: %d", c)
	}
	if _, m := call("GET", ""); done(m) != true || m["batteryPct"] == float64(30) {
		t.Fatalf("다시 읽은 뒤: %v", m)
	}
}

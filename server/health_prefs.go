package main

// Mac 상태 기준 설정(12/5 S28, PRODUCT 5.6). GET/PATCH /api/system/prefs.
//
//   - 사람이 고치는 값은 넷: recoverNotify(회복 알림), batteryPct(전원이 빠졌을 때 배터리 경고 %),
//     diskPct·diskGB(디스크 남은 공간 경고: % 또는 GB 중 하나라도 밑이면).
//   - 기본값은 S7 그대로(회복 알림 켬, 배터리 20%, 디스크 5%·10GB). 저장은 ~/.hatch/health.json(0600).
//     파일의 다른 값(스왑·부하 문턱 등)은 건드리지 않는다.
//   - 디스크 「위험」 문턱(3GB·2%)은 고정이지만 경고 문턱보다 높아지지 않게 맞춘다.
//   - 범위 밖이면 400이고 아무것도 바꾸지 않는다.
//   - tour {done, step}(12/7 T1s, 웹 검토·메뉴바 검토): 첫 실행 둘러보기. done이면 다시 띄우지 않고, step은 멈춘 단계(0~20).
//     PATCH {tour:{…}}는 통째로 덮어쓰고, {tour:null}은 지운다(「둘러보기 다시 보기」). 없으면 GET에 tour 칸이 없다(= 아직 안 봄).
//     Mac 상태 파일에만 두고 밖으로 보내지 않는다.
//   - setupAsk {never}(1.2.0 설치 도우미, 웹 검토): 「다시 묻지 않기」. tour와 같은 꼴 — 없음 = 그대로, null = 지움, {never} = 덮어씀.
//   - summonTip {done}(1.4.0 DESIGN ui34 ⌥Space 처음 안내 카드, 웹 검토): 한 번 닫으면 다시 띄우지 않는다. 기기가 아니라 이 Mac 사용자 단위.
//     GET에는 늘 싣는다({done:false} = 아직, 칸이 없으면 이 칸을 모르는 옛 서버). PATCH는 {done:true}만 받고 되돌리기는 없다
//     (null·{done:false}·다른 꼴은 400 errSummonTip, 아무것도 바꾸지 않음).

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
)

var errSummonTip = errors.New("summonTip은 {\"done\":true}만 보낼 수 있습니다(되돌리기 없음)")

var errPrefsRange = errors.New("값이 허용 범위를 벗어났습니다(배터리 5~50%, 디스크 1~50%, 1~500GB, 둘러보기 단계 0~20)")

type tourState struct {
	Done bool `json:"done"`
	Step int  `json:"step"`
}

type askPref struct {
	Never bool `json:"never"`
}

type tipState struct {
	Done bool `json:"done"`
}

type prefsIn struct {
	RecoverNotify       *bool
	BatteryPct, DiskPct *int
	DiskGB              *int
	Tour                json.RawMessage // 없음 = 그대로, null = 지움, {done, step} = 덮어씀
	SetupAsk            json.RawMessage // 없음 = 그대로, null = 지움, {never} = 덮어씀
	SummonTip           json.RawMessage // 없음 = 그대로, {done:true}만(되돌리기 없음)
}

type systemPrefs struct {
	RecoverNotify bool       `json:"recoverNotify"`
	BatteryPct    int        `json:"batteryPct"`
	DiskPct       int        `json:"diskPct"`
	DiskGB        int        `json:"diskGB"`
	Tour          *tourState `json:"tour,omitempty"`
	SetupAsk      *askPref   `json:"setupAsk,omitempty"`
	SummonTip     tipState   `json:"summonTip"` // 늘 실음(옛 서버와 가르게)
}

func prefsOf(c healthCfg) systemPrefs {
	p := systemPrefs{RecoverNotify: c.Recover == nil || *c.Recover, BatteryPct: c.BattWarn, DiskPct: int(c.DiskWarnPct), DiskGB: int(c.DiskWarnGB), Tour: c.Tour, SetupAsk: c.SetupAsk}
	if c.SummonTip != nil {
		p.SummonTip = *c.SummonTip
	}
	return p
}

// applyPrefs: 보낸 값만 원본(raw, 기본값을 채우지 않은 health.json 내용)에 넣는다. 범위 검사를 먼저 다 한다.
func applyPrefs(raw healthCfg, in prefsIn) (healthCfg, error) {
	out := func(v *int, lo, hi int) bool { return v != nil && (*v < lo || *v > hi) }
	if out(in.BatteryPct, 5, 50) || out(in.DiskPct, 1, 50) || out(in.DiskGB, 1, 500) {
		return raw, errPrefsRange
	}
	var tour *tourState
	if len(in.Tour) > 0 && string(in.Tour) != "null" {
		tour = &tourState{}
		if json.Unmarshal(in.Tour, tour) != nil || tour.Step < 0 || tour.Step > 20 {
			return raw, errPrefsRange
		}
	}
	var ask *askPref
	if len(in.SetupAsk) > 0 && string(in.SetupAsk) != "null" {
		ask = &askPref{}
		if json.Unmarshal(in.SetupAsk, ask) != nil {
			return raw, errPrefsRange
		}
	}
	if len(in.SummonTip) > 0 {
		var tip tipState
		if string(in.SummonTip) == "null" || json.Unmarshal(in.SummonTip, &tip) != nil || !tip.Done {
			return raw, errSummonTip
		}
		raw.SummonTip = &tip
	}
	if len(in.Tour) > 0 {
		raw.Tour = tour
	}
	if len(in.SetupAsk) > 0 {
		raw.SetupAsk = ask
	}
	if in.RecoverNotify != nil {
		v := *in.RecoverNotify
		raw.Recover = &v
	}
	if in.BatteryPct != nil {
		raw.BattWarn = *in.BatteryPct
	}
	if in.DiskPct != nil {
		raw.DiskWarnPct = float64(*in.DiskPct)
	}
	if in.DiskGB != nil {
		raw.DiskWarnGB = float64(*in.DiskGB)
	}
	return raw, nil
}

// effective: 기본값을 채우고, 위험 문턱이 경고 문턱보다 높지 않게 맞춘다.
func (c healthCfg) effective() healthCfg {
	c = c.withDefaults()
	c.DiskBadGB = min(c.DiskBadGB, c.DiskWarnGB)
	c.DiskBadPct = min(c.DiskBadPct, c.DiskWarnPct)
	return c
}

// GET /api/system/prefs · PATCH /api/system/prefs {recoverNotify?, batteryPct?, diskPct?, diskGB?, tour?: {done, step} | null, setupAsk?: {never} | null, summonTip?: {done: true}}
func (s *Server) systemPrefs(w http.ResponseWriter, r *http.Request) {
	h := s.health
	if h == nil {
		http.Error(w, "건강 측정이 꺼져 있습니다", 503)
		return
	}
	if r.Method == http.MethodGet {
		h.mu.Lock()
		p := prefsOf(h.cfg)
		h.mu.Unlock()
		writeJSON(w, p)
		return
	}
	var in prefsIn
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	raw, err := applyPrefs(readHealthRaw(s.state), in)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	b, _ := json.MarshalIndent(raw, "", "  ")
	if err := writeFileAtomic(filepath.Join(s.state, "health.json"), b, 0o600); err != nil {
		http.Error(w, "설정을 저장하지 못했습니다", 500)
		return
	}
	h.cfg = raw.effective()
	s.audit.log(actorOf(r), "system-prefs", "", "")
	writeJSON(w, prefsOf(h.cfg))
}

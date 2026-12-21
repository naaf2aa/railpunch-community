package main

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"
)

// 연결을 맺기 전에만 확인한다. 이미 열린 채널을 끊거나 앱에 사용량을 맡기지 않는다.
func (r *RTC) connectionICE() ([]iceServer, int, bool) {
	return r.connectionICEFor(r.turn.personalConfigured())
}

func (t *turnCache) personalConfigured() bool {
	_, err := os.Stat(t.path)
	return !os.IsNotExist(err)
}

func (r *RTC) syncRelayPlan() (edgePlan, error) {
	out, err := r.s.edgeLicense("relay-sync", nil)
	if err != nil {
		return edgePlan{}, err
	}
	data, _ := json.Marshal(out["plan"])
	var next edgePlan
	if json.Unmarshal(data, &next) != nil || next.Month == "" || next.Tier == "" {
		return edgePlan{}, errors.New("중계 상태를 확인할 수 없습니다")
	}
	r.relay.setPlan(next)
	return next, nil
}

// 라이선스 상태가 바뀌면 기존 공식 자격과 등급을 먼저 버린다.
// 조회가 실패해도 다음 연결에서 재확인하며 개인 TURN은 건드리지 않는다.
func (s *Server) refreshLicenseRelay() {
	if !s.lic.direct || s.rtc == nil {
		return
	}
	r := s.rtc
	r.relay.setPlan(edgePlan{Month: time.Now().UTC().Format("2006-01"), Tier: "unavailable"})
	r.turn.resetOfficial()
	_, _ = r.syncRelayPlan()
}

func (r *RTC) connectionICEFor(personal bool) ([]iceServer, int, bool) {
	if !personal {
		p := r.relay.planNow()
		switch p.Tier {
		case "":
			if r.s != nil && r.s.lic != nil && r.s.lic.direct {
				return stunOnly, 0, true
			}
		case "trial", "licensed", "expired":
			if r.s == nil || r.s.lic == nil || !r.s.lic.direct {
				break
			}
			fallthrough
		case "paid", "exhausted", "unavailable", "complimentary", "free":
			// 결제 직후 주문 확인이 늦으면 free 상태에서도 다음 연결에서 다시 확인한다.
			if p.Tier == "free" && (p.Checkout || p.Month == "") {
				return stunOnly, 0, true
			}
			next, err := r.syncRelayPlan()
			if err != nil {
				return stunOnly, 0, true
			}
			if next.Tier != p.Tier {
				r.turn.resetOfficial()
			}
			switch next.Tier {
			case "trial", "licensed", "expired", "paid", "complimentary":
			default:
				return stunOnly, 0, true
			}
		default:
			return stunOnly, 0, true
		}
	}
	servers, ttl := r.turn.iceForSource(personal)
	return servers, ttl, personal && ttl == 0
}

// 휴대폰에 남은 이전 TURN 후보는 새 직접 연결에서 쓰지 않는다.
func withoutRelayCandidates(sdp string) string {
	lines := strings.Split(sdp, "\n")
	keep := lines[:0]
	for _, line := range lines {
		if strings.HasPrefix(line, "a=candidate:") {
			fields := strings.Fields(line)
			if len(fields) >= 8 && strings.EqualFold(fields[7], "relay") {
				continue
			}
		}
		keep = append(keep, line)
	}
	return strings.Join(keep, "\n")
}

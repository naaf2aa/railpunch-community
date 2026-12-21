package main

// 중계(TURN) 사용량과 공정 사용(12/6 S36 2단계, 설계 문서).
//   - 선택된 ICE 쌍의 한쪽이 relay면 그 연결로 오간 바이트를 센다(보내기·받기 모두, Cloudflare는 TURN→클라이언트를 세고 Mac·휴대폰 둘 다 클라이언트).
//   - Mac마다 연결(perMac)이면 5분마다 늘어난 만큼 안내 서버에 신고하고, 답의 throttle이 참이면 중계 연결의 보내기를 64KB/s로 낮춘다.
//     직접 연결은 낮추지 않는다. 지금 판(2026-12)에서 이 신고는 공정 사용 안내·속도 낮추기용이다.
//     Mac이 스스로 세는 값이라 고친 앱은 속일 수 있다. 실제로 막는 선은 안내 서버의 TURN 자격 발급 한도(edge/src/macplan.ts)다.
//   - TURN 자격: ~/.hatch/turn.json(개인 판, 열쇠를 Mac에 둠)이 없고 Mac마다 연결이면 안내 서버에 받는다(TTL 4시간).

import (
	"context"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"
	"golang.org/x/time/rate"
)

const relayThrottleBps = 64 << 10

type relayMeter struct {
	pending  atomic.Int64 // 아직 신고 안 한 중계 바이트
	total    atomic.Int64 // 이 서버가 켜진 뒤 센 중계 바이트(로그용)
	throttle atomic.Bool
	lim      *rate.Limiter
	planMu   sync.Mutex
	plan     edgePlan
}

// 구독 표시 전용. 결제·주문 식별자는 앱에 전달하지 않는다.
type relaySubscriptionView struct {
	State string `json:"state"`
	Until int64  `json:"until,omitempty"`
}

// 안내 서버가 알려 주는 이번 달 상태(edge/src/index.ts plan())
type edgePlan struct {
	Checkout           bool                   `json:"checkout,omitempty"`
	Subscription       *relaySubscriptionView `json:"subscription,omitempty"`
	ComplimentaryUntil int64                  `json:"complimentaryUntil,omitempty"`
	Month              string                 `json:"month"`
	Relay              int64                  `json:"relay"`
	Limit              int64                  `json:"limit"`
	Throttle           bool                   `json:"throttle"`
	Tier               string                 `json:"relayTier,omitempty"` // trial | licensed | expired(라이선스 + 업데이트 기간 끝, 체험 한도). 12/7 S55
}

// relayView: GET /api/license의 relay 칸(웹·앱 안내 문구용). 안내 서버에서 plan을 받기 전이면 nil.
type relayView struct {
	Checkout           bool                   `json:"checkout,omitempty"`
	Subscription       *relaySubscriptionView `json:"subscription,omitempty"`
	ComplimentaryUntil int64                  `json:"complimentaryUntil,omitempty"`
	Month              string                 `json:"month"`
	Used               int64                  `json:"used"`
	Limit              int64                  `json:"limit"`
	Throttle           bool                   `json:"throttle"`
	Tier               string                 `json:"tier,omitempty"`
}

func (m *relayMeter) view() *relayView {
	if m == nil {
		return nil
	}
	p := m.planNow()
	if p.Month == "" {
		return nil
	}
	return &relayView{Subscription: p.Subscription, ComplimentaryUntil: p.ComplimentaryUntil, Checkout: p.Checkout, Month: p.Month, Used: p.Relay, Limit: p.Limit, Throttle: p.Throttle, Tier: p.Tier}
}

func newRelayMeter() *relayMeter {
	return &relayMeter{lim: rate.NewLimiter(rate.Limit(relayThrottleBps), relayThrottleBps)}
}

func (m *relayMeter) setPlan(p edgePlan) {
	m.planMu.Lock()
	m.plan = p
	m.planMu.Unlock()
	if m.throttle.Swap(p.Throttle) != p.Throttle {
		if p.Throttle {
			log.Printf("중계 한도 넘음: 이번 달 %s 중계 %d MB / %d MB, 중계 속도를 64KB/s로 낮춤(직접 연결은 그대로)", p.Month, p.Relay>>20, p.Limit>>20)
		} else {
			log.Printf("중계 속도 낮추기 풀림(%s)", p.Month)
		}
	}
}

func (m *relayMeter) planNow() edgePlan {
	m.planMu.Lock()
	defer m.planMu.Unlock()
	return m.plan
}

// add: 중계 연결로 n바이트가 오감. 보내는 쪽(wait)이면 한도일 때 기다린다.
func (m *relayMeter) add(ctx context.Context, n int, wait bool) {
	m.pending.Add(int64(n))
	m.total.Add(int64(n))
	if wait && m.throttle.Load() {
		for n > 0 { // 한 번에 버킷 크기까지만 기다릴 수 있다
			k := min(n, relayThrottleBps)
			if m.lim.WaitN(ctx, k) != nil {
				return
			}
			n -= k
		}
	}
}

// isRelayPair: 선택된 ICE 쌍의 한쪽이 TURN 중계인지.
func isRelayPair(p *webrtc.ICECandidatePair) bool {
	return p != nil && (p.Local != nil && p.Local.Typ == webrtc.ICECandidateTypeRelay || p.Remote != nil && p.Remote.Typ == webrtc.ICECandidateTypeRelay)
}

// watchRelay: 연결의 선택 쌍이 바뀔 때마다 relay 여부를 적어 둔다.
func (c *rtcConn) watchRelay() {
	sctp := c.pc.SCTP()
	if sctp == nil || sctp.Transport() == nil || sctp.Transport().ICETransport() == nil {
		return
	}
	it := sctp.Transport().ICETransport()
	set := func(p *webrtc.ICECandidatePair) {
		r := isRelayPair(p)
		if r && c.directOnly {
			go c.close()
			return
		}
		if c.relay.Swap(r) != r || r {
			log.Printf("WebRTC %s: %s", c.device, map[bool]string{true: "TURN 중계로 연결", false: "직접 연결"}[r])
		}
	}
	it.OnSelectedCandidatePairChange(set)
	if p, err := it.GetSelectedCandidatePair(); err == nil {
		set(p)
	}
}

// edgeUsageLoop: 5분마다 늘어난 중계 바이트를 안내 서버에 신고(Mac마다 연결일 때만). 끊기면 남은 값은 다음 연결에서 보낸다.
func (m *relayMeter) usageLoop(ctx context.Context, send func(n int64) error) {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n := m.pending.Swap(0)
			if n == 0 {
				continue
			}
			if send(n) != nil {
				m.pending.Add(n)
				return
			}
		}
	}
}

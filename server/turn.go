package main

// 중계 서버(TURN): 통신사 망처럼 직접 길이 안 뚫리는 곳에서 Cloudflare TURN으로 이어 준다.
//
//   - 열쇠는 ~/.hatch/turn.json {"keyId": "...", "apiToken": "..."} 에 둔다(0600, 깃·위키에 남기지 않음).
//   - 휴대폰과 Mac은 열쇠를 직접 갖지 않는다. 서버가 Cloudflare에서 24시간짜리 임시 자격을 받아 나눠 준다.
//   - 파일이 없으면 STUN만 쓴다(같은 와이파이·대부분의 집 인터넷은 이걸로 충분).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"
)

const turnTTL = 24 * time.Hour

type iceServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

type turnCache struct {
	mu       sync.Mutex
	path     string
	servers  []iceServer
	until    time.Time
	failAt   time.Time
	short    bool
	personal bool // 개인 설정과 공식 자격은 캐시와 재시도 대기 시간을 공유하지 않는다.
	// edge: turn.json이 없을 때 TURN 자격을 받을 곳(Mac마다 안내 서버 연결, relay.go). 연결이 없으면 nil
	edge atomic.Pointer[func() ([]iceServer, time.Duration, error)]
}

var stunOnly = []iceServer{{URLs: []string{"stun:stun.cloudflare.com:3478", "stun:stun.l.google.com:19302"}}}

// ice: 지금 쓸 ICE 서버 목록. TURN 열쇠가 있으면 임시 자격을 붙인다.
func (t *turnCache) ice() []iceServer {
	s, _ := t.iceTTL()
	return s
}

// iceTTL: ice와 같고, TURN 자격이 붙었으면 그 자격이 끝날 때까지 남은 초(STUN만이면 0).
// 받아 둔 자격은 남은 시간이 1시간보다 길면 다시 주므로 24시간·4시간보다 짧을 수 있다 — 휴대폰은 이 값으로 보관 기한을 정한다.
func (t *turnCache) iceTTL() ([]iceServer, int) {
	return t.iceForSource(t.personalConfigured())
}

func (t *turnCache) iceForSource(personal bool) ([]iceServer, int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.personal != personal {
		t.clearLocked()
		t.personal = personal
	}
	s := t.iceLocked()
	if len(s) == len(stunOnly) {
		return s, 0
	}
	return s, max(0, int(time.Until(t.until)/time.Second))
}

func (t *turnCache) iceLocked() []iceServer {
	if remaining := time.Until(t.until); remaining > time.Hour || (t.short && remaining > time.Minute) {
		return t.servers
	}
	if time.Since(t.failAt) < time.Minute { // 실패하면 1분은 다시 묻지 않는다
		return stunOnly
	}
	var key struct{ KeyID, APIToken string }
	if !t.personal {
		if f := t.edge.Load(); f != nil { // 배포판: 열쇠는 안내 서버에만 있다
			s, ttl, err := (*f)()
			if err != nil {
				log.Printf("TURN 자격 받기 실패(안내 서버): %v", err)
				t.failAt = time.Now()
				return stunOnly
			}
			t.short = ttl <= time.Hour
			if len(s) == 0 {
				t.failAt = time.Now()
				return stunOnly
			}
			t.servers, t.until = append(append([]iceServer{}, stunOnly...), s...), time.Now().Add(ttl)
			log.Printf("TURN 자격 받음(안내 서버, %d개 주소, %s까지)", countURLs(s), t.until.Format("01/02 15:04"))
			return t.servers
		}
		return stunOnly
	}
	b, err := os.ReadFile(t.path)
	if err != nil {
		return stunOnly
	}
	if json.Unmarshal(b, &key) != nil || key.KeyID == "" || key.APIToken == "" {
		log.Printf("TURN: turn.json 형식이 올바르지 않습니다")
		t.failAt = time.Now()
		return stunOnly
	}
	s, err := fetchTURN(key.KeyID, key.APIToken)
	if err != nil {
		log.Printf("TURN 자격 받기 실패: %v", err)
		t.failAt = time.Now()
		return stunOnly
	}
	t.servers, t.until = append(append([]iceServer{}, stunOnly...), s...), time.Now().Add(turnTTL)
	log.Printf("TURN 자격 받음 (%d개 주소, %s까지)", countURLs(s), t.until.Format("01/02 15:04"))
	return t.servers
}

func countURLs(s []iceServer) (n int) {
	for _, x := range s {
		n += len(x.URLs)
	}
	return
}

func fetchTURN(keyID, token string) ([]iceServer, error) {
	body, _ := json.Marshal(map[string]int{"ttl": int(turnTTL.Seconds())})
	req, _ := http.NewRequest("POST", "https://rtc.live.cloudflare.com/v1/turn/keys/"+keyID+"/credentials/generate-ice-servers", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "railpunch/0.1") // 기본 이름은 Cloudflare가 1010으로 막을 수 있다
	res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	if res.StatusCode/100 != 2 {
		return nil, fmt.Errorf("Cloudflare %d: %s", res.StatusCode, strings.TrimSpace(string(raw[:min(len(raw), 120)])))
	}
	var out struct {
		ICEServers json.RawMessage `json:"iceServers"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	var list []iceServer
	if json.Unmarshal(out.ICEServers, &list) != nil { // 옛 응답은 객체 하나
		var one iceServer
		if err := json.Unmarshal(out.ICEServers, &one); err != nil {
			return nil, err
		}
		list = []iceServer{one}
	}
	var keep []iceServer
	for _, s := range list {
		if s.Username == "" { // STUN은 이미 있다
			continue
		}
		var urls []string
		for _, u := range s.URLs {
			// 주소가 많으면 후보 모으기가 느려진다. 잘 뚫리는 셋만 쓴다: UDP 3478, UDP 443, TLS 443.
			if !(strings.HasPrefix(u, "turn:") && (strings.Contains(u, ":3478?transport=udp") || strings.Contains(u, ":443?transport=udp")) ||
				strings.HasPrefix(u, "turns:") && strings.Contains(u, ":443?transport=tcp")) {
				continue
			}
			urls = append(urls, u)
		}
		if len(urls) > 0 {
			s.URLs = urls
			keep = append(keep, s)
		}
	}
	if len(keep) == 0 {
		return nil, fmt.Errorf("TURN 주소가 없습니다")
	}
	return keep, nil
}

func pionICE(s []iceServer) []webrtc.ICEServer {
	out := make([]webrtc.ICEServer, 0, len(s))
	for _, x := range s {
		out = append(out, webrtc.ICEServer{URLs: x.URLs, Username: x.Username, Credential: x.Credential})
	}
	return out
}

func newTurnCache(state string) *turnCache {
	return &turnCache{path: filepath.Join(state, "turn.json")}
}

// 결제 확인 후 대기 중인 STUN 전용 결과나 이전 공식 자격을 다시 쓰지 않는다.
func (t *turnCache) resetOfficial() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.personal {
		return
	}
	t.clearLocked()
}

func (t *turnCache) clearLocked() {
	t.servers = nil
	t.until = time.Time{}
	t.failAt = time.Time{}
	t.short = false
}

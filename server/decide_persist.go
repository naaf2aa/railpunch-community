package main

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
)

// 서버를 바꿔 끼우는 동안 끝나지 않은 결정 훅(PreToolUse는 옛 서버, PostToolUse는 새 서버)을 잇는다(12/18 검토:
// 15:59:10 Bash pre → 15:59:59 교체 → 새 서버에서 턴 경계 → 16:02:25 옛 Bash post로 dead 오판).
// 저장은 고정 크기 digest만(원문 id·본문·결정 결과는 남기지 않는다). digest에 보관 프로세스 주소를 섞어,
// 같은 holder에 다시 붙은 세션만 맞는다. 복구로 새 프로세스를 띄우면(sock이 바뀌거나 revive) 버린다.
const (
	decidePendSaveMax = 64 // 세션 하나에 저장하는 미완료 digest 수(넘으면 오래된 것부터 버림)
	decidePendDigLen  = 32 // hex 길이(16바이트)
)

func decidePendDigest(sock, sessID, toolUseID string) string {
	h := sha256.Sum256([]byte("railpunch-decide-pend\x00" + sock + "\x00" + sessID + "\x00" + toolUseID))
	return hex.EncodeToString(h[:16])
}

// decidePendRecLocked: 저장할 digest 목록(오래된 것 → 최근). 지난 서버에서 이어받아 아직 짝이 안 맞은 것 + 이 서버의 미완료.
func (s *Session) decidePendRecLocked() []string {
	if s.sock == "" {
		return nil
	}
	out := append([]string(nil), s.decidePendHeld...)
	out = append(out, s.decidePendPrev...)
	if s.decidePendN > 0 {
		left := make(map[string]int, len(s.decidePend))
		for id, n := range s.decidePend {
			left[id] = n
		}
		var cur []string
		for i := len(s.decideOrder) - 1; i >= 0 && len(cur) < decidePendSaveMax; i-- { // 최근 것부터 남은 개수만큼
			if id := s.decideOrder[i]; left[id] > 0 {
				left[id]--
				cur = append(cur, decidePendDigest(s.sock, s.ID, id))
			}
		}
		slices.Reverse(cur)
		out = append(out, cur...)
	}
	if len(out) > decidePendSaveMax {
		out = out[len(out)-decidePendSaveMax:]
	}
	return out
}

// decidePendLoad: 파일에서 읽은 digest 중 모양이 맞는 것만 최대 decidePendSaveMax개(옛 파일은 비어 있다).
func decidePendLoad(in []string) []string {
	var out []string
	for _, d := range in {
		if len(d) != decidePendDigLen {
			continue
		}
		if _, err := hex.DecodeString(d); err != nil {
			continue
		}
		out = append(out, d)
	}
	if len(out) > decidePendSaveMax {
		out = out[len(out)-decidePendSaveMax:]
	}
	return out
}

// decidePendTakePrevLocked: 지난 서버에서 이어받은 digest 하나를 소비한다(한 번만). 맞는 것이 없으면 false.
func (s *Session) decidePendTakePrevLocked(toolUseID string) bool {
	if len(s.decidePendPrev) == 0 || s.sock == "" {
		return false
	}
	d := decidePendDigest(s.sock, s.ID, toolUseID)
	i := slices.Index(s.decidePendPrev, d)
	if i < 0 {
		return false
	}
	s.decidePendPrev = slices.Delete(s.decidePendPrev, i, i+1)
	return true
}

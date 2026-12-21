package main

import (
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// 브라우저가 만든 난수는 브라우저와 POST 본문에만 있다. 사용자가 자기 터미널로
// 옮기는 값은 SHA-256 지문이다. 주 토큰을 URL·명령행·터미널에 표시하지 않는다.
func approvePreview(dir string, input io.Reader) error {
	var hash string
	if _, err := fmt.Fscan(io.LimitReader(input, 128), &hash); err != nil {
		return err
	}
	// Windows PowerShell은 콘솔 입력 코드 페이지가 65001(chcp 65001 뒤)이면 파이프 앞에 UTF-8 BOM을 붙인다.
	// BOM은 지문 글자가 아니므로 맨 앞 하나만 떼고, 나머지는 그대로 64자리 hex 검사를 받는다.
	hash = strings.TrimPrefix(hash, "\ufeff")
	if b, err := hex.DecodeString(hash); err != nil || len(b) != 32 {
		return fmt.Errorf("%s", tr(hostApprovalLang(), "브라우저의 64자리 지문을 확인하세요"))
	}
	return writeFileAtomic(filepath.Join(dir, "browser-approval"), []byte(strings.ToLower(hash)), 0600)
}

func (s *Server) previewLogin(dir string) http.HandlerFunc {
	var mu sync.Mutex
	path := filepath.Join(dir, "browser-approval")
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		origin := r.Header.Get("Origin")
		if r.Context().Value(rtcAuthKey{}) != nil || origin != "http://"+r.Host || !s.origins[origin] || r.Header.Get("Content-Type") != "text/plain" {
			http.Error(w, "origin", 403)
			return
		}
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 48))
		if err != nil || !tokenRe.Match(b) {
			http.Error(w, "invalid", 400)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		fi, err := os.Lstat(path)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() != 64 || time.Since(fi.ModTime()) > 2*time.Minute || time.Since(fi.ModTime()) < 0 {
			http.Error(w, "approval required", 401)
			return
		}
		expected, err := os.ReadFile(path)
		if err != nil || subtle.ConstantTimeCompare(expected, []byte(webHash(string(b)))) != 1 || os.Remove(path) != nil {
			http.Error(w, "approval required", 401)
			return
		}
		writeJSON(w, map[string]string{"session": s.webs.issue(time.Now())})
	}
}

// 시험판의 새 기본 프로젝트는 보호 대상인 상태 폴더 밖에 둔다.
// 이미 등록한 프로젝트 경로는 loadRegistry가 그대로 유지한다.
func customDefaultDir(state string, preview bool) string {
	if preview {
		return filepath.Join(filepath.Dir(filepath.Clean(state)), "workspace-"+filepath.Base(state), "기본")
	}
	return filepath.Join(state, "기본")
}

// 브라우저를 연결하기 전이라 HTTP 요청 대신 호스트의 언어 설정을 따른다.
// Windows 승인 도구는 UI 언어를 RAILPUNCH_LANG으로 넘긴다.
func hostApprovalLang() string {
	for _, key := range []string{"RAILPUNCH_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		tag := strings.TrimSpace(os.Getenv(key))
		if tag == "" {
			continue
		}
		tag, _, _ = strings.Cut(tag, ".")
		tag, _, _ = strings.Cut(tag, "@")
		base, rest, _ := strings.Cut(strings.ReplaceAll(strings.ToLower(tag), "_", "-"), "-")
		if base == "zh" {
			part, _, _ := strings.Cut(rest, "-")
			switch part {
			case "tw", "hk", "mo", "hant":
				return "zh-Hant"
			default:
				return "zh-Hans"
			}
		}
		switch base {
		case "ko", "ja", "es", "fr":
			return base
		default:
			return "en"
		}
	}
	return "en"
}

package main

// 휴대폰 미리 보기용 산출물 파일 읽기(1.4.1, DESIGN-tone2).
//   GET /api/sessions/{id}/outputs/file?path=<세션 폴더 기준 상대 경로>
//   - 글(UTF-8 또는 BOM 있는 UTF-16, 512KB까지): 200 {text, name}
//   - 그림(png·jpg·gif·webp)·PDF(20MB까지): 200 원본 바이트, Content-Type은 확장자로 정한 값, nosniff, CSP sandbox
//   - HTML·SVG는 스크립트가 들 수 있어 원본으로 내지 않고 글로만({text}) — 화면은 글로 보인다
//   - 그 밖·상한 넘음·글 형식 아님: 200 {binary:true, name, size}
//   - &as=json(휴대폰 웹은 RTC라 JSON만 오감, 검토): 그림·PDF는 4MB까지 {data:<base64>, mime, name}, 넘으면 {binary:true}. 글은 위와 같다(mime 포함)
//   관문은 결과물 open과 같다: 이 Mac 화면이나 짝 맺은 기기만. id는 살아 있는 세션이나 보관 항목이고, path가 그 Outputs(kind file)에
//   똑같이 있어야 하며, resolveOutput(세션 폴더 밖·링크 탈출·민감 폴더 막음)을 지난 일반 파일만. 연 뒤 같은 파일인지 다시 본다(바꿔치기 막음).
//   감사 기록은 세션 번호·확장자·꼴만(경로 전체는 남기지 않는다).

import (
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	outTextMax = 512 << 10
	outRawMax  = 20 << 20
	outJSONMax = 4 << 20 // as=json 그림·PDF(base64로 늘어남)
)

var outRawTypes = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp", ".pdf": "application/pdf"}

func (s *Server) outputFile(w http.ResponseWriter, r *http.Request) {
	if a := actorOf(r); a != "mac" && !strings.HasPrefix(a, "device:") {
		jsonErr(w, 403, "열 수 없는 요청입니다")
		return
	}
	id, rel := r.PathValue("id"), r.URL.Query().Get("path")
	dir, outs, ok := s.outputsOf(id)
	if !ok {
		jsonErr(w, 404, "없는 세션입니다")
		return
	}
	if rel == "" || !hasFileOutput(outs, rel) {
		jsonErr(w, 404, "이 세션의 산출물 파일이 아닙니다")
		return
	}
	real, st, err := s.resolveOutput(dir, rel)
	switch {
	case err == errOutMissing:
		jsonErr(w, 404, err.Error())
		return
	case err != nil:
		jsonErr(w, 403, err.Error())
		return
	}
	if !st.Mode().IsRegular() {
		jsonErr(w, 403, "파일만 볼 수 있습니다")
		return
	}
	f, err := os.Open(real)
	if err != nil {
		jsonErr(w, 404, errOutMissing.Error())
		return
	}
	defer f.Close()
	if fst, err := f.Stat(); err != nil || !os.SameFile(st, fst) || !fst.Mode().IsRegular() {
		jsonErr(w, 403, errOutBlocked.Error()) // 확인과 열기 사이에 바뀜
		return
	}
	ext := strings.ToLower(filepath.Ext(real))
	name := filepath.Base(real)
	size := st.Size()
	how := "binary"
	defer func() { s.audit.log(actorOf(r), "output-file", id, ext+" "+how) }()
	asJSON := r.URL.Query().Get("as") == "json"
	if ct, raw := outRawTypes[ext]; raw && asJSON && size <= outJSONMax {
		b, err := io.ReadAll(io.LimitReader(f, outJSONMax+1))
		if err == nil && len(b) <= outJSONMax {
			how = "json"
			w.Header().Set("Cache-Control", "private, no-store")
			writeJSON(w, map[string]any{"data": base64.StdEncoding.EncodeToString(b), "mime": ct, "name": name})
			return
		}
	}
	if ct, raw := outRawTypes[ext]; raw && !asJSON && size <= outRawMax {
		how = "raw"
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		w.Header().Set("Cache-Control", "private, no-store")
		_, _ = io.Copy(w, io.LimitReader(f, outRawMax))
		return
	}
	if _, raw := outRawTypes[ext]; !raw && size <= outTextMax {
		b, err := io.ReadAll(io.LimitReader(f, outTextMax+1))
		if text, ok := previewText(b); err == nil && len(b) <= outTextMax && ok {
			how = "text"
			mime := "text/plain"
			switch ext {
			case ".md", ".markdown":
				mime = "text/markdown"
			case ".html", ".htm":
				mime = "text/html" // 글로만 낸다(원본으로 그리지 않음)
			case ".svg":
				mime = "image/svg+xml"
			case ".json":
				mime = "application/json"
			case ".csv":
				mime = "text/csv"
			}
			writeJSON(w, map[string]any{"text": text, "mime": mime, "name": name})
			return
		}
	}
	writeJSON(w, map[string]any{"binary": true, "name": name, "size": size})
}

package main

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"
)

// Windows Codex에는 Unix 셸이 없다. 훅 본문은 표준 입력, 인증은 환경 변수로만 받는다.
func nativeHook(mode string, input io.Reader, output io.Writer) error {
	target, err := url.Parse(os.Getenv("HATCH_HOOK_URL"))
	if err != nil || target.Scheme != "http" || (target.Hostname() != "127.0.0.1" && target.Hostname() != "localhost") || target.User != nil || target.RawQuery != "" || target.Fragment != "" || target.Port() == "" {
		return errors.New("invalid hook address")
	}
	timeout := 2 * time.Second
	switch mode {
	case "wait=1":
		timeout = 600 * time.Second
		target.RawQuery = mode
	case "decide=1":
		timeout = 330 * time.Second
		target.RawQuery = mode
	case "status=1": // Claude statusLine(Windows, hook_wincmd.go): 화면 출력 0바이트
		timeout = time.Second
		target.RawQuery = mode
		output = io.Discard
	case "event", "notify":
		output = io.Discard
	default:
		return errors.New("unknown hook")
	}
	body, err := io.ReadAll(io.LimitReader(input, (8<<20)+1))
	if err != nil || len(body) > 8<<20 {
		return errors.New("invalid body")
	}
	req, err := http.NewRequest("POST", target.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("HATCH_HOOK_TOKEN"))
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Transport: &http.Transport{}, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return errors.New("hook failed")
	}
	_, err = io.Copy(output, res.Body)
	return err
}

package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNativeHook(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "Bearer test" || string(b) != "한글" || r.Method != "POST" {
			t.Error("bad request")
		}
		if r.URL.Path == "/fail" {
			http.Error(w, "error", 500)
			return
		}
		io.WriteString(w, r.URL.RawQuery)
	}))
	defer srv.Close()
	t.Setenv("HATCH_HOOK_TOKEN", "test")
	t.Setenv("HATCH_HOOK_URL", srv.URL+"/api/hook/test")
	for _, mode := range []string{"wait=1", "decide=1", "event", "notify"} {
		var out strings.Builder
		err := nativeHook(mode, strings.NewReader("한글"), &out)
		want := mode
		if mode == "event" || mode == "notify" {
			want = ""
		}
		if err != nil || out.String() != want {
			t.Fatal(mode, err)
		}
	}
	for _, addr := range []string{srv.URL + "/fail", "http://example.org:80/", "http://localhost@outside:80/"} {
		t.Setenv("HATCH_HOOK_URL", addr)
		if nativeHook("decide=1", strings.NewReader("한글"), io.Discard) == nil {
			t.Fatal("expected failure")
		}
	}
}

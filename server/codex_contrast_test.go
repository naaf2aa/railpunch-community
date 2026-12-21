package main

import "testing"

func TestCodexContrast(t *testing.T) {
	const black = "\x1b[38;2;0;0;0m"
	const white = "\x1b[38;2;255;255;255m"
	for _, tc := range []struct{ sgr, ink string }{
		{"39;48;2;244;244;244", black},
		{"39;48;2;30;30;30", white},
		{"39;48;2;0;255;0", black},
		{"39;48;2;0;0;255", white},
		{"38;2;101;101;101;48;2;244;244;244", ""},
		{"39;49", ""}, {"39;48;5;244", ""},
		{"39;48;2;266;0;0", ""}, {"39;48;2;0;0;0;1", ""},
		{"39;48;2;1;2", ""}, {"39;48;2;;0;0", ""},
	} {
		head := "문자m\x1b[" + tc.sgr + "m"
		const end = "입력m\x1b[39m\x1b[49m\x1b[0m"
		raw := []byte(head + end + head + end)
		want := head + tc.ink + end + head + tc.ink + end
		for i := 0; i <= len(raw); i++ {
			got := appendCodexOutput(nil, raw[:i])
			sent := string(got)
			got = appendCodexOutput(got, raw[i:])
			if string(got) != want || string(got[:len(sent)]) != sent {
				t.Fatalf("%s split %d: %q", tc.sgr, i, got)
			}
		}
	}
}

func TestCodexContrastPump(t *testing.T) {
	const bg = "\x1b[39;48;2;244;244;244m"
	const text = "QA141 example\x1b[39m\x1b[49m\x1b[0m"
	for _, agent := range []string{"codex", "claude", "zsh", "ssh"} {
		s := &Session{ID: "QA-01", Agent: agent, term: &chunkTerm{chunks: [][]byte{
			[]byte(bg[:6]), []byte(bg[6:] + text),
		}}}
		s.pump()
		want := bg + text
		if agent == "codex" {
			want = bg + "\x1b[38;2;0;0;0m" + text
		}
		if string(s.buf) != want {
			t.Errorf("%s: %q", agent, s.buf)
		}
	}
}

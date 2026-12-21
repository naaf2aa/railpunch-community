package main

import "testing"

func TestAddArtifact(t *testing.T) {
	var l []string
	for _, u := range []string{
		"https://claude.ai/artifact/ExampleFixture00000", // 잘림(19자) → 버림
		"https://claude.ai/artifact/ExampleFixture00000000",
		"https://claude.ai/artifact/ExampleFix",
		"https://claude.ai/artifact/ExampleFixture00000000",
		"https://claude.ai/code/artifact/0b8f9c2e-1d3a-4c5b-9e7f-112233445566",
	} {
		l = addArtifact(l, u)
	}
	if len(l) != 2 || l[0] != "https://claude.ai/artifact/ExampleFixture00000000" {
		t.Fatalf("got %v", l)
	}
}

func TestReadFromPastEnd(t *testing.T) {
	s := &Session{buf: []byte("hello"), base: 0}
	data, end, _ := s.readFrom(560888) // 서버를 다시 켜기 전 위치
	if string(data) != "hello" || end != 5 {
		t.Fatalf("got %q %d", data, end)
	}
}

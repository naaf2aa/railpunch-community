package main

import "testing"

// withStateRoot: 이 시험 동안 상태 폴더를 dir로 바꾸고 한도 기록(limits.json)을 다시 읽게 한다. 끝나면 되돌린다.
// stateRoot는 atomic이라, 앞 시험이 남긴 고루틴이 읽는 중에 바꿔도 경쟁이 아니다.
func withStateRoot(t *testing.T, dir string) {
	t.Helper()
	old := getStateRoot()
	setStateRoot(dir)
	resetLimitsLoaded()
	t.Cleanup(func() {
		setStateRoot(old)
		resetLimitsLoaded()
	})
}

func resetLimitsLoaded() {
	limits.Lock()
	limits.loaded = false
	limits.Unlock()
}

package main

import (
	"log"
	"sync"
	"time"
)

// authFailureCount는 실패가 있는 분에 횟수만 한 줄 남긴다.
type authFailureCount struct {
	mu    sync.Mutex
	count uint64
}

func (a *authFailureCount) record() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.count++
	if a.count == 1 {
		time.AfterFunc(time.Minute, a.flush)
	}
}

func (a *authFailureCount) flush() {
	a.mu.Lock()
	count := a.count
	a.count = 0
	a.mu.Unlock()
	if count != 0 {
		log.Printf("인증 실패 %d번/분", count)
	}
}

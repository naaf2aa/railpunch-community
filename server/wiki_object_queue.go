package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	objectInterval    = 30 * time.Second
	objectBatchSize   = 5
	objectMaxFailures = 3
)

// 본문 없이 프로젝트와 제목, 대기 시각, 실패 횟수만 저장한다.
type objectJob struct {
	At       time.Time `json:"at"`
	Failures int       `json:"failures,omitempty"`
}

// 시각만 저장하던 대기열도 이어서 처리한다.
func (job *objectJob) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, &job.At)
	}
	type plain objectJob
	return json.Unmarshal(b, (*plain)(job))
}

// 묶음 중 재시도할 노트만 지정한다. 성공하거나 짧아서 생략한 노트는 제외한다.
type objectFailures struct {
	titles []string
	error
}

// 처리 중에는 디스크에 남겨 두고, 같은 제목의 새 요청은 다른 포인터로 구분한다.
type objectQueue struct {
	mu      sync.Mutex
	path    string
	pending map[string]map[string]*objectJob
}

func loadObjectQueue(state string) *objectQueue {
	q := &objectQueue{path: filepath.Join(state, "wiki-objects-pending.json"), pending: make(map[string]map[string]*objectJob)}
	if b, err := os.ReadFile(q.path); err == nil {
		var pending map[string]map[string]*objectJob
		if err := json.Unmarshal(b, &pending); err != nil {
			log.Printf("위키 정리 대기열 읽기 실패: %v", err)
		} else if pending != nil {
			q.pending = pending
		}
	} else if !os.IsNotExist(err) {
		log.Printf("위키 정리 대기열 읽기 실패: %v", err)
	}
	return q
}

func (q *objectQueue) saveLocked() {
	b, err := json.Marshal(q.pending)
	if err == nil {
		err = writeFileAtomic(q.path, b, 0600)
	}
	if err != nil {
		log.Printf("위키 정리 대기열 저장 실패: %v", err)
	}
}

// 쓰기·교체가 잠금을 놓은 뒤 호출한다. 전체 다시 정리도 한 번만 저장한다.
func (wk *Wiki) queueObjects(notes []WikiNote) int {
	if wk.onWrite == nil {
		return 0
	}
	var pending []WikiNote
	for _, note := range notes {
		if strings.HasPrefix(note.Title, objectDir+"/") || (wk.objectsOff != nil && wk.objectsOff(note.Project)) {
			continue
		}
		pending = append(pending, note)
	}
	if len(pending) > 0 {
		wk.onWrite(pending)
	}
	return len(pending)
}

func (q *objectQueue) enqueueAll(notes []WikiNote) {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := time.Now()
	for _, note := range notes {
		if q.pending[note.Project] == nil {
			q.pending[note.Project] = make(map[string]*objectJob)
		}
		q.pending[note.Project][note.Title] = &objectJob{At: now}
	}
	q.saveLocked()
}

func (s *Server) startObjects() {
	q := loadObjectQueue(s.state)
	s.wiki.onWrite = q.enqueueAll
	go func() {
		for {
			time.Sleep(objectInterval)
			q.drain(time.Now(), func(project string, titles []string) error {
				return s.objectify(project, titles, s.extractObjects)
			})
		}
	}()
}

// 가장 오래 기다린 노트의 프로젝트에서 한 묶음만 고른다.
// 덧붙이기와 등급 표시를 위해 쓴 직후 3초는 기다린다.
func (q *objectQueue) drain(now time.Time, run func(string, []string) error) {
	q.mu.Lock()
	cutoff := now.Add(-3 * time.Second)
	var project string
	var oldest *objectJob
	for p, notes := range q.pending {
		for _, job := range notes {
			if job != nil && !job.At.After(cutoff) && (oldest == nil || job.At.Before(oldest.At)) {
				project, oldest = p, job
			}
		}
	}
	if oldest == nil {
		q.mu.Unlock()
		return
	}
	pending := q.pending[project]
	var titles []string
	for title, job := range pending {
		if job != nil && !job.At.After(cutoff) {
			titles = append(titles, title)
		}
	}
	sort.Slice(titles, func(i, j int) bool { return pending[titles[i]].At.Before(pending[titles[j]].At) })
	titles = titles[:min(objectBatchSize, len(titles))]
	batch := make(map[string]*objectJob, len(titles))
	for _, title := range titles {
		batch[title] = pending[title]
	}
	q.mu.Unlock()

	err := run(project, titles)
	var retry []string
	if err != nil {
		retry = titles
		if failures, ok := err.(objectFailures); ok {
			retry = failures.titles
		}
		log.Printf("위키 오브젝트 %s %d건 실패: %v", project, len(retry), err)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for title, job := range batch {
		if pending[title] != job {
			continue
		}
		if slices.Contains(retry, title) {
			job.Failures++
			if job.Failures < objectMaxFailures {
				// 다른 노트가 먼저 처리되도록 대기열 뒤로 보낸다.
				job.At = now
				continue
			}
		}
		delete(pending, title)
	}
	if len(pending) == 0 {
		delete(q.pending, project)
	}
	q.saveLocked()
}

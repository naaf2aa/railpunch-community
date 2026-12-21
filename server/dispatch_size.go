package main

// 1.4.1.1 토큰 절약 묶음(PRODUCT.md 「1.4.1 다음 판」 ①·②와 12/14 사용자 결정 「검토 맡기기 단계 자동 고르기」).
//   - 작업 규모: 질문·확인·작은 고침(small)과 실제 작업(work). 디스패처 모델(LLM)만 판단하고, 판단이 없으면 work다.
//     small인 새 일에는 디스패처 응답에 lifetime once를 싣는다. 서버는 글만 보고 once나 단계를 정하지 않는다(총괄 결정, 감사 검토).
//     실제 작업은 지금처럼 결정 관문이 확인된 세션에 맡긴다(dispatch.go reuse 거르기).
//   - 대화 크기(convSize): railpunch_sessions가 보여 주는 값(완료 차례 수, 터미널 출력 바이트)과 대화 원문 토큰(context_meter.go)을 함께 본다.
//     같은 과제 계보 안에서 쉬는 세션이 여럿이면 작은 쪽을 고른다.
//   - 넘기기 권고: 대화 길이만 보고 단계(1 길어짐, 2 많이 길어짐)를 정한다. 단계마다 한 번만, 세션이 받는 다음 MCP 결과나 메시지 끝에 한 줄을 붙인다.
//   - 모델 단계: railpunch_review와 검토 역할(role)은 thorough, lifetime once는 fast, 그 밖은 각 에이전트 기본(model.go defaultTiers가 개발총괄 기본값과 같다).
//     model·effort를 하나라도 직접 주면 단계를 고르지 않는다. 매핑의 모델이 모델 목록에 없으면 에이전트 기본 모델로 연다.

import (
	"fmt"
	"regexp"
	"sync"
	"time"
)

const (
	sizeSmall = "small"
	sizeWork  = "work"
)

// reviewRole: 검토를 맡은 역할 이름인가(검토·리뷰·감사 담당/자, reviewer, auditor). 맡긴 글은 보지 않는다(감사 검토 ③).
var reviewRoleRe = regexp.MustCompile(`(?i)^\s*((검토|리뷰|감사)\s*(담당|자)|reviewer|auditor)\s*$`)

func reviewRole(role string) bool { return reviewRoleRe.MatchString(role) }

// requestTier: railpunch_request에서 model·effort를 비웠을 때 고를 단계. normal은 인자 없이(requestModel).
func requestTier(role string, once bool) string {
	switch {
	case reviewRole(role):
		return "thorough"
	case once:
		return "fast"
	}
	return "normal"
}

// requestModel: 세션이 맡기는 일(request·review·이지 줄)의 모델·강도. tier는 자동으로 고른 단계(빈 값이면 고르지 않음).
// 사람이나 세션이 model·effort를 직접 주면 그것이 이기고 tier는 버린다.
// 자동 단계의 모델이 모델 목록에 없으면 모델 없이(에이전트 기본) 연다.
func (s *Server) requestModel(agent, tier, model, effort string) (*ModelSel, error) {
	prefs, cat := s.loadDispatchPrefs(), s.loadModelCatalog()
	tiers := prefs.tiers()
	tierBy := ""
	if model != "" || effort != "" || !validTier(tier) || tier == "normal" { // 보통은 각 에이전트 기본(인자 없음)
		tier = ""
	} else if isAgentKind(agent) {
		tierBy = "auto"
		spec := tiers[agent][tier]
		if spec.Model != "" && cat.find(agent, spec.Model) == nil {
			spec.Model = ""
		}
		tiers[agent][tier] = spec
	}
	return resolveModel(agent, tier, tierBy, model, effort, tiers, cat, time.Now())
}

// convInfo: 대화 크기. Tokens는 지금 대화 원문의 맥락 토큰(압축 뒤 줄어듦), Compactions는 압축 횟수.
type convInfo struct {
	Turns       int
	OutBytes    int64
	Tokens      int64
	Compactions int
}

func (s *Server) convSize(x *Session, sn *Session) convInfo {
	c := convInfo{Turns: sn.TaskLife.Turns, OutBytes: sn.OutBytes}
	if x != nil {
		d := x.meter.read(sn)
		c.Tokens, c.Compactions = d.Tokens, d.Compactions
	}
	return c
}

// weight: 비교용 한 값(작을수록 짧은 대화). 토큰이 없으면(원문을 못 읽음) 출력 바이트를 대신 쓴다.
func (c convInfo) weight() int64 {
	w := c.Tokens + int64(c.Compactions)*contextTarget + int64(c.Turns)*2000
	if c.Tokens == 0 {
		w += c.OutBytes / 4
	}
	return w
}

// 넘기기 권고 기준(대화 길이만). 단계 1: 길어짐, 2: 많이 길어짐.
var (
	adviseTurns    = [3]int{0, 40, 80}
	adviseOutBytes = [3]int64{0, 6 << 20, 16 << 20}
	adviseTokens   = [3]int64{0, contextTarget * 6 / 10, contextTarget * 85 / 100}
	adviseCompacts = [3]int{0, 1, 2}
)

func (c convInfo) adviceStage() int {
	for st := 2; st >= 1; st-- {
		if c.Turns >= adviseTurns[st] || c.OutBytes >= adviseOutBytes[st] || c.Tokens >= adviseTokens[st] || c.Compactions >= adviseCompacts[st] {
			return st
		}
	}
	return 0
}

// adviceOKLocked: railpunch_handoff로 넘길 수 있는 세션인가(사람이 연 일반 세션, 또는 맡긴 일 1단계). 일회용은 넘기지 않는다.
func (x *Session) adviceOKLocked() bool {
	if !ordinaryAgent(x) || x.Ended || x.Exited || x.shelving || x.handoffPending || x.contextRequested || x.requestLife.Once {
		return false
	}
	return (x.ReplyTo == "" && x.Depth == 0) || (x.requestLife.Request && x.Depth == 1)
}

// handoffAdvice: 권할 단계가 아직 권하지 않았고 예약되지도 않은 단계면 붙일 한 줄을 돌려주고, 그 단계를 같은 잠금 안에서 예약한다(감사 검토 ③).
// 저장하는 handoff.Advised에는 실제로 전달이 끝난 단계만 담는다. 진행 중인 예약은 저장하지 않는 메모리 칸(adviceHeld)에 둬서,
// 예약 중에 서버가 다시 켜지면 예약은 사라지고 다음 기회에 다시 권한다(감사 검토 ④).
// 부르는 쪽은 done(true)(전달됨: Advised에 올리고 바로 저장) 또는 done(false)(못 붙임: 예약만 지움)를 꼭 한 번 부른다.
func (s *Server) handoffAdvice(x *Session) (string, func(delivered bool)) {
	none := func(bool) {}
	if x == nil {
		return "", none
	}
	x.mu.Lock()
	ok, done := x.adviceOKLocked(), x.adviceDoneLocked()
	x.mu.Unlock()
	if !ok || done >= 2 {
		return "", none
	}
	sn := x.snapshot()
	c := s.convSize(x, &sn) // 원문 읽기는 세션 잠금 밖에서
	st := c.adviceStage()
	x.mu.Lock()
	if st <= x.adviceDoneLocked() || !x.adviceOKLocked() {
		x.mu.Unlock()
		return "", none
	}
	if x.adviceHeld == nil {
		x.adviceHeld = map[int]bool{}
	}
	x.adviceHeld[st] = true
	x.mu.Unlock()
	how := "대화가 길어졌습니다"
	if st == 2 {
		how = "대화가 많이 길어졌습니다"
	}
	var once sync.Once
	finish := func(delivered bool) {
		once.Do(func() {
			x.mu.Lock()
			delete(x.adviceHeld, st)
			if delivered && st > x.handoff.Advised {
				x.handoff.Advised = st
			}
			x.mu.Unlock()
			if delivered {
				s.saveSoon()
			}
		})
	}
	return fmt.Sprintf("\n\n(Railpunch: %s(완료 %d회·압축 %d회). 지금 하던 일을 마치면 railpunch_handoff로 새 세션에 넘기기를 권합니다.)", how, c.Turns, c.Compactions), finish
}

// adviceDoneLocked: 전달이 끝났거나 예약 중인 가장 높은 단계(이보다 높은 단계만 새로 권한다).
func (x *Session) adviceDoneLocked() int {
	m := x.handoff.Advised
	for st := range x.adviceHeld {
		m = max(m, st)
	}
	return m
}

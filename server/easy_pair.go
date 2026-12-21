package main

// 이지 객실 「휴대폰 연결」(1.4.1, 사용자 「객실모드 설정은 추천대로」, 개발총괄 계약).
//   - 비서가 railpunch_status pair:true를 주면 대화에 {role:"system", code:"pair"} 줄을 남긴다. 화면은 그 자리에 QR 카드를 그리고
//     짝 번호·QR은 GET /api/rtc/pairing으로 직접 받는다. 대화 기록·비서 입력·서버 줄에는 짝 번호가 없다.
//   - GET /api/easy/assistant·today의 paired: Mac이 아닌 짝 기기가 하나라도 있나(카드는 false→true면 「연결됐습니다」).
//   - 짝 기기가 없으면 새 비서 첫 입력에 한 번 easyPairHint를 붙인다(easyState.PairHint).

const easyPairHint = "[Railpunch → 비서] 참고: 이 Mac에는 아직 짝 맺은 휴대폰이 없습니다. 이번 대화가 한 번 끝나면 휴대폰에서도 받아 볼지 railpunch_ask로 한 번만 물어보세요(고르면 railpunch_status pair: true). 다시 묻지 않습니다."

// easyPaired: Mac이 아닌 짝 기기(휴대폰·브라우저)가 있나. 잠금 순서 e.mu → rtc.mu(RTC는 이지 잠금을 잡지 않는다).
func (s *Server) easyPaired() bool {
	if s.rtc == nil {
		return false
	}
	s.rtc.mu.Lock()
	defer s.rtc.mu.Unlock()
	for _, d := range s.rtc.devices {
		if d.Kind != "mac" && !d.Pending { // Mac 승인 전 기기는 아직 연결되지 않은 것
			return true
		}
	}
	return false
}

func (s *Server) easyPhoneCount() int {
	if s.rtc == nil {
		return 0
	}
	s.rtc.mu.Lock()
	defer s.rtc.mu.Unlock()
	return s.rtc.phoneCountLocked()
}

// easyPairLocked: QR 카드 줄을 남긴다. 휴대폰이 이미 상한이면 남기지 않고 비서에게 안내 글을, 지금 대화의 마지막 pair 줄 뒤에
// 사람 말이 없으면(같은 카드가 떠 있음) 다시 남기지 않는다. e.mu 아래.
func (s *Server) easyPairLocked() (string, bool) {
	if s.easyPhoneCount() >= phonePairMax {
		return "휴대폰·브라우저가 이미 5대 연결돼 있어 카드를 띄우지 않았습니다. 쓰지 않는 기기를 지운 뒤 다시 하자고 안내하세요.", false
	}
	e := s.easy
	for i := len(e.items) - 1; i >= e.chatStartLocked(); i-- {
		it := e.items[i]
		if it.Role == "user" {
			break
		}
		if it.Role == "system" && it.Code == "pair" {
			return "휴대폰 연결 카드가 이미 떠 있습니다.", true
		}
	}
	e.addLocked(easyItem{Role: "system", Code: "pair"})
	return "휴대폰 연결 카드를 띄웠습니다. 짝 번호는 화면이 직접 보이니 말하지 마세요.", true
}

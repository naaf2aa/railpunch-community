// 판마다 켜고 끄는 기능 스위치(빌드 상수). node 시험이 읽어서 확장자 없는 import를 두지 않는다.

/** 이지 모드(처음 묻기·설정 「모드」 줄·아침 브리핑 설정·대시보드 위 이지|일반 seg·이지 화면·이지 시트).
 *  1.4.0(12/26)은 이지 모드 없이 낸다(사용자 12/13 04시 「이지 모드는 1.4.1로」). next-beta(1.4.1 줄)에서 켬(사용자 12/13 「지금 켜자」).
 *  켜도 지금 쓰는 사람의 화면은 그대로다: 기본은 일반(modeOf), 처음 묻기는 휴대폰 웹에서 새로 짝을 맺을 때만(wantModeAsk).
 *  꺼져 있으면 rp.mode=easy가 저장된 기기도 일반 화면이고(modeOf), ⌥Space 창이 앱에 보내는 mode도 늘 "normal"이다. rp.mode·rp.modeAsked 값은 지우지 않는다.
 *  메뉴바 앱(mac API.swift)·iOS도 같은 뜻의 스위치 Feature.easyEnabled로 이지 길을 막는다(검토·검토) */
export const EASY_ENABLED = true

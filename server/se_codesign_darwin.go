//go:build darwin && cgo

package main

// Secure Enclave 도우미 서명 확인(1.3.0 ⑧). 이 서버가 팀 서명(배포판)이면 도우미도 같은 팀 Developer ID +
// identifier ch.railpun.app.se 여야 띄운다. 서버가 ad hoc(개발판)이면 팀이 없어 파일 검사(seCheckHelperFile)만 한다.

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>
#include <stdlib.h>
#include <string.h>

// rpTeamOf: 정적 코드의 팀 ID를 buf에. 없으면(ad hoc) 빈 문자열. 실패면 0이 아닌 값.
static int rpTeamOf(SecStaticCodeRef sc, char *buf, int n) {
	CFDictionaryRef info = NULL;
	buf[0] = 0;
	if (SecCodeCopySigningInformation(sc, kSecCSSigningInformation, &info) != errSecSuccess || info == NULL) {
		return 1;
	}
	CFStringRef t = CFDictionaryGetValue(info, kSecCodeInfoTeamIdentifier);
	if (t != NULL && !CFStringGetCString(t, buf, n, kCFStringEncodingUTF8)) {
		CFRelease(info);
		return 1;
	}
	CFRelease(info);
	return 0;
}

static int rpTeamSelf(char *buf, int n) {
	SecCodeRef me = NULL;
	SecStaticCodeRef sc = NULL;
	if (SecCodeCopySelf(kSecCSDefaultFlags, &me) != errSecSuccess) return 1;
	OSStatus st = SecCodeCopyStaticCode(me, kSecCSDefaultFlags, &sc);
	CFRelease(me);
	if (st != errSecSuccess) return 1;
	int r = rpTeamOf(sc, buf, n);
	CFRelease(sc);
	return r;
}

// rpCheckPath: path가 req를 만족하는 유효한 서명인가. 0이면 통과.
static int rpCheckPath(const char *path, const char *req) {
	CFURLRef u = CFURLCreateFromFileSystemRepresentation(NULL, (const UInt8 *)path, strlen(path), false);
	if (u == NULL) return 1;
	SecStaticCodeRef sc = NULL;
	OSStatus st = SecStaticCodeCreateWithPath(u, kSecCSDefaultFlags, &sc);
	CFRelease(u);
	if (st != errSecSuccess) return 1;
	CFStringRef rs = CFStringCreateWithCString(NULL, req, kCFStringEncodingUTF8);
	SecRequirementRef r = NULL;
	st = SecRequirementCreateWithString(rs, kSecCSDefaultFlags, &r);
	CFRelease(rs);
	if (st != errSecSuccess) { CFRelease(sc); return 1; }
	st = SecStaticCodeCheckValidity(sc, kSecCSCheckAllArchitectures | kSecCSStrictValidate, r);
	CFRelease(r);
	CFRelease(sc);
	return st == errSecSuccess ? 0 : 1;
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

var seSelfTeamFn = seSelfTeam // 시험에서 바꿔 끼운다

func seSelfTeam() (string, error) {
	buf := make([]byte, 64)
	if C.rpTeamSelf((*C.char)(unsafe.Pointer(&buf[0])), C.int(len(buf))) != 0 {
		return "", errors.New("서버 서명 정보를 읽지 못했습니다")
	}
	return C.GoString((*C.char)(unsafe.Pointer(&buf[0]))), nil
}

// seCheckHelperSig: 서버가 팀 서명이면 도우미도 같은 팀·같은 identifier여야 한다.
func seCheckHelperSig(path string) error {
	team, err := seSelfTeamFn()
	if err != nil {
		return err
	}
	if team == "" { // 개발판(ad hoc): 파일 검사만
		return nil
	}
	if !seTeamRe.MatchString(team) {
		return errors.New("팀 ID 모양이 아닙니다")
	}
	return seCheckReq(path, seHelperReq(team))
}

func seCheckReq(path, req string) error {
	cp, cr := C.CString(path), C.CString(req)
	defer C.free(unsafe.Pointer(cp))
	defer C.free(unsafe.Pointer(cr))
	if C.rpCheckPath(cp, cr) != 0 {
		return errors.New("Secure Enclave 도우미 서명이 맞지 않습니다")
	}
	return nil
}

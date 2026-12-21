//go:build darwin && cgo

package main

// 위키 열쇠 키체인(1.2.0 ⑨). /usr/bin/security 대신 Security 프레임워크(SecItem*)를 직접 부른다.
//   - 열쇠 값이 명령줄(ps)에 나오지 않는다.
//   - 항목을 만든 실행 파일(이 서버)만 묻지 않고 읽는다(키체인 기본 ACL = 만든 앱).
//     옛 항목은 security가 만든 것이라 security를 믿었고, 이 Mac의 어느 프로세스든 `security … -w`로 꺼낼 수 있었다.
//   - 서버를 새로 빌드해 서명이 바뀌면 macOS가 한 번 묻는다. 「거부」면 errKCDenied(새 열쇠를 만들지 않는다).

/*
#cgo CFLAGS: -Wno-deprecated-declarations
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>
#include <stdlib.h>
#include <string.h>

static CFStringRef rpStr(const char *s) {
	return CFStringCreateWithCString(NULL, s, kCFStringEncodingUTF8);
}

// rpBase: 종류·서비스·계정. kc가 비어 있지 않으면 그 키체인 파일만 본다(시험용).
static CFMutableDictionaryRef rpBase(const char *svc, const char *acct, const char *kc, int forAdd, OSStatus *st) {
	CFMutableDictionaryRef q = CFDictionaryCreateMutable(NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFDictionarySetValue(q, kSecClass, kSecClassGenericPassword);
	CFStringRef s = rpStr(svc), a = rpStr(acct);
	CFDictionarySetValue(q, kSecAttrService, s);
	CFDictionarySetValue(q, kSecAttrAccount, a);
	CFRelease(s);
	CFRelease(a);
	*st = errSecSuccess;
	if (kc[0]) {
		SecKeychainRef ref = NULL;
		*st = SecKeychainOpen(kc, &ref);
		if (*st != errSecSuccess) {
			return q;
		}
		if (forAdd) {
			CFDictionarySetValue(q, kSecUseKeychain, ref);
		} else {
			CFArrayRef list = CFArrayCreate(NULL, (const void **)&ref, 1, &kCFTypeArrayCallBacks);
			CFDictionarySetValue(q, kSecMatchSearchList, list);
			CFRelease(list);
		}
		CFRelease(ref);
	}
	return q;
}

static OSStatus rpGet(const char *svc, const char *acct, const char *kc, void **out, long *n) {
	OSStatus st;
	CFMutableDictionaryRef q = rpBase(svc, acct, kc, 0, &st);
	if (st != errSecSuccess) {
		CFRelease(q);
		return st;
	}
	CFDictionarySetValue(q, kSecReturnData, kCFBooleanTrue);
	CFDictionarySetValue(q, kSecMatchLimit, kSecMatchLimitOne);
	CFTypeRef res = NULL;
	st = SecItemCopyMatching(q, &res);
	CFRelease(q);
	if (st != errSecSuccess) {
		return st;
	}
	CFDataRef d = (CFDataRef)res;
	*n = CFDataGetLength(d);
	*out = malloc(*n > 0 ? *n : 1);
	memcpy(*out, CFDataGetBytePtr(d), *n);
	CFRelease(res);
	return errSecSuccess;
}

static OSStatus rpPut(const char *svc, const char *acct, const char *label, const char *kc, const void *data, long n) {
	OSStatus st;
	CFDataRef d = CFDataCreate(NULL, data, n);
	CFMutableDictionaryRef q = rpBase(svc, acct, kc, 1, &st);
	if (st == errSecSuccess) {
		CFStringRef l = rpStr(label);
		CFDictionarySetValue(q, kSecAttrLabel, l);
		CFRelease(l);
		CFDictionarySetValue(q, kSecValueData, d);
		st = SecItemAdd(q, NULL);
	}
	CFRelease(q);
	if (st == errSecDuplicateItem) {
		CFMutableDictionaryRef f = rpBase(svc, acct, kc, 0, &st);
		if (st == errSecSuccess) {
			CFMutableDictionaryRef u = CFDictionaryCreateMutable(NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
			CFDictionarySetValue(u, kSecValueData, d);
			st = SecItemUpdate(f, u);
			CFRelease(u);
		}
		CFRelease(f);
	}
	CFRelease(d);
	return st;
}

static OSStatus rpDel(const char *svc, const char *acct, const char *kc) {
	OSStatus st;
	CFMutableDictionaryRef q = rpBase(svc, acct, kc, 0, &st);
	if (st == errSecSuccess) {
		st = SecItemDelete(q);
	}
	CFRelease(q);
	return st;
}
*/
import "C"

import (
	"fmt"
	"unsafe"
)

const kcAvailable = true

// kcErr: OSStatus를 세 갈래로. 「없음」만 새로 만들 수 있고, 「거부」는 사용자가 허락해야 풀린다.
func kcErr(st C.OSStatus) error {
	switch st {
	case C.errSecSuccess:
		return nil
	case C.errSecItemNotFound:
		return errKCNotFound
	case C.errSecAuthFailed, C.errSecUserCanceled, C.errSecInteractionNotAllowed:
		return errKCDenied
	}
	return fmt.Errorf("키체인 오류 %d", int(st))
}

func kcGetC(svc, acct string) ([]byte, error) {
	cs, ca, ck := C.CString(svc), C.CString(acct), C.CString(kcPath)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(ca))
	defer C.free(unsafe.Pointer(ck))
	var out unsafe.Pointer
	var n C.long
	if err := kcErr(C.rpGet(cs, ca, ck, &out, &n)); err != nil {
		return nil, err
	}
	defer C.free(out)
	return C.GoBytes(out, C.int(n)), nil
}

func kcPutC(svc, acct, label string, data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("빈 값")
	}
	cs, ca, cl, ck := C.CString(svc), C.CString(acct), C.CString(label), C.CString(kcPath)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(ca))
	defer C.free(unsafe.Pointer(cl))
	defer C.free(unsafe.Pointer(ck))
	p := C.CBytes(data)
	defer C.free(p)
	return kcErr(C.rpPut(cs, ca, cl, ck, p, C.long(len(data))))
}

func kcDelC(svc, acct string) error {
	cs, ca, ck := C.CString(svc), C.CString(acct), C.CString(kcPath)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(ca))
	defer C.free(unsafe.Pointer(ck))
	return kcErr(C.rpDel(cs, ca, ck))
}

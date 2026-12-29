package main

/*
#cgo CFLAGS: -Wno-deprecated-declarations
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <stdlib.h>
#include <Security/Security.h>

static CFStringRef cm_text(const char *s) {
	return CFStringCreateWithCString(NULL, s, kCFStringEncodingUTF8);
}

static CFMutableDictionaryRef cm_item(const char *service, const char *account) {
	CFMutableDictionaryRef q = CFDictionaryCreateMutable(NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFStringRef s = cm_text(service), a = cm_text(account);
	CFDictionarySetValue(q, kSecClass, kSecClassGenericPassword);
	CFDictionarySetValue(q, kSecAttrService, s);
	CFDictionarySetValue(q, kSecAttrAccount, a);
	CFRelease(s);
	CFRelease(a);
	return q;
}

static OSStatus cm_quiet(void) {
	return SecKeychainSetUserInteractionAllowed(false);
}

static OSStatus cm_add(const char *service, const char *account, const char *label, const void *value, long size) {
	SecTrustedApplicationRef self = NULL;
	OSStatus r = SecTrustedApplicationCreateFromPath(NULL, &self);
	if (r != errSecSuccess) {
		return r;
	}
	CFStringRef l = cm_text(label);
	CFArrayRef apps = CFArrayCreate(NULL, (const void **)&self, 1, &kCFTypeArrayCallBacks);
	SecAccessRef access = NULL;
	r = SecAccessCreate(l, apps, &access);
	if (r == errSecSuccess) {
		CFMutableDictionaryRef q = cm_item(service, account);
		CFDataRef data = CFDataCreate(NULL, value, size);
		CFDictionarySetValue(q, kSecAttrLabel, l);
		CFDictionarySetValue(q, kSecAttrAccess, access);
		CFDictionarySetValue(q, kSecValueData, data);
		r = SecItemAdd(q, NULL);
		CFRelease(data);
		CFRelease(q);
		CFRelease(access);
	}
	CFRelease(apps);
	CFRelease(l);
	CFRelease(self);
	return r;
}

static OSStatus cm_read(const char *service, const char *account, void **value, long *size) {
	CFMutableDictionaryRef q = cm_item(service, account);
	CFDictionarySetValue(q, kSecReturnData, kCFBooleanTrue);
	CFTypeRef out = NULL;
	OSStatus r = SecItemCopyMatching(q, &out);
	CFRelease(q);
	if (r != errSecSuccess) {
		return r;
	}
	*size = CFDataGetLength(out);
	*value = malloc(*size + 1);
	memcpy(*value, CFDataGetBytePtr(out), *size);
	CFRelease(out);
	return r;
}

static OSStatus cm_delete(const char *service, const char *account) {
	CFMutableDictionaryRef q = cm_item(service, account);
	OSStatus r = SecItemDelete(q);
	CFRelease(q);
	return r;
}

static int cm_signed_by_team(void) {
	SecCodeRef code = NULL;
	SecStaticCodeRef file = NULL;
	CFDictionaryRef info = NULL;
	int found = 0;
	if (SecCodeCopySelf(kSecCSDefaultFlags, &code) == errSecSuccess && SecCodeCopyStaticCode(code, kSecCSDefaultFlags, &file) == errSecSuccess && SecCodeCopySigningInformation(file, kSecCSSigningInformation, &info) == errSecSuccess) {
		CFStringRef team = CFDictionaryGetValue(info, kSecCodeInfoTeamIdentifier);
		found = team != NULL && CFStringGetLength(team) > 0;
	}
	if (info) CFRelease(info);
	if (file) CFRelease(file);
	if (code) CFRelease(code);
	return found;
}
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"unsafe"
)

const (
	keyLabel = "Clubmate signing key"

	statusOK        = C.errSecSuccess
	statusMissing   = C.errSecItemNotFound
	statusDuplicate = C.errSecDuplicateItem
	statusNoDialog  = C.errSecInteractionNotAllowed
	statusRefused   = C.errSecAuthFailed
)

var errUnsigned = errors.New("signing keys need a signed build")

type keyStore struct {
	service string
	quiet   func() C.OSStatus
}

func newKeyStore(values valueStore) valueStore {
	k, ok := values.(keychainStore)
	switch {
	case !ok:
		return values
	case C.cm_signed_by_team() == 0:
		return noStore{err: errUnsigned}
	}
	return keyStore{service: k.service, quiet: sync.OnceValue(func() C.OSStatus { return C.cm_quiet() })}
}

func (k keyStore) load(ctx context.Context, name string) ([]byte, error) {
	var out []byte
	err := k.run(ctx, "read", name, func(service, account *C.char) C.OSStatus {
		var value unsafe.Pointer
		var size C.long
		r := C.cm_read(service, account, &value, &size)
		if r == statusOK {
			out = C.GoBytes(value, C.int(size))
			C.free(value)
		}
		return r
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (k keyStore) save(ctx context.Context, name string, v []byte) error {
	return k.run(ctx, "save", name, func(service, account *C.char) C.OSStatus {
		label, value := C.CString(keyLabel), C.CBytes(v)
		defer C.free(unsafe.Pointer(label))
		defer C.free(value)
		r := C.cm_add(service, account, label, value, C.long(len(v)))
		if r == statusDuplicate && C.cm_delete(service, account) == statusOK {
			r = C.cm_add(service, account, label, value, C.long(len(v)))
		}
		return r
	})
}

func (k keyStore) remove(ctx context.Context, name string) error {
	err := k.run(ctx, "remove", name, func(service, account *C.char) C.OSStatus { return C.cm_delete(service, account) })
	if errors.Is(err, errNoValue) {
		return nil
	}
	return err
}

func (k keyStore) run(ctx context.Context, what, name string, call func(service, account *C.char) C.OSStatus) error {
	ctx, cancel := context.WithTimeout(ctx, securityTimeout)
	defer cancel()
	done := make(chan C.OSStatus, 1)
	go func() {
		if r := k.quiet(); r != statusOK {
			done <- r
			return
		}
		service, account := C.CString(k.service), C.CString(name)
		defer C.free(unsafe.Pointer(service))
		defer C.free(unsafe.Pointer(account))
		done <- call(service, account)
	}()
	select {
	case <-ctx.Done():
		return storeError{fmt.Sprintf("the Keychain did not %s the key in time", what)}
	case r := <-done:
		switch r {
		case statusOK:
			return nil
		case statusMissing:
			return errNoValue
		case statusNoDialog, statusRefused:
			return storeError{fmt.Sprintf("the Keychain did not let this build %s the key: unlock the Keychain, or use the build that made the key", what)}
		}
		return storeError{fmt.Sprintf("the Keychain did not %s the key (%d)", what, r)}
	}
}
func platformStore() valueStore { return nil }

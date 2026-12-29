package main

import (
	"encoding/base64"
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

// Token 至少用 DPAPI 加密后落盘，config.yaml 里不出现明文。
// 前缀 dpapi: 表示已加密；无前缀则视为用户手工写入的明文，原样使用。

const (
	tokenPrefix              = "dpapi:"
	cryptProtectUIForbidden  = 0x1
	cryptProtectLocalMachine = 0x4
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

var (
	crypt32            = syscall.NewLazyDLL("crypt32.dll")
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	procCryptProtect   = crypt32.NewProc("CryptProtectData")
	procCryptUnprotect = crypt32.NewProc("CryptUnprotectData")
	procLocalFree      = kernel32.NewProc("LocalFree")
)

func blobFromBytes(b []byte) (*dataBlob, func()) {
	if len(b) == 0 {
		return &dataBlob{}, func() {}
	}
	buf := make([]byte, len(b))
	copy(buf, b)
	return &dataBlob{cbData: uint32(len(buf)), pbData: &buf[0]}, func() {}
}

func blobBytes(b *dataBlob) []byte {
	if b.cbData == 0 || b.pbData == nil {
		return nil
	}
	out := make([]byte, b.cbData)
	copy(out, unsafe.Slice(b.pbData, b.cbData))
	return out
}

func dpapiProtect(plain []byte) ([]byte, error) {
	in, _ := blobFromBytes(plain)
	var out dataBlob
	r, _, err := procCryptProtect.Call(
		uintptr(unsafe.Pointer(in)), 0, 0, 0, 0,
		uintptr(cryptProtectUIForbidden|cryptProtectLocalMachine),
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return nil, fmt.Errorf("CryptProtectData: %w", err)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	return blobBytes(&out), nil
}

func dpapiUnprotect(enc []byte) ([]byte, error) {
	in, _ := blobFromBytes(enc)
	var out dataBlob
	r, _, err := procCryptUnprotect.Call(
		uintptr(unsafe.Pointer(in)), 0, 0, 0, 0,
		uintptr(cryptProtectUIForbidden|cryptProtectLocalMachine),
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return nil, fmt.Errorf("CryptUnprotectData: %w", err)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	return blobBytes(&out), nil
}

// EncryptToken 把明文 token 变成 "dpapi:<base64>"；空串原样返回。
func EncryptToken(token string) (string, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "", nil
	}
	if strings.HasPrefix(token, tokenPrefix) {
		return token, nil
	}
	enc, err := dpapiProtect([]byte(token))
	if err != nil {
		return "", err
	}
	return tokenPrefix + base64.StdEncoding.EncodeToString(enc), nil
}

// DecryptToken 解密 "dpapi:..."；解析失败或机器/用户不匹配时返回空串。
func DecryptToken(stored string) string {
	stored = strings.TrimSpace(stored)
	if stored == "" {
		return ""
	}
	if !strings.HasPrefix(stored, tokenPrefix) {
		return stored
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, tokenPrefix))
	if err != nil {
		return ""
	}
	plain, err := dpapiUnprotect(raw)
	if err != nil {
		return ""
	}
	return string(plain)
}

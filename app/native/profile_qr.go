package native

/*
#include "native.h"
#include <stdlib.h>
*/
import "C"

import (
	_ "embed"
	"fmt"
	"strings"

	"github.com/skip2/go-qrcode"
)

//go:embed THIRD_PARTY_NOTICES.txt
var thirdPartyNotices string

// ThirdPartyNotices 回傳內嵌於 Windows 執行檔之第三方授權聲明。
func ThirdPartyNotices() string {
	return thirdPartyNotices
}

// BuildQRMatrix 產生純黑白模組矩陣字串（'1'=黑、'0'=白），供原生 Win32 GDI 繪製清晰 QR Code。
func BuildQRMatrix(payload string) (string, int, error) {
	q, err := qrcode.New(payload, qrcode.Medium)
	if err != nil {
		return "", 0, fmt.Errorf("QR Code 產生失敗：%w", err)
	}
	bm := q.Bitmap()
	n := len(bm)
	if n == 0 {
		return "", 0, fmt.Errorf("QR Code 矩陣為空")
	}
	var sb strings.Builder
	sb.Grow(n * n)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if bm[y][x] {
				sb.WriteByte('1')
			} else {
				sb.WriteByte('0')
			}
		}
	}
	return sb.String(), n, nil
}

// ShowQR 顯示 Windows 原生 QR Code 分享視窗。
func ShowQR(matrix string, size int, summary string) {
	m, fm := str(matrix)
	defer fm()
	s, fs := str(summary)
	defer fs()
	C.ND_ShowQR(m, C.int(size), s)
}

// Confirm 顯示原生確認對話框，回傳使用者是否點選「是」。
func Confirm(title, message string) bool {
	t, ft := str(title)
	defer ft()
	m, fm := str(message)
	defer fm()
	return C.ND_Confirm(t, m) != 0
}

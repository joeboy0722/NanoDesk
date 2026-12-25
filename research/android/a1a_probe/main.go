package main

/*
#include <stdint.h>
*/
import "C"

import (
	"kvm/app/ndlink"
	"kvm/core/auth"
	"kvm/core/protocol"
	"kvm/core/relay"
)

//export ND_ProbeVersion
func ND_ProbeVersion() C.int {
	return C.int(protocol.Version)
}

//export ND_ProbeAdd
func ND_ProbeAdd(a, b C.int) C.int {
	return a + b
}

//export ND_ProbeCoreInit
func ND_ProbeCoreInit() C.int {
	// 驗證 protocol, auth, relay, ndlink 皆可編入且無平台編譯錯誤
	_ = auth.RoleStandard
	_ = relay.MaxPayload
	_ = ndlink.SignalPayload{}
	return C.int(protocol.Version)
}

func main() {}

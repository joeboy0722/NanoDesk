module nanodesk_a1a_probe

go 1.25.6

require kvm v0.0.0

require (
	github.com/gorilla/websocket v1.5.3 // indirect
	golang.org/x/time v0.15.0 // indirect
)

replace kvm => ../../..

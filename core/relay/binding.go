package relay

import (
	"encoding/binary"
	"hash/crc32"
	"net"
	"time"
)

const (
	stunHeaderSize      = 20
	stunMagicCookie     = 0x2112A442
	stunBindingRequest  = 0x0001
	stunBindingResponse = 0x0101
	stunAttrXORMapped   = 0x0020
	stunAttrFingerprint = 0x8028
	stunFingerprintXOR  = 0x5354554E
)

type bindingPermission struct{ allow func(net.Addr) bool }

func (e *Endpoint) SetBindingPermission(allow func(net.Addr) bool) {
	if allow == nil {
		e.bindingPermission.Store(nil)
		return
	}
	e.bindingPermission.Store(&bindingPermission{allow})
}

// Binding requests share the configured UDP endpoint. They are accepted only
// from addresses belonging to live signaling sessions and have a bounded rate.
func (e *Endpoint) handleBinding(data []byte, address net.Addr) bool {
	if len(data) < stunHeaderSize || data[0]&0xC0 != 0 {
		return false
	}
	if binary.BigEndian.Uint32(data[4:8]) != stunMagicCookie {
		return false
	}
	msgLen := int(binary.BigEndian.Uint16(data[2:4]))
	if msgLen%4 != 0 || stunHeaderSize+msgLen != len(data) {
		return false
	}
	permission := e.bindingPermission.Load()
	if permission == nil || !permission.allow(address) || !e.bindingRate.AllowN(time.Now(), 1) {
		return true
	}
	if binary.BigEndian.Uint16(data[0:2]) != stunBindingRequest {
		return true
	}
	udp, ok := address.(*net.UDPAddr)
	if !ok {
		return true
	}
	response := buildSTUNBindingSuccess(data[8:20], udp)
	if len(response) == 0 {
		return true
	}
	e.conn.SetWriteDeadline(time.Now().Add(time.Second))
	n, err := e.conn.WriteTo(response, address)
	if n > 0 {
		e.traffic.sent.Add(uint64(n))
		e.traffic.record(n)
	}
	if err != nil {
		e.traffic.dropped.Add(1)
	}
	return true
}

// buildSTUNBindingSuccess 依照 RFC 5389 產生含 XOR-MAPPED-ADDRESS 與 FINGERPRINT 的 Binding Response。
func buildSTUNBindingSuccess(txID []byte, udp *net.UDPAddr) []byte {
	var ipBytes []byte
	var family byte
	if v4 := udp.IP.To4(); v4 != nil {
		family = 0x01
		ipBytes = v4
	} else if v6 := udp.IP.To16(); v6 != nil {
		family = 0x02
		ipBytes = v6
	} else {
		return nil
	}

	xorValLen := 4 + len(ipBytes)
	xorAttrLen := 4 + xorValLen
	fpAttrLen := 8
	bodyLen := xorAttrLen + fpAttrLen

	buf := make([]byte, stunHeaderSize+bodyLen)
	binary.BigEndian.PutUint16(buf[0:2], stunBindingResponse)
	binary.BigEndian.PutUint16(buf[2:4], uint16(bodyLen))
	binary.BigEndian.PutUint32(buf[4:8], stunMagicCookie)
	copy(buf[8:20], txID)

	// XOR-MAPPED-ADDRESS
	off := stunHeaderSize
	binary.BigEndian.PutUint16(buf[off:off+2], stunAttrXORMapped)
	binary.BigEndian.PutUint16(buf[off+2:off+4], uint16(xorValLen))
	buf[off+4] = 0
	buf[off+5] = family
	binary.BigEndian.PutUint16(buf[off+6:off+8], uint16(udp.Port)^uint16(stunMagicCookie>>16))
	for i := 0; i < len(ipBytes); i++ {
		buf[off+8+i] = ipBytes[i] ^ buf[4+i]
	}

	// FINGERPRINT (CRC-32 over message up to this attribute, XOR 0x5354554E)
	fpOff := off + xorAttrLen
	binary.BigEndian.PutUint16(buf[fpOff:fpOff+2], stunAttrFingerprint)
	binary.BigEndian.PutUint16(buf[fpOff+2:fpOff+4], 4)
	crc := crc32.ChecksumIEEE(buf[:fpOff]) ^ stunFingerprintXOR
	binary.BigEndian.PutUint32(buf[fpOff+4:fpOff+8], crc)
	return buf
}

func (p *Pool) SetBindingPermission(allow func(net.Addr) bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.bindingPermission = allow
	for _, socket := range p.sockets {
		socket.endpoint.SetBindingPermission(allow)
	}
}

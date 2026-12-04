package ndlink

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"sync"
	"sync/atomic"
)

const (
	wireHeaderSize = 9 // 8 bytes seq + 1 byte kind
	gcmTagSize     = 16
	maxWirePacket  = 1280
)

var (
	errInvalidPacket = errors.New("無效的加密封包")
	errReplayPacket  = errors.New("重放或過期的封包")
	errNotReady      = errors.New("加密通道尚未完成金鑰交換")
)

// replayWindow 提供 2048-bit 滑動視窗以防止重放攻擊並容許大關鍵幀 UDP 亂序。
type replayWindow struct {
	mu      sync.Mutex
	seen    bool
	highest uint64
	bitmap  [32]uint64
}

func (w *replayWindow) check(seq uint64) bool {
	if seq == 0 {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.seen {
		return true
	}
	if seq > w.highest {
		return true
	}
	diff := w.highest - seq
	if diff >= 2048 {
		return false
	}
	word := int(diff / 64)
	mask := uint64(1) << (diff % 64)
	return w.bitmap[word]&mask == 0
}

func (w *replayWindow) accept(seq uint64) bool {
	if seq == 0 {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.seen {
		w.seen = true
		w.highest = seq
		w.bitmap[0] = 1
		return true
	}
	if seq > w.highest {
		shift := seq - w.highest
		if shift >= 2048 {
			w.bitmap = [32]uint64{}
		} else {
			wordShift := int(shift / 64)
			bitShift := uint(shift % 64)
			if wordShift > 0 {
				for i := 31; i >= wordShift; i-- {
					w.bitmap[i] = w.bitmap[i-wordShift]
				}
				for i := 0; i < wordShift; i++ {
					w.bitmap[i] = 0
				}
			}
			if bitShift > 0 {
				for i := 31; i > 0; i-- {
					w.bitmap[i] = (w.bitmap[i] << bitShift) | (w.bitmap[i-1] >> (64 - bitShift))
				}
				w.bitmap[0] <<= bitShift
			}
		}
		w.bitmap[0] |= 1
		w.highest = seq
		return true
	}
	diff := w.highest - seq
	if diff >= 2048 {
		return false
	}
	word := int(diff / 64)
	mask := uint64(1) << (diff % 64)
	if w.bitmap[word]&mask != 0 {
		return false
	}
	w.bitmap[word] |= mask
	return true
}

// cryptoState 管理 X25519 金鑰交換與雙向 AES-256-GCM 封包加解密。
type cryptoState struct {
	priv     *ecdh.PrivateKey
	pubBytes []byte

	mu       sync.RWMutex
	ready    bool
	sendAEAD cipher.AEAD
	recvAEAD cipher.AEAD
	sendSalt [4]byte
	recvSalt [4]byte
	sendSeq  atomic.Uint64
	replay   replayWindow
}

func newCryptoState() (*cryptoState, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return &cryptoState{
		priv:     priv,
		pubBytes: priv.PublicKey().Bytes(),
	}, nil
}

func deriveAESGCM(shared []byte, label string) (cipher.AEAD, [4]byte, error) {
	hKey := sha256.New()
	hKey.Write(shared)
	hKey.Write([]byte(label + "-key"))
	key := hKey.Sum(nil)

	hSalt := sha256.New()
	hSalt.Write(shared)
	hSalt.Write([]byte(label + "-salt"))
	saltSum := hSalt.Sum(nil)

	var salt [4]byte
	copy(salt[:], saltSum[:4])

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, salt, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, salt, err
	}
	return aead, salt, nil
}

func (c *cryptoState) setRemoteKey(remotePubBytes []byte, caller bool) error {
	remotePub, err := ecdh.X25519().NewPublicKey(remotePubBytes)
	if err != nil {
		return err
	}
	shared, err := c.priv.ECDH(remotePub)
	if err != nil {
		return err
	}
	c2aAEAD, c2aSalt, err := deriveAESGCM(shared, "ndlink-c2a")
	if err != nil {
		return err
	}
	a2cAEAD, a2cSalt, err := deriveAESGCM(shared, "ndlink-a2c")
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if caller {
		c.sendAEAD, c.sendSalt = c2aAEAD, c2aSalt
		c.recvAEAD, c.recvSalt = a2cAEAD, a2cSalt
	} else {
		c.sendAEAD, c.sendSalt = a2cAEAD, a2cSalt
		c.recvAEAD, c.recvSalt = c2aAEAD, c2aSalt
	}
	c.ready = true
	return nil
}

func (c *cryptoState) seal(kind byte, plaintext []byte) ([]byte, error) {
	c.mu.RLock()
	ready := c.ready
	aead := c.sendAEAD
	salt := c.sendSalt
	c.mu.RUnlock()
	if !ready {
		return nil, errNotReady
	}
	seq := c.sendSeq.Add(1)
	out := make([]byte, wireHeaderSize+len(plaintext)+gcmTagSize)
	binary.BigEndian.PutUint64(out[0:8], seq)
	out[8] = kind

	var nonce [12]byte
	copy(nonce[0:4], salt[:])
	copy(nonce[4:12], out[0:8])

	aead.Seal(out[wireHeaderSize:wireHeaderSize], nonce[:], plaintext, out[0:wireHeaderSize])
	return out, nil
}

func (c *cryptoState) open(pkt []byte) (kind byte, plaintext []byte, err error) {
	if len(pkt) < wireHeaderSize+gcmTagSize {
		return 0, nil, errInvalidPacket
	}
	c.mu.RLock()
	ready := c.ready
	aead := c.recvAEAD
	salt := c.recvSalt
	c.mu.RUnlock()
	if !ready {
		return 0, nil, errNotReady
	}
	seq := binary.BigEndian.Uint64(pkt[0:8])
	// 先做唯讀重放檢查，避免未驗簽封包污染視窗狀態
	if !c.replay.check(seq) {
		return 0, nil, errReplayPacket
	}
	var nonce [12]byte
	copy(nonce[0:4], salt[:])
	copy(nonce[4:12], pkt[0:8])

	plain, err := aead.Open(nil, nonce[:], pkt[wireHeaderSize:], pkt[0:wireHeaderSize])
	if err != nil {
		return 0, nil, err
	}
	// 驗證 GCM 標籤通過後才更新重放視窗
	if !c.replay.accept(seq) {
		return 0, nil, errReplayPacket
	}
	return pkt[8], plain, nil
}

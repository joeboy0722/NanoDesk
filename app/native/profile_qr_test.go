package native

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	"kvm/core/appprofile"
)

func TestBuildQRMatrixAndThirdPartyNotices(t *testing.T) {
	notices := ThirdPartyNotices()
	if !strings.Contains(notices, "skip2/go-qrcode") || !strings.Contains(notices, "Tom Harwood") {
		t.Fatalf("missing go-qrcode MIT notice in embedded THIRD_PARTY_NOTICES.txt")
	}

	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "NanoDesk Test CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	caPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))

	p := appprofile.Profile{Version: 1, Server: "https://test.local:8443", CAPEM: caPEM}
	payload, fullCA, err := appprofile.EncodeQRPayload(p)
	if err != nil || !fullCA {
		t.Fatalf("EncodeQRPayload failed: fullCA=%v err=%v", fullCA, err)
	}
	mat, size, err := BuildQRMatrix(payload)
	if err != nil {
		t.Fatal(err)
	}
	if size < 21 || len(mat) != size*size {
		t.Fatalf("invalid QR matrix size=%d len=%d", size, len(mat))
	}
}

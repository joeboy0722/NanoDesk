package appprofile

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testGenerateChain(t *testing.T, count int) (rootPEM string, leafCert tls.Certificate, rootFP string) {
	t.Helper()
	rootKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	rootTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Test NanoDesk CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTmpl, rootTmpl, &rootKey.PublicKey, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	rootCert, _ := x509.ParseCertificate(rootDER)
	sum := sha256.Sum256(rootDER)
	rootFP = hex.EncodeToString(sum[:])

	var pemBuilder strings.Builder
	for i := 0; i < count; i++ {
		pemBuilder.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rootDER}))
	}
	rootPEM = pemBuilder.String()

	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(24 * time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, rootCert, &leafKey.PublicKey, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	leafCert = tls.Certificate{
		Certificate: [][]byte{leafDER, rootDER},
		PrivateKey:  leafKey,
	}
	return rootPEM, leafCert, rootFP
}

func TestNDProfileAndQRFullRoundtrip(t *testing.T) {
	caPEM, _, fp := testGenerateChain(t, 1)
	p := Profile{
		Version:   1,
		Server:    "https://example.com:8443",
		CAPEM:     caPEM,
		AccessKey: "secret-key-optin",
	}
	raw, err := EncodeNDProfile(p)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := DecodeNDProfile(raw)
	if err != nil {
		t.Fatal(err)
	}
	if dec.Server != p.Server || dec.AccessKey != p.AccessKey {
		t.Fatalf("unexpected decoded profile: %+v", dec)
	}

	qrStr, fullCA, err := EncodeQRPayload(p)
	if err != nil {
		t.Fatal(err)
	}
	if !fullCA {
		t.Fatalf("expected fullCA=true for single ECDSA P-256 cert, len=%d", len(qrStr))
	}
	qdec, err := DecodeQRPayload(qrStr)
	if err != nil {
		t.Fatal(err)
	}
	if qdec.NeedsFetch || !qdec.FullCAInQR || qdec.Fingerprint != fp || qdec.Profile.AccessKey != p.AccessKey {
		t.Fatalf("unexpected QR decoded result: %+v", qdec)
	}
}

func TestQRPayloadRejectsTamperedFingerprintAndFallsBackOnLargeChain(t *testing.T) {
	caPEM, _, _ := testGenerateChain(t, 1)
	p := Profile{Version: 1, Server: "https://example.com:8443", CAPEM: caPEM}
	qrStr, _, err := EncodeQRPayload(p)
	if err != nil {
		t.Fatal(err)
	}
	// 竄改指紋首字元
	idx := strings.Index(qrStr, `"fp":"`)
	if idx < 0 {
		t.Fatal("missing fp field")
	}
	pos := idx + len(`"fp":"`)
	badChar := "0"
	if qrStr[pos] == '0' {
		badChar = "1"
	}
	tampered := qrStr[:pos] + badChar + qrStr[pos+1:]
	if _, err := DecodeQRPayload(tampered); err == nil {
		t.Fatal("expected error for tampered fingerprint")
	}

	// 超大憑證鏈 (>1850 bytes) 應降級為指紋模式
	largePEM, _, fp := testGenerateChain(t, 5)
	pLarge := Profile{Version: 1, Server: "https://example.com:8443", CAPEM: largePEM}
	qrCompact, fullCA, err := EncodeQRPayload(pLarge)
	if err != nil {
		t.Fatal(err)
	}
	if fullCA {
		t.Fatalf("expected fullCA=false fallback for large chain, len=%d", len(qrCompact))
	}
	dec, err := DecodeQRPayload(qrCompact)
	if err != nil {
		t.Fatal(err)
	}
	if !dec.NeedsFetch || dec.Fingerprint != fp {
		t.Fatalf("expected NeedsFetch=true and matching fp, got %+v", dec)
	}
}

func TestFetchAndVerifyCertByFingerprint(t *testing.T) {
	_, leafCert, fp := testGenerateChain(t, 1)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{leafCert}}
	srv.StartTLS()
	defer srv.Close()

	pemOut, sum, err := FetchAndVerifyCertByFingerprint(srv.URL, fp)
	if err != nil {
		t.Fatalf("expected matching fingerprint to verify, got: %v", err)
	}
	if sum.SHA256 != fp || !strings.Contains(pemOut, "BEGIN CERTIFICATE") {
		t.Fatalf("unexpected summary or PEM: %+v", sum)
	}

	// 錯誤指紋必須拒絕
	badFP := strings.Repeat("a", 64)
	if _, _, err := FetchAndVerifyCertByFingerprint(srv.URL, badFP); err == nil {
		t.Fatal("expected mismatched fingerprint to fail")
	}
}

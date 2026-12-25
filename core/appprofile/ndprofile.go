package appprofile

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

const maxQRPayloadBytes = 1850

// CertSummary 描述公開 CA 憑證鏈摘要資訊，供匯入確認畫面顯示。
type CertSummary struct {
	Count    int    `json:"count"`
	Subject  string `json:"subject"`
	Issuer   string `json:"issuer"`
	NotAfter string `json:"not_after"`
	SHA256   string `json:"sha256"`
	IsCA     bool   `json:"is_ca"`
}

// QRPayload 為 QR Code 分享載荷，優先包含完整 DER/Base64 公開 CA 與 SHA-256 指紋。
type QRPayload struct {
	Version     int      `json:"v"`
	Server      string   `json:"s"`
	CADER       []string `json:"ca_der,omitempty"`
	Fingerprint string   `json:"fp"`
	AccessKey   string   `json:"k,omitempty"`
}

// QRDecoded 表示解碼後的設定資訊；若 NeedsFetch 為 true，需向 Server 抓取公開憑證並驗證 Fingerprint。
type QRDecoded struct {
	Profile     Profile
	Summary     CertSummary
	Fingerprint string
	NeedsFetch  bool
	FullCAInQR  bool
}

// ParsePEMCertificates 解析並驗證 PEM 鏈中的所有公開憑證。
func ParsePEMCertificates(caPEM string) ([]*x509.Certificate, error) {
	b := []byte(strings.TrimSpace(caPEM))
	if len(b) == 0 {
		return nil, fmt.Errorf("CA 憑證為空")
	}
	var certs []*x509.Certificate
	for len(bytes.TrimSpace(b)) > 0 {
		b = bytes.TrimSpace(b)
		if !bytes.HasPrefix(b, []byte("-----BEGIN CERTIFICATE-----")) {
			return nil, fmt.Errorf("只接受公開 PEM 憑證，不接受私鑰或其他資料")
		}
		block, rest := pem.Decode(b)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
			return nil, fmt.Errorf("PEM 憑證格式無效")
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("憑證解析失敗：%w", err)
		}
		certs = append(certs, c)
		b = rest
	}
	if len(certs) == 0 {
		return nil, fmt.Errorf("未包含任何公開憑證")
	}
	return certs, nil
}

// SummarizeCA 產生公開 CA PEM 憑證摘要；若為憑證鏈，指紋取最後一張（Root CA）。
func SummarizeCA(caPEM string) (CertSummary, error) {
	certs, err := ParsePEMCertificates(caPEM)
	if err != nil {
		return CertSummary{}, err
	}
	target := certs[len(certs)-1]
	sum := sha256.Sum256(target.Raw)
	return CertSummary{
		Count:    len(certs),
		Subject:  target.Subject.CommonName,
		Issuer:   target.Issuer.CommonName,
		NotAfter: target.NotAfter.UTC().Format("2006-01-02"),
		SHA256:   hex.EncodeToString(sum[:]),
		IsCA:     target.IsCA,
	}, nil
}

// FormatFingerprint 將 64 字元 hex 轉為可讀的冒號分隔大寫指紋。
func FormatFingerprint(hexFP string) string {
	hexFP = strings.ToUpper(strings.TrimSpace(hexFP))
	if len(hexFP) < 4 {
		return hexFP
	}
	var parts []string
	for i := 0; i+2 <= len(hexFP); i += 2 {
		parts = append(parts, hexFP[i:i+2])
	}
	return strings.Join(parts, ":")
}

// EncodeNDProfile 驗證並序列化為 .ndprofile JSON。
func EncodeNDProfile(p Profile) ([]byte, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return json.MarshalIndent(p, "", "  ")
}

// DecodeNDProfile 解析並驗證 .ndprofile JSON。
func DecodeNDProfile(b []byte) (*Profile, error) {
	return decode(b)
}

// EncodeQRPayload 優先編碼含完整 DER/Base64 憑證與 SHA-256 指紋的 QR 字串；
// 若超過 QR 安全容量上限（1850 bytes），改為僅含 URL + SHA-256 指紋（fullCA=false）。
func EncodeQRPayload(p Profile) (payload string, fullCA bool, err error) {
	if err := p.Validate(); err != nil {
		return "", false, err
	}
	certs, err := ParsePEMCertificates(p.CAPEM)
	if err != nil {
		return "", false, err
	}
	summary, err := SummarizeCA(p.CAPEM)
	if err != nil {
		return "", false, err
	}
	ders := make([]string, 0, len(certs))
	for _, c := range certs {
		ders = append(ders, base64.StdEncoding.EncodeToString(c.Raw))
	}
	full := QRPayload{
		Version:     1,
		Server:      p.Server,
		CADER:       ders,
		Fingerprint: summary.SHA256,
		AccessKey:   p.AccessKey,
	}
	b, err := json.Marshal(full)
	if err != nil {
		return "", false, err
	}
	if len(b) <= maxQRPayloadBytes {
		return string(b), true, nil
	}
	compact := QRPayload{
		Version:     1,
		Server:      p.Server,
		Fingerprint: summary.SHA256,
		AccessKey:   p.AccessKey,
	}
	cb, err := json.Marshal(compact)
	if err != nil {
		return "", false, err
	}
	return string(cb), false, nil
}

// DecodeQRPayload 解析 QR 字串或 .ndprofile JSON，並驗證指紋與設定格式。
func DecodeQRPayload(raw string) (*QRDecoded, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("QR Code 內容為空")
	}
	// 若為完整 .ndprofile JSON
	if strings.Contains(trimmed, `"ca_pem"`) {
		p, err := DecodeNDProfile([]byte(trimmed))
		if err != nil {
			return nil, err
		}
		sum, err := SummarizeCA(p.CAPEM)
		if err != nil {
			return nil, err
		}
		return &QRDecoded{
			Profile:     *p,
			Summary:     sum,
			Fingerprint: sum.SHA256,
			NeedsFetch:  false,
			FullCAInQR:  true,
		}, nil
	}
	var q QRPayload
	d := json.NewDecoder(strings.NewReader(trimmed))
	d.DisallowUnknownFields()
	if err := d.Decode(&q); err != nil {
		return nil, fmt.Errorf("無法辨識的 NanoDesk QR 格式：%w", err)
	}
	if q.Version != 1 {
		return nil, fmt.Errorf("不支援的 QR 設定版本：%d", q.Version)
	}
	if len(q.AccessKey) > 256 {
		return nil, fmt.Errorf("存取金鑰過長")
	}
	fp := strings.ToLower(strings.TrimSpace(q.Fingerprint))
	if len(fp) != 64 {
		return nil, fmt.Errorf("憑證 SHA-256 指紋格式無效")
	}
	if _, err := hex.DecodeString(fp); err != nil {
		return nil, fmt.Errorf("憑證 SHA-256 指紋格式無效")
	}
	if len(q.CADER) == 0 {
		// 僅指紋模式：先以暫時憑證驗證 URL 格式，再標記 NeedsFetch
		u, err := url.Parse(q.Server)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || (u.Path != "" && u.Path != "/") || strings.ContainsAny(q.Server, "\r\n") {
			return nil, fmt.Errorf("伺服器網址必須是 https://主機:連接埠")
		}
		return &QRDecoded{
			Profile:     Profile{Version: 1, Server: q.Server, AccessKey: q.AccessKey},
			Fingerprint: fp,
			NeedsFetch:  true,
			FullCAInQR:  false,
		}, nil
	}
	var pemBuf bytes.Buffer
	for _, b64 := range q.CADER {
		der, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return nil, fmt.Errorf("QR 憑證解碼失敗：%w", err)
		}
		if _, err := x509.ParseCertificate(der); err != nil {
			return nil, fmt.Errorf("QR 憑證無效：%w", err)
		}
		pem.Encode(&pemBuf, &pem.Block{Type: "CERTIFICATE", Bytes: der})
	}
	p := Profile{
		Version:   1,
		Server:    q.Server,
		CAPEM:     pemBuf.String(),
		AccessKey: q.AccessKey,
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	sum, err := SummarizeCA(p.CAPEM)
	if err != nil {
		return nil, err
	}
	if sum.SHA256 != fp {
		return nil, fmt.Errorf("QR 憑證 SHA-256 指紋與載荷不符")
	}
	return &QRDecoded{
		Profile:     p,
		Summary:     sum,
		Fingerprint: fp,
		NeedsFetch:  false,
		FullCAInQR:  true,
	}, nil
}

// FetchAndVerifyCertByFingerprint 僅於使用者掃描「指紋模式 QR」後，
// 一次性連線目標 HTTPS 伺服器取得公開憑證鏈，嚴格比對 SHA-256 指紋並執行 x509.Verify。
func FetchAndVerifyCertByFingerprint(serverURL, expectedFP string) (string, CertSummary, error) {
	u, err := url.Parse(serverURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return "", CertSummary{}, fmt.Errorf("無效的 HTTPS 伺服器網址")
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	expectedFP = strings.ToLower(strings.TrimSpace(expectedFP))
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	// 僅用於一次性抓取伺服器公開憑證鏈並立即以 expectedFP + x509.Verify 驗證，不用於正式連線。
	conn, err := tls.DialWithDialer(dialer, "tcp", net.JoinHostPort(u.Hostname(), port), &tls.Config{
		MinVersion:         tls.VersionTLS12,
		ServerName:         u.Hostname(),
		InsecureSkipVerify: true,
	})
	if err != nil {
		return "", CertSummary{}, fmt.Errorf("無法連線伺服器取得憑證：%w", err)
	}
	defer conn.Close()

	peers := conn.ConnectionState().PeerCertificates
	if len(peers) == 0 {
		return "", CertSummary{}, fmt.Errorf("伺服器未提供任何憑證")
	}
	matchedIdx := -1
	for i, c := range peers {
		sum := sha256.Sum256(c.Raw)
		if hex.EncodeToString(sum[:]) == expectedFP {
			matchedIdx = i
			break
		}
	}
	if matchedIdx < 0 {
		return "", CertSummary{}, fmt.Errorf("伺服器憑證 SHA-256 指紋不符，拒絕匯入")
	}

	roots := x509.NewCertPool()
	roots.AddCert(peers[matchedIdx])
	intermediates := x509.NewCertPool()
	for i, c := range peers {
		if i > 0 && i != matchedIdx {
			intermediates.AddCert(c)
		}
	}
	if _, err := peers[0].Verify(x509.VerifyOptions{
		DNSName:       u.Hostname(),
		Roots:         roots,
		Intermediates: intermediates,
	}); err != nil {
		return "", CertSummary{}, fmt.Errorf("伺服器憑證鏈驗證失敗：%w", err)
	}

	var pemBuf bytes.Buffer
	for _, c := range peers {
		pem.Encode(&pemBuf, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
	}
	pemStr := pemBuf.String()
	sum, err := SummarizeCA(pemStr)
	if err != nil {
		return "", CertSummary{}, err
	}
	return pemStr, sum, nil
}

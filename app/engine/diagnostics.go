package engine

// VideoDiagnostics 回傳傳輸統計資訊（不包含桌面畫面或剪貼簿資料）。
func (e *Engine) VideoDiagnostics(sid string) map[string]any {
	p := e.get(sid)
	if p == nil {
		return nil
	}
	return map[string]any{
		"read": map[string]any{
			"packets": p.diagnosticPackets.Load(),
			"bytes":   p.diagnosticBytes.Load(),
			"samples": p.diagnosticSamples.Load(),
			"keys":    p.diagnosticKeys.Load(),
		},
	}
}

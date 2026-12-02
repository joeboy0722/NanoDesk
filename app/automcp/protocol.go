package automcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
)

// toolContent 代表 MCP 工具回傳的單筆內容（文字或 Base64 圖片）。
type toolContent struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MIMEType string `json:"mimeType,omitempty"`
}

// toolResult 代表 MCP tools/call 的回應結構。
type toolResult struct {
	Content []toolContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

func textContent(text string) toolContent {
	return toolContent{Type: "text", Text: text}
}

func imageContent(data []byte, mime string) toolContent {
	return toolContent{
		Type:     "image",
		Data:     base64.StdEncoding.EncodeToString(data),
		MIMEType: mime,
	}
}

type toolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"inputSchema"`
}

type registeredTool struct {
	def  toolDefinition
	call func(context.Context, json.RawMessage) (*toolResult, error)
}

// mcpServer 提供無狀態 Streamable HTTP 的輕量 JSON-RPC 2.0 MCP 伺服器實作。
type mcpServer struct {
	name    string
	version string
	tools   map[string]registeredTool
	order   []string
}

func newMCPServer(name, version string) *mcpServer {
	return &mcpServer{
		name:    name,
		version: version,
		tools:   make(map[string]registeredTool),
	}
}

func addTool[In any](s *mcpServer, name, description string, fn func(context.Context, In) (*toolResult, error)) {
	schema := schemaForType(reflect.TypeFor[In]())
	rt := registeredTool{
		def: toolDefinition{
			Name:        name,
			Description: description,
			InputSchema: schema,
		},
		call: func(ctx context.Context, raw json.RawMessage) (*toolResult, error) {
			var in In
			trimmed := strings.TrimSpace(string(raw))
			if trimmed != "" && trimmed != "null" {
				if err := json.Unmarshal(raw, &in); err != nil {
					return nil, fmt.Errorf("INVALID_ARGUMENTS: %w", err)
				}
			}
			res, err := fn(ctx, in)
			if err != nil {
				return &toolResult{
					IsError: true,
					Content: []toolContent{textContent(err.Error())},
				}, nil
			}
			return res, nil
		},
	}
	if _, exists := s.tools[name]; !exists {
		s.order = append(s.order, name)
	}
	s.tools[name] = rt
}

// schemaForType 依據 struct 欄位與 json/jsonschema 標籤產生精簡且相容的 JSON Schema。
func schemaForType(t reflect.Type) map[string]any {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Struct:
		props := map[string]any{}
		var required []string
		for i := range t.NumField() {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			jsonTag := f.Tag.Get("json")
			if jsonTag == "-" {
				continue
			}
			name, opts, _ := strings.Cut(jsonTag, ",")
			if name == "" {
				name = f.Name
			}
			omitempty := false
			for opt := range strings.SplitSeq(opts, ",") {
				if opt == "omitempty" || opt == "omitzero" {
					omitempty = true
				}
			}
			prop := schemaForType(f.Type)
			if desc := f.Tag.Get("jsonschema"); desc != "" {
				prop["description"] = desc
			}
			props[name] = prop
			if !omitempty && f.Type.Kind() != reflect.Pointer {
				required = append(required, name)
			}
		}
		out := map[string]any{
			"type":       "object",
			"properties": props,
		}
		if len(required) > 0 {
			out["required"] = required
		}
		return out
	case reflect.Slice, reflect.Array:
		return map[string]any{
			"type":  "array",
			"items": schemaForType(t.Elem()),
		}
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	default:
		return map[string]any{"type": "object"}
	}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func writeRPC(w http.ResponseWriter, status int, resp rpcResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *mcpServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req rpcRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeRPC(w, http.StatusBadRequest, rpcResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: -32700, Message: "parse error"},
		})
		return
	}
	// JSON-RPC 通知沒有 id（或為 notifications/*），依 Streamable HTTP 規範回傳 202 Accepted。
	if len(req.ID) == 0 || string(req.ID) == "null" || strings.HasPrefix(req.Method, "notifications/") {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		version := "2025-06-18"
		switch params.ProtocolVersion {
		case "2025-06-18", "2025-03-26", "2024-11-05":
			version = params.ProtocolVersion
		}
		writeRPC(w, http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": version,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo": map[string]any{
					"name":    s.name,
					"version": s.version,
				},
			},
		})
	case "ping":
		writeRPC(w, http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{},
		})
	case "tools/list":
		defs := make([]toolDefinition, 0, len(s.order))
		for _, name := range s.order {
			defs = append(defs, s.tools[name].def)
		}
		writeRPC(w, http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": defs},
		})
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.Name == "" {
			writeRPC(w, http.StatusOK, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "invalid params"},
			})
			return
		}
		t, ok := s.tools[params.Name]
		if !ok {
			writeRPC(w, http.StatusOK, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "unknown tool: " + params.Name},
			})
			return
		}
		res, err := t.call(r.Context(), params.Arguments)
		if err != nil {
			writeRPC(w, http.StatusOK, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: err.Error()},
			})
			return
		}
		writeRPC(w, http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  res,
		})
	default:
		writeRPC(w, http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: "method not found"},
		})
	}
}

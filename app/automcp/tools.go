package automcp

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"kvm/app/engine"
	"kvm/core/desktop"
)

type empty struct{}
type shellArgs struct {
	Script string `json:"script"`
}
type shellOutputArgs struct {
	JobID  string `json:"job_id"`
	Cursor uint64 `json:"cursor,omitempty"`
}
type jobArgs struct {
	JobID string `json:"job_id"`
}
type frameArgs struct {
	MonitorID int `json:"monitor_id" jsonschema:"Monitor index from list_monitors"`
}
type point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}
type moveArgs struct {
	FrameRef string  `json:"frame_ref"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
}
type clickArgs struct {
	FrameRef string  `json:"frame_ref"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Button   int     `json:"button" jsonschema:"0 left, 1 middle, 2 right, 3 back, 4 forward"`
	Count    int     `json:"count,omitempty"`
}
type buttonArgs struct {
	Button int  `json:"button"`
	Down   bool `json:"down"`
}
type scrollArgs struct {
	DeltaX int `json:"delta_x"`
	DeltaY int `json:"delta_y"`
}
type dragArgs struct {
	FrameRef string  `json:"frame_ref"`
	Points   []point `json:"points"`
	Button   int     `json:"button"`
}
type typeArgs struct {
	Text string `json:"text"`
}
type keysArgs struct {
	Keys []string `json:"keys" jsonschema:"DOM physical key codes in press order, e.g. ControlLeft ShiftLeft Escape; release in reverse order"`
}
type keyArgs struct {
	Key  string `json:"key"`
	Down bool   `json:"down"`
}

func tool[In any](s *mcp.Server, e *Endpoint, name, description string, fn func(context.Context, In) (*mcp.CallToolResult, error)) {
	mcp.AddTool[In, any](s, &mcp.Tool{Name: name, Description: description}, func(ctx context.Context, _ *mcp.CallToolRequest, args In) (*mcp.CallToolResult, any, error) {
		result, err := fn(ctx, args)
		if err != nil {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}, nil, nil
		}
		return result, nil, nil
	})
}
func result(v any) *mcp.CallToolResult {
	data, _ := json.Marshal(v)
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}
}
func (e *Endpoint) input(ctx context.Context, ref string, ops []desktop.AutomationInput) (*mcp.CallToolResult, error) {
	raw, err := e.call(ctx, 2, "input", map[string]any{"frame_ref": ref, "ops": ops})
	if err != nil {
		return nil, err
	}
	return result(raw), nil
}
func (e *Endpoint) tools(s *mcp.Server) {
	for _, direction := range []string{"upload", "download"} {
		tool(s, e, direction, "Start an asynchronous file/folder transfer. Full control required. Absolute source_path and FINAL destination_path; no automatic basename append. Existing file conflicts unless overwrite=true; existing folder conflicts unless merge=true. Merge does not imply overwrite. Pause preserves progress, cancel removes only incomplete files.", func(ctx context.Context, a engine.TransferArgs) (*mcp.CallToolResult, error) {
			a.Download = direction == "download"
			raw, err := e.invoke(ctx, 3, func(ctx context.Context, grant string, generation uint64) (json.RawMessage, error) {
				info, err := e.cfg.Remote.AutomationCall(ctx, e.cfg.Session, grant, generation, "info", nil)
				if err != nil {
					return nil, err
				}
				var permission struct{ Role int }
				if json.Unmarshal(info, &permission) != nil || permission.Role < 3 {
					return nil, fmt.Errorf("PERMISSION_DENIED")
				}
				value, err := e.cfg.Remote.AutomationStartTransfer(ctx, e.cfg.Session, grant, generation, a, false)
				if err != nil {
					return nil, err
				}
				return json.Marshal(value)
			})
			if err != nil {
				return nil, err
			}
			return result(raw), nil
		})
	}
	for _, action := range []string{"status", "pause", "resume", "cancel"} {
		tool(s, e, "transfer_"+action, "Manage a file transfer by transfer_id. Requires full control and a current human AI grant. Pause preserves partial files; cancel clears incomplete data and checkpoint, completed files remain.", func(ctx context.Context, a struct {
			ID string `json:"transfer_id"`
		}) (*mcp.CallToolResult, error) {
			raw, err := e.invoke(ctx, 3, func(ctx context.Context, grant string, generation uint64) (json.RawMessage, error) {
				info, err := e.cfg.Remote.AutomationCall(ctx, e.cfg.Session, grant, generation, "info", nil)
				if err != nil {
					return nil, err
				}
				var permission struct{ Role int }
				if json.Unmarshal(info, &permission) != nil || permission.Role < 3 {
					return nil, fmt.Errorf("PERMISSION_DENIED")
				}
				value, err := e.cfg.Remote.AutomationTransfer(ctx, e.cfg.Session, a.ID, action)
				if err != nil {
					return nil, err
				}
				return json.Marshal(value)
			})
			if err != nil {
				return nil, err
			}
			return result(raw), nil
		})
	}
	tool(s, e, "powershell_execute", "Start a script in the persistent remote PowerShell runspace. Full control required. Returns job_id immediately. Cwd, variables and modules persist. One running script per remote identity. Network loss keeps the job running; permission revocation stops it.", func(ctx context.Context, a shellArgs) (*mcp.CallToolResult, error) {
		raw, err := e.call(ctx, 3, "shell_execute", a)
		if err != nil {
			return nil, err
		}
		return result(raw), nil
	})
	tool(s, e, "powershell_output", "Read bounded job output after cursor. Requires full control and a current human AI grant, including after reconnect. script_success and native_exit_code are separate; null native exit means no native exit was recorded in this script.", func(ctx context.Context, a shellOutputArgs) (*mcp.CallToolResult, error) {
		raw, err := e.call(ctx, 3, "shell_output", a)
		if err != nil {
			return nil, err
		}
		return result(raw), nil
	})
	tool(s, e, "powershell_cancel", "Stop a running PowerShell job and its child processes. Cancelling resets persistent shell state. Full control and an active human AI grant required.", func(ctx context.Context, a jobArgs) (*mcp.CallToolResult, error) {
		raw, err := e.call(ctx, 3, "shell_cancel", a)
		if err != nil {
			return nil, err
		}
		return result(raw), nil
	})
	tool(s, e, "get_control_state", "Get this fixed remote's authorization state. Available after human stop.", func(ctx context.Context, a empty) (*mcp.CallToolResult, error) { return result(e.State()), nil })
	tool(s, e, "request_control", "Ask the human to authorize this fixed remote. A pending request is not permission; wait for active state. Human confirmation is always required, including after Esc.", func(ctx context.Context, a empty) (*mcp.CallToolResult, error) { return result(e.Request()), nil })
	tool(s, e, "release_control", "Release AI control and inputs. Screenshots and job queries also stop; existing background jobs continue.", func(ctx context.Context, a empty) (*mcp.CallToolResult, error) {
		if state := e.State(); state.Status != "active" {
			return nil, controlFailure(state)
		}
		e.Stop("AI 已釋放控制")
		return result(e.State()), nil
	})
	for _, entry := range []struct{ name, action, desc string }{{"get_remote_info", "info", "Read host name, actual permission and monitors for this fixed remote."}, {"list_monitors", "monitors", "List monitors without changing the human video stream. Use returned index in capture_screen."}} {
		tool(s, e, entry.name, entry.desc, func(ctx context.Context, a empty) (*mcp.CallToolResult, error) {
			raw, err := e.call(ctx, 1, entry.action, nil)
			if err != nil {
				return nil, err
			}
			return result(raw), nil
		})
	}
	tool(s, e, "capture_screen", "Capture one selected monitor without switching the video stream. Returns PNG and frame_ref. Mouse coordinates use the returned image dimensions. Refresh expired or stale frame references.", func(ctx context.Context, a frameArgs) (*mcp.CallToolResult, error) {
		raw, err := e.call(ctx, 1, "capture", a)
		if err != nil {
			return nil, err
		}
		var value map[string]json.RawMessage
		if err = json.Unmarshal(raw, &value); err != nil {
			return nil, err
		}
		var image []byte
		if err = json.Unmarshal(value["image"], &image); err != nil {
			return nil, err
		}
		delete(value, "image")
		r := result(value)
		r.Content = append(r.Content, &mcp.ImageContent{Data: image, MIMEType: "image/png"})
		return r, nil
	})
	tool(s, e, "mouse_move", "Move to a pixel on the screenshot identified by frame_ref.", func(ctx context.Context, a moveArgs) (*mcp.CallToolResult, error) {
		return e.input(ctx, a.FrameRef, []desktop.AutomationInput{{Kind: "move", X: a.X, Y: a.Y}})
	})
	tool(s, e, "mouse_click", "Move and click the specified screenshot pixel. count defaults to 1, maximum 2.", func(ctx context.Context, a clickArgs) (*mcp.CallToolResult, error) {
		if a.Count == 0 {
			a.Count = 1
		}
		if a.Count < 1 || a.Count > 2 {
			return nil, fmt.Errorf("INVALID_COUNT")
		}
		ops := []desktop.AutomationInput{{Kind: "move", X: a.X, Y: a.Y}}
		for range a.Count {
			ops = append(ops, desktop.AutomationInput{Kind: "button", Button: a.Button, Down: true}, desktop.AutomationInput{Kind: "button", Button: a.Button})
		}
		return e.input(ctx, a.FrameRef, ops)
	})
	tool(s, e, "mouse_button", "Hold or release a button at the existing cursor. Use release_inputs to recover held input.", func(ctx context.Context, a buttonArgs) (*mcp.CallToolResult, error) {
		return e.input(ctx, "", []desktop.AutomationInput{{Kind: "button", Button: a.Button, Down: a.Down}})
	})
	tool(s, e, "mouse_scroll", "Scroll at the current cursor; delta units are Windows wheel units (120 per notch).", func(ctx context.Context, a scrollArgs) (*mcp.CallToolResult, error) {
		return e.input(ctx, "", []desktop.AutomationInput{{Kind: "scroll", DeltaX: a.DeltaX, DeltaY: a.DeltaY}})
	})
	tool(s, e, "mouse_drag", "Drag along 2 to 120 screenshot pixel points, then release the button.", func(ctx context.Context, a dragArgs) (*mcp.CallToolResult, error) {
		if len(a.Points) < 2 || len(a.Points) > 120 {
			return nil, fmt.Errorf("INVALID_POINTS")
		}
		ops := []desktop.AutomationInput{{Kind: "move", X: a.Points[0].X, Y: a.Points[0].Y}, {Kind: "button", Button: a.Button, Down: true}}
		for _, p := range a.Points[1:] {
			ops = append(ops, desktop.AutomationInput{Kind: "move", X: p.X, Y: p.Y})
		}
		ops = append(ops, desktop.AutomationInput{Kind: "button", Button: a.Button})
		return e.input(ctx, a.FrameRef, ops)
	})
	tool(s, e, "keyboard_type", "Type Unicode text directly on the remote. At most 8192 characters per call.", func(ctx context.Context, a typeArgs) (*mcp.CallToolResult, error) {
		chars := []rune(a.Text)
		if len(chars) == 0 || len(chars) > 8192 {
			return nil, fmt.Errorf("INVALID_TEXT_LENGTH")
		}
		var ops []desktop.AutomationInput
		for len(chars) > 0 {
			n := min(32, len(chars))
			ops = append(ops, desktop.AutomationInput{Kind: "text", Text: string(chars[:n])})
			chars = chars[n:]
		}
		return e.input(ctx, "", ops)
	})
	tool(s, e, "keyboard_press", "Press a key or chord and release in reverse order. Use DOM key codes. Escape is sent to the remote and does not stop local AI control.", func(ctx context.Context, a keysArgs) (*mcp.CallToolResult, error) {
		if len(a.Keys) == 0 || len(a.Keys) > 16 {
			return nil, fmt.Errorf("INVALID_KEYS")
		}
		ctrl, alt, meta, del, letterL := false, false, false, false, false
		for _, key := range a.Keys {
			switch key {
			case "ControlLeft", "ControlRight":
				ctrl = true
			case "AltLeft", "AltRight":
				alt = true
			case "MetaLeft", "MetaRight":
				meta = true
			case "Delete":
				del = true
			case "KeyL":
				letterL = true
			}
		}
		if len(a.Keys) == 3 && ctrl && alt && del {
			return e.input(ctx, "", []desktop.AutomationInput{{Kind: "secure_attention"}})
		}
		if len(a.Keys) == 2 && meta && letterL {
			return e.input(ctx, "", []desktop.AutomationInput{{Kind: "lock"}})
		}
		var ops []desktop.AutomationInput
		for _, k := range a.Keys {
			ops = append(ops, desktop.AutomationInput{Kind: "key", Key: k, Down: true})
		}
		for i := len(a.Keys) - 1; i >= 0; i-- {
			ops = append(ops, desktop.AutomationInput{Kind: "key", Key: a.Keys[i]})
		}
		return e.input(ctx, "", ops)
	})
	tool(s, e, "keyboard_key", "Hold or release a single DOM physical key. Paired calls must release held keys.", func(ctx context.Context, a keyArgs) (*mcp.CallToolResult, error) {
		return e.input(ctx, "", []desktop.AutomationInput{{Kind: "key", Key: a.Key, Down: a.Down}})
	})
	tool(s, e, "release_inputs", "Release all keys and mouse buttons owned by this AI grant.", func(ctx context.Context, a empty) (*mcp.CallToolResult, error) {
		raw, err := e.call(ctx, 2, "release", nil)
		if err != nil {
			return nil, err
		}
		return result(raw), nil
	})
}

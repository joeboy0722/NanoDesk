package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"kvm/app/filework"
	"kvm/core/desktop"
)

type TransferArgs struct {
	Source      string `json:"source_path"`
	Destination string `json:"destination_path"`
	Overwrite   bool   `json:"overwrite,omitempty"`
	Merge       bool   `json:"merge,omitempty"`
	Download    bool   `json:"download,omitempty"`
}
type transferJob struct {
	ID        string            `json:"transfer_id"`
	Owner     string            `json:"owner"`
	Args      TransferArgs      `json:"arguments"`
	Manifest  filework.Manifest `json:"manifest"`
	Role      int               `json:"required_role"`
	State     string            `json:"state"`
	Error     string            `json:"error,omitempty"`
	Completed int64             `json:"completed_bytes"`
	Total     int64             `json:"total_bytes"`
	cancel    context.CancelFunc
	done      chan struct{}
}
type sourceOffer struct {
	ID, Owner, State string
	Role             int
	Manifest         filework.Manifest
	files            map[int]*os.File
	closes           map[int]func()
}
type transferManager struct {
	mu       sync.Mutex
	receiver *filework.Receiver
	dir      string
	jobs     map[string]*transferJob
	offers   map[string]*sourceOffer
	closed   bool
}

func (e *Engine) transferManager() (*transferManager, error) {
	e.transferOnce.Do(func() {
		if e.state == nil || e.state.Path == "" {
			e.transferErr = fmt.Errorf("STATE_DIRECTORY_UNAVAILABLE")
			return
		}
		dir := filepath.Join(filepath.Dir(e.state.Path), "transfers")
		recv, err := filework.NewReceiver(filepath.Join(dir, "incoming"))
		if err != nil {
			e.transferErr = err
			return
		}
		t := &transferManager{dir: dir, receiver: recv, jobs: map[string]*transferJob{}, offers: map[string]*sourceOffer{}}
		for _, kind := range []string{"jobs", "offers"} {
			base := filepath.Join(dir, kind)
			if err = os.MkdirAll(base, 0700); err != nil {
				e.transferErr = err
				return
			}
			entries, err := os.ReadDir(base)
			if err != nil {
				e.transferErr = err
				return
			}
			if len(entries) > 128 {
				e.transferErr = fmt.Errorf("TRANSFER_RECORD_LIMIT")
				return
			}
			for _, entry := range entries {
				if !strings.HasSuffix(entry.Name(), ".json") {
					continue
				}
				file, err := os.Open(filepath.Join(base, entry.Name()))
				if err != nil {
					continue
				}
				data, err := io.ReadAll(io.LimitReader(file, (4<<20)+1))
				file.Close()
				if err != nil || len(data) > 4<<20 {
					continue
				}
				if kind == "jobs" {
					var j transferJob
					if json.Unmarshal(data, &j) == nil && validWorkID(j.ID) && entry.Name() == j.ID+".json" && j.Manifest.Validate(desktop.UploadLimit()) == nil {
						if j.State == "running" {
							j.State = "paused"
						}
						t.jobs[j.ID] = &j
					}
				}
				if kind == "offers" {
					var o sourceOffer
					if json.Unmarshal(data, &o) == nil && validWorkID(o.ID) && entry.Name() == o.ID+".json" && o.Manifest.Validate(desktop.UploadLimit()) == nil {
						o.State = "paused"
						o.files = map[int]*os.File{}
						o.closes = map[int]func(){}
						t.offers[o.ID] = &o
					}
				}
			}
		}
		e.transfers = t
	})
	return e.transfers, e.transferErr
}
func validWorkID(id string) bool { b, err := hex.DecodeString(id); return err == nil && len(b) == 16 }
func (t *transferManager) save(kind, id string, v any) error {
	if !validWorkID(id) {
		return fmt.Errorf("INVALID_TRANSFER")
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	base := filepath.Join(t.dir, kind)
	f, err := os.CreateTemp(base, "record-*.tmp")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(name, filepath.Join(base, id+".json"))
}
func (o *sourceOffer) close() {
	for _, close := range o.closes {
		close()
	}
	o.files = map[int]*os.File{}
	o.closes = map[int]func(){}
}
func (t *transferManager) pauseOwner(owner string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, o := range t.offers {
		if o.Owner == owner {
			o.close()
			o.State = "paused"
			_ = t.save("offers", o.ID, o)
		}
	}
	t.receiver.PauseOwner(owner)
}
func (t *transferManager) pauseRole(owner string, role int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, o := range t.offers {
		if o.Owner == owner && o.Role > role {
			o.close()
			o.State = "paused"
			_ = t.save("offers", o.ID, o)
		}
	}
	t.receiver.PauseRole(owner, role)
}
func (t *transferManager) close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	for _, j := range t.jobs {
		if j.cancel != nil {
			j.cancel()
			j.cancel = nil
		}
		if j.State == "running" {
			j.State = "paused"
			_ = t.save("jobs", j.ID, j)
		}
	}
	for _, o := range t.offers {
		o.close()
		o.State = "paused"
		_ = t.save("offers", o.ID, o)
	}
	t.receiver.PauseAll()
}

type fileArgs struct {
	ID               string            `json:"transfer_id"`
	Manifest         filework.Manifest `json:"manifest"`
	Source           string            `json:"source_path"`
	Destination      string            `json:"destination_path"`
	Overwrite, Merge bool
	Index            int
	Offset           int64
	Data             []byte
	Hash             string
	Action           string
	Kind             string
}

func (p *Peer) automationFiles(r AutomationReply) (any, error) {
	role := int(p.automationRole())
	if role < 2 {
		return nil, fmt.Errorf("PERMISSION_DENIED")
	}
	var a fileArgs
	if len(r.Args) > 4<<20 || json.Unmarshal(r.Args, &a) != nil || !validWorkID(a.ID) {
		return nil, fmt.Errorf("INVALID_ARGUMENTS")
	}
	t, err := p.engine.transferManager()
	if err != nil {
		return nil, err
	}
	owner := p.automationOwner
	if r.Action == "file_begin" || r.Action == "file_offer" || r.Action == "manual_begin" {
		required := 3
		if r.Action == "manual_begin" {
			required = 2
		}
		if role < required {
			return nil, fmt.Errorf("PERMISSION_DENIED")
		}
		if required == 3 && !p.automationAllowed(r) {
			return nil, fmt.Errorf("HUMAN_STOPPED")
		}
		if r.Action == "file_offer" {
			manifest, err := filework.SnapshotContext(p.engine.ctx, a.Source, desktop.UploadLimit())
			if err != nil {
				return nil, err
			}
			t.mu.Lock()
			defer t.mu.Unlock()
			if len(t.offers) >= 64 || t.offers[a.ID] != nil {
				return nil, fmt.Errorf("TRANSFER_LIMIT_OR_DUPLICATE")
			}
			if !p.automationAllowed(r) || int(p.automationRole()) < required {
				return nil, fmt.Errorf("HUMAN_STOPPED")
			}
			o := &sourceOffer{ID: a.ID, Owner: owner, State: "running", Role: required, Manifest: manifest, files: map[int]*os.File{}, closes: map[int]func(){}}
			if err = t.save("offers", a.ID, o); err != nil {
				return nil, err
			}
			t.offers[a.ID] = o
			return manifest, nil
		}
		destination := a.Destination
		if required == 2 {
			dir, err := p.engine.services.ReceiveDirectory()
			if err != nil {
				return nil, err
			}
			destination = filepath.Join(dir, filepath.Base(a.Manifest.Source))
		}
		return t.receiver.Begin(owner, a.ID, destination, a.Manifest, a.Overwrite, a.Merge, desktop.UploadLimit(), required)
	}
	if r.Action == "work_read" || a.Kind == "source" {
		t.mu.Lock()
		defer t.mu.Unlock()
		o := t.offers[a.ID]
		if o == nil || o.Owner != owner {
			if o == nil && r.Action == "work_change" && a.Action == "cancel" {
				return map[string]string{"state": "cancelled"}, nil
			}
			return nil, fmt.Errorf("TRANSFER_NOT_FOUND")
		}
		if role < o.Role {
			return nil, fmt.Errorf("PERMISSION_DENIED")
		}
		if r.Action == "work_change" {
			switch a.Action {
			case "pause":
				o.close()
				o.State = "paused"
			case "resume":
				o.State = "running"
			case "cancel":
				o.close()
				delete(t.offers, a.ID)
				err = os.Remove(filepath.Join(t.dir, "offers", a.ID+".json"))
				return map[string]any{"state": "cancelled"}, err
			default:
				return nil, fmt.Errorf("INVALID_ACTION")
			}
			err = t.save("offers", a.ID, o)
			return map[string]any{"state": o.State}, err
		}
		if r.Action != "work_read" || o.State != "running" || a.Index < 0 || a.Index >= len(o.Manifest.Items) || a.Offset < 0 || a.Offset > o.Manifest.Items[a.Index].Size {
			return nil, fmt.Errorf("INVALID_READ")
		}
		f := o.files[a.Index]
		if f == nil {
			o.close()
			var close func()
			f, close, err = o.Manifest.OpenSourceContext(p.engine.ctx, a.Index)
			if err != nil {
				return nil, err
			}
			o.files[a.Index] = f
			o.closes[a.Index] = close
		}
		data := make([]byte, min(int64(filework.ChunkSize), o.Manifest.Items[a.Index].Size-a.Offset))
		if int(p.automationRole()) < o.Role {
			return nil, fmt.Errorf("PERMISSION_DENIED")
		}
		_, err = f.ReadAt(data, a.Offset)
		if err != nil && err != io.EOF {
			return nil, err
		}
		sum := sha256.Sum256(data)
		return map[string]any{"data": data, "hash": hex.EncodeToString(sum[:])}, nil
	}
	record, err := t.receiver.Status(owner, a.ID)
	if err != nil {
		if r.Action == "work_change" && a.Action == "cancel" {
			return map[string]string{"state": "cancelled"}, nil
		}
		return nil, err
	}
	if role < record.RequiredRole {
		return nil, fmt.Errorf("PERMISSION_DENIED")
	}
	switch r.Action {
	case "work_status":
		return record, nil
	case "work_write":
		rec, err := t.receiver.Write(owner, a.ID, a.Index, a.Offset, a.Data, a.Hash)
		if err != nil {
			return nil, err
		}
		return map[string]any{"transfer_id": rec.ID, "state": rec.State, "index": a.Index, "progress": rec.Progress[a.Index]}, nil
	case "work_change":
		return t.receiver.Change(owner, a.ID, a.Action)
	}
	return nil, fmt.Errorf("INVALID_ACTION")
}
func (e *Engine) AutomationStartTransfer(ctx context.Context, sid, grant string, generation uint64, args TransferArgs, manual bool) (any, error) {
	p := e.get(sid)
	if p == nil {
		return nil, fmt.Errorf("REMOTE_OFFLINE")
	}
	t, err := e.transferManager()
	if err != nil {
		return nil, err
	}
	id := automationID()
	role := 3
	if manual {
		role = 2
	}
	action := "file_begin"
	if manual {
		action = "manual_begin"
	}
	var manifest filework.Manifest
	if args.Download {
		if manual {
			return nil, fmt.Errorf("INVALID_DIRECTION")
		}
		raw, err := e.AutomationCall(ctx, sid, grant, generation, "file_offer", fileArgs{ID: id, Source: args.Source})
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &manifest); err != nil {
			return nil, err
		}
		if _, err = t.receiver.Begin(p.automationOwner, id, args.Destination, manifest, args.Overwrite, args.Merge, desktop.UploadLimit(), role); err != nil {
			return nil, err
		}
	} else {
		manifest, err = filework.SnapshotContext(ctx, args.Source, desktop.UploadLimit())
		if err != nil {
			return nil, err
		}
		if _, err = e.AutomationCall(ctx, sid, grant, generation, action, fileArgs{ID: id, Manifest: manifest, Destination: args.Destination, Overwrite: args.Overwrite, Merge: args.Merge}); err != nil {
			return nil, err
		}
	}
	j := &transferJob{ID: id, Owner: p.automationOwner, Args: args, Manifest: manifest, Role: role, State: "paused", Total: manifest.Total}
	t.mu.Lock()
	if len(t.jobs) >= 64 {
		t.mu.Unlock()
		return nil, fmt.Errorf("TRANSFER_LIMIT")
	}
	t.jobs[id] = j
	err = t.save("jobs", id, j)
	t.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if err = e.runTransfer(sid, t, j); err != nil {
		return nil, err
	}
	return map[string]any{"transfer_id": id, "state": "running", "total_bytes": manifest.Total}, nil
}
func (e *Engine) workCall(ctx context.Context, sid, action string, args fileArgs) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return e.AutomationCall(ctx, sid, "", 0, action, args)
}
func (e *Engine) runTransfer(sid string, t *transferManager, j *transferJob) error {
	p := e.get(sid)
	if p == nil || p.automationOwner != j.Owner {
		return fmt.Errorf("REMOTE_OFFLINE_OR_IDENTITY_CHANGED")
	}
	t.mu.Lock()
	active := 0
	for _, job := range t.jobs {
		if job.State == "running" {
			active++
		}
	}
	if t.closed || j.State == "running" || active >= 4 {
		t.mu.Unlock()
		return fmt.Errorf("TRANSFER_BUSY_OR_CLOSED")
	}
	ctx, cancel := context.WithCancel(e.ctx)
	j.cancel = cancel
	j.done = make(chan struct{})
	done := j.done
	j.State = "running"
	j.Error = ""
	_ = t.save("jobs", j.ID, j)
	t.mu.Unlock()
	go func() {
		defer close(done)
		err := e.copyTransfer(ctx, sid, t, j)
		t.mu.Lock()
		j.cancel = nil
		cancel()
		if j.State != "running" {
			t.mu.Unlock()
			return
		}
		if err != nil {
			j.State = "paused"
			j.Error = err.Error()
		} else {
			j.State = "completed"
		}
		_ = t.save("jobs", j.ID, j)
		message := fmt.Sprintf("傳輸 %s：%s %s", j.ID, j.State, j.Error)
		t.mu.Unlock()
		e.emit(Event{Kind: "file_status", Session: sid, Text: message})
	}()
	return nil
}
func (e *Engine) copyTransfer(ctx context.Context, sid string, t *transferManager, j *transferJob) error {
	var rec filework.Record
	var err error
	if j.Args.Download {
		if _, err = e.workCall(ctx, sid, "work_change", fileArgs{ID: j.ID, Action: "resume", Kind: "source"}); err != nil {
			return err
		}
		rec, err = t.receiver.Change(j.Owner, j.ID, "resume")
	} else {
		raw, callErr := e.workCall(ctx, sid, "work_change", fileArgs{ID: j.ID, Action: "resume"})
		err = callErr
		if err == nil {
			err = json.Unmarshal(raw, &rec)
		}
	}
	if err != nil {
		return err
	}
	defer func() {
		if j.Args.Download {
			_, _ = t.receiver.Change(j.Owner, j.ID, "pause")
		}
		pauseCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		kind := ""
		if j.Args.Download {
			kind = "source"
		}
		_, _ = e.workCall(pauseCtx, sid, "work_change", fileArgs{ID: j.ID, Action: "pause", Kind: kind})
	}()
	var completed int64
	for index, item := range j.Manifest.Items {
		if index >= len(rec.Progress) {
			return fmt.Errorf("INVALID_PROGRESS")
		}
		progress := rec.Progress[index]
		if item.Directory {
			continue
		}
		if progress.Done {
			completed += item.Size
			continue
		}
		var source *os.File
		var close func()
		if !j.Args.Download {
			source, close, err = j.Manifest.OpenSourceContext(ctx, index)
			if err != nil {
				return err
			}
		}
		err = func() error {
			if close != nil {
				defer close()
			}
			for offset := progress.Offset; offset <= item.Size; {
				if err := ctx.Err(); err != nil {
					return err
				}
				var data []byte
				var checksum string
				if j.Args.Download {
					raw, err := e.workCall(ctx, sid, "work_read", fileArgs{ID: j.ID, Index: index, Offset: offset})
					if err != nil {
						return err
					}
					var chunk struct {
						Data []byte
						Hash string
					}
					if err = json.Unmarshal(raw, &chunk); err != nil {
						return err
					}
					data, checksum = chunk.Data, chunk.Hash
				} else {
					data = make([]byte, min(int64(filework.ChunkSize), item.Size-offset))
					_, err := source.ReadAt(data, offset)
					if err != nil && err != io.EOF {
						return err
					}
					sum := sha256.Sum256(data)
					checksum = hex.EncodeToString(sum[:])
				}
				if len(data) == 0 && offset < item.Size {
					return fmt.Errorf("EMPTY_CHUNK")
				}
				if j.Args.Download {
					_, err = t.receiver.Write(j.Owner, j.ID, index, offset, data, checksum)
				} else {
					_, err = e.workCall(ctx, sid, "work_write", fileArgs{ID: j.ID, Index: index, Offset: offset, Data: data, Hash: checksum})
				}
				if err != nil {
					return err
				}
				offset += int64(len(data))
				t.mu.Lock()
				j.Completed = completed + offset
				t.mu.Unlock()
				if offset == item.Size {
					break
				}
			}
			return nil
		}()
		if err != nil {
			return err
		}
		completed += item.Size
	}
	return nil
}
func (e *Engine) AutomationTransfer(ctx context.Context, sid, id, action string) (any, error) {
	p := e.get(sid)
	if p == nil {
		return nil, fmt.Errorf("REMOTE_OFFLINE")
	}
	t, err := e.transferManager()
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	j := t.jobs[id]
	if j == nil || j.Owner != p.automationOwner {
		t.mu.Unlock()
		return nil, fmt.Errorf("TRANSFER_NOT_FOUND")
	}
	if action == "status" {
		copy := *j
		t.mu.Unlock()
		return copy, nil
	}
	if action == "remove" {
		if j.State != "completed" {
			t.mu.Unlock()
			return nil, fmt.Errorf("TRANSFER_NOT_COMPLETED")
		}
		action = "cancel"
	}
	if action != "pause" && action != "cancel" && action != "resume" {
		t.mu.Unlock()
		return nil, fmt.Errorf("INVALID_ACTION")
	}
	if err := ctx.Err(); err != nil {
		t.mu.Unlock()
		return nil, err
	}
	if j.cancel != nil {
		j.cancel()
		j.cancel = nil
	}
	if j.State == "running" {
		j.State = "paused"
	}
	_ = t.save("jobs", id, j)
	done := j.done
	t.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if action == "resume" {
		return map[string]any{"transfer_id": id, "state": "running"}, e.runTransfer(sid, t, j)
	}
	if action != "pause" && action != "cancel" {
		return nil, fmt.Errorf("INVALID_ACTION")
	}
	kind := ""
	if j.Args.Download {
		kind = "source"
		_, err = t.receiver.Change(j.Owner, id, action)
		if err != nil {
			return nil, err
		}
	}
	if _, err = e.workCall(ctx, sid, "work_change", fileArgs{ID: id, Action: action, Kind: kind}); err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if action == "cancel" {
		delete(t.jobs, id)
		err = os.Remove(filepath.Join(t.dir, "jobs", id+".json"))
	} else {
		j.State = "paused"
		err = t.save("jobs", id, j)
	}
	return map[string]any{"transfer_id": id, "state": action}, err
}

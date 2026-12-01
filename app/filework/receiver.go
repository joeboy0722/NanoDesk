package filework

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type Progress struct {
	Offset   int64  `json:"offset"`
	Hash     string `json:"prefix_sha256,omitempty"`
	Identity string `json:"part_identity,omitempty"`
	Done     bool   `json:"done"`
}
type Record struct {
	RequiredRole int        `json:"required_role"`
	ID           string     `json:"transfer_id"`
	Owner        string     `json:"owner"`
	Destination  string     `json:"destination_path"`
	Manifest     Manifest   `json:"manifest"`
	Overwrite    bool       `json:"overwrite"`
	Merge        bool       `json:"merge"`
	State        string     `json:"state"`
	Progress     []Progress `json:"progress"`
	Error        string     `json:"error,omitempty"`
}
type openPart struct {
	file   *os.File
	close  func()
	digest hash.Hash
}
type Receiver struct {
	mu      sync.Mutex
	dir     string
	records map[string]*Record
	parts   map[string]*openPart
}

func NewReceiver(dir string) (*Receiver, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	r := &Receiver{dir: dir, records: map[string]*Record{}, parts: map[string]*openPart{}}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	if len(entries) > 128 {
		return nil, fmt.Errorf("TRANSFER_RECORD_LIMIT")
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		file, err := os.Open(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(file, (4<<20)+1))
		file.Close()
		if err != nil || len(data) > 4<<20 {
			continue
		}
		var rec Record
		if json.Unmarshal(data, &rec) != nil || !validID(rec.ID) || entry.Name() != rec.ID+".json" || rec.Manifest.Validate(1<<50) != nil || len(rec.Progress) != len(rec.Manifest.Items) {
			continue
		}
		valid := rec.RequiredRole == 2 || rec.RequiredRole == 3
		for i, p := range rec.Progress {
			item := rec.Manifest.Items[i]
			if p.Offset < 0 || p.Offset > item.Size {
				valid = false
			}
			if !item.Directory {
				if p.Identity == "" && p.Offset != 0 {
					valid = false
				}
				if p.Identity != "" {
					sum, err := hex.DecodeString(p.Hash)
					if err != nil || len(sum) != 32 {
						valid = false
					}
				}
				if p.Done && (p.Identity == "" || p.Offset != item.Size || p.Hash != item.Hash) {
					valid = false
				}
			}
		}
		if !valid {
			continue
		}
		if rec.State == "running" {
			rec.State = "paused"
		}
		r.records[rec.ID] = &rec
	}
	return r, nil
}
func validID(id string) bool { b, err := hex.DecodeString(id); return err == nil && len(b) == 16 }
func (r *Receiver) save(rec *Record) error {
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	path := filepath.Join(r.dir, rec.ID+".json")
	f, err := os.CreateTemp(r.dir, "checkpoint-*.tmp")
	if err != nil {
		return err
	}
	temp := f.Name()
	defer os.Remove(temp)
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
	return replace(temp, path, true)
}
func conflict(path string, directory, merge, overwrite bool) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("REPARSE_POINT")
	}
	if directory {
		if !info.IsDir() || !merge {
			return fmt.Errorf("FOLDER_CONFLICT: %s", path)
		}
	} else {
		if info.IsDir() || !overwrite {
			return fmt.Errorf("FILE_CONFLICT: %s", path)
		}
	}
	return nil
}
func (r *Receiver) Begin(owner, id, destination string, m Manifest, overwrite, merge bool, limit int64, role int) (Record, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !validID(id) || owner == "" || !filepath.IsAbs(destination) {
		return Record{}, fmt.Errorf("INVALID_TRANSFER")
	}
	if err := m.Validate(limit); err != nil {
		return Record{}, err
	}
	destination = filepath.Clean(destination)
	if old := r.records[id]; old != nil {
		return Record{}, fmt.Errorf("TRANSFER_ALREADY_EXISTS")
	}
	if len(r.records) >= 64 {
		return Record{}, fmt.Errorf("TRANSFER_RECORD_LIMIT")
	}
	// Preflight all detectable collisions before creating even the root folder.
	for _, item := range m.Items {
		path := destination
		if item.Path != "." {
			path = filepath.Join(destination, item.Path)
		}
		if err := conflict(path, item.Directory, merge, overwrite); err != nil {
			return Record{}, err
		}
	}
	close, err := pinParents(destination)
	if err != nil {
		return Record{}, err
	}
	defer close()
	rec := &Record{RequiredRole: role, ID: id, Owner: owner, Destination: destination, Manifest: m, Overwrite: overwrite, Merge: merge, State: "running", Progress: make([]Progress, len(m.Items))}
	// Claim checkpoint before writes; callers can inspect partial progress if a
	// filesystem race or I/O failure occurs after preflight.
	if err = r.save(rec); err != nil {
		return Record{}, err
	}
	r.records[id] = rec
	for i, item := range m.Items {
		if item.Directory {
			path := destination
			if item.Path != "." {
				path = filepath.Join(path, item.Path)
			}
			pin, err := pinParents(path)
			if err != nil {
				rec.State = "paused"
				rec.Error = err.Error()
				_ = r.save(rec)
				return *rec, err
			}
			err = os.Mkdir(path, 0700)
			pin()
			if err != nil && !os.IsExist(err) {
				rec.State = "paused"
				rec.Error = err.Error()
				_ = r.save(rec)
				return *rec, err
			}
			test, err := pinParents(filepath.Join(path, ".nanodesk-path-check"))
			if err != nil {
				return *rec, err
			}
			test()
			rec.Progress[i].Done = true
		}
	}
	allDirectories := true
	for _, p := range rec.Progress {
		allDirectories = allDirectories && p.Done
	}
	if allDirectories {
		rec.State = "completed"
	}
	if err = r.save(rec); err != nil {
		return *rec, err
	}
	return clone(rec), nil
}
func clone(rec *Record) Record {
	out := *rec
	out.Progress = append([]Progress(nil), rec.Progress...)
	out.Manifest.Items = append([]Item(nil), rec.Manifest.Items...)
	return out
}
func (r *Receiver) find(owner, id string) (*Record, error) {
	rec := r.records[id]
	if rec == nil || rec.Owner != owner {
		return nil, fmt.Errorf("TRANSFER_NOT_FOUND")
	}
	return rec, nil
}
func (rec *Record) path(index int) string {
	item := rec.Manifest.Items[index]
	if item.Path == "." {
		return rec.Destination
	}
	return filepath.Join(rec.Destination, item.Path)
}
func (rec *Record) part(index int) string {
	return filepath.Join(filepath.Dir(rec.path(index)), ".nanodesk-"+rec.ID+fmt.Sprintf("-%d.part", index))
}
func (r *Receiver) Status(owner, id string) (Record, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, err := r.find(owner, id)
	if err != nil {
		return Record{}, err
	}
	return clone(rec), nil
}
func (r *Receiver) Write(owner, id string, index int, offset int64, data []byte, checksum string) (Record, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, err := r.find(owner, id)
	if err != nil {
		return Record{}, err
	}
	if rec.State != "running" || index < 0 || index >= len(rec.Progress) || rec.Manifest.Items[index].Directory {
		return Record{}, fmt.Errorf("TRANSFER_NOT_RUNNING_OR_INVALID_ITEM")
	}
	p := &rec.Progress[index]
	item := rec.Manifest.Items[index]
	if p.Done {
		return clone(rec), nil
	}
	if offset != p.Offset || len(data) > ChunkSize || int64(len(data)) > item.Size-offset {
		return Record{}, fmt.Errorf("OFFSET_MISMATCH")
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != checksum {
		return Record{}, fmt.Errorf("CHUNK_HASH_MISMATCH")
	}
	path := rec.part(index)
	create := p.Identity == ""
	part := r.parts[path]
	identity := p.Identity
	if part == nil {
		f, close, id, openErr := openStable(path, true, create)
		if create && os.IsExist(openErr) {
			f, close, id, openErr = openStable(path, true, false)
			if openErr == nil {
				stat, err := f.Stat()
				if err != nil || stat.Size() != 0 {
					close()
					return Record{}, fmt.Errorf("UNCLAIMED_PART_NOT_EMPTY")
				}
			}
		}
		if openErr != nil {
			// Recover a crash between atomic rename and the completion checkpoint.
			if !create && p.Offset == item.Size && os.IsNotExist(openErr) {
				final, finish, finalID, finalErr := openStable(rec.path(index), false, false)
				if finalErr == nil {
					defer finish()
					hash, hashErr := hashReader(final)
					if hashErr == nil && hash == item.Hash && finalID == p.Identity {
						p.Done = true
						all := true
						for _, v := range rec.Progress {
							all = all && v.Done
						}
						if all {
							rec.State = "completed"
						}
						_ = r.save(rec)
						return clone(rec), nil
					}
				}
			}
			return Record{}, openErr
		}
		if !create && id != p.Identity {
			close()
			return Record{}, fmt.Errorf("PART_REPLACED")
		}
		stat, err := f.Stat()
		if err != nil || stat.Size() < p.Offset {
			close()
			return Record{}, fmt.Errorf("PART_TRUNCATED")
		}
		digest := sha256.New()
		if _, err = io.Copy(digest, io.NewSectionReader(f, 0, p.Offset)); err != nil {
			close()
			return Record{}, err
		}
		if p.Offset > 0 && hex.EncodeToString(digest.Sum(nil)) != p.Hash {
			close()
			return Record{}, fmt.Errorf("PART_CHANGED")
		}
		if err = f.Truncate(p.Offset); err != nil {
			close()
			return Record{}, err
		}
		part = &openPart{f, close, digest}
		r.parts[path] = part
		identity = id
		if create {
			p.Identity = id
			p.Hash = hex.EncodeToString(digest.Sum(nil))
			if err = r.save(rec); err != nil {
				part.close()
				delete(r.parts, path)
				return Record{}, err
			}
		}
	}
	f := part.file
	if _, err = f.WriteAt(data, offset); err != nil {
		part.close()
		delete(r.parts, path)
		return Record{}, err
	}
	if err = f.Sync(); err != nil {
		part.close()
		delete(r.parts, path)
		return Record{}, err
	}
	part.digest.Write(data)
	newOffset := offset + int64(len(data))
	newHash := hex.EncodeToString(part.digest.Sum(nil))
	if newOffset == item.Size && newHash != item.Hash {
		return Record{}, fmt.Errorf("FILE_HASH_MISMATCH")
	}
	old := *p
	p.Identity = identity
	p.Offset = newOffset
	p.Hash = newHash
	if err = r.save(rec); err != nil {
		*p = old
		part.close()
		delete(r.parts, path)
		return Record{}, err
	}
	if newOffset == item.Size {
		// Hold ancestor pins and rename the verified part by its open handle.
		unpin, err := pinParents(rec.path(index))
		if err != nil {
			return Record{}, err
		}
		defer unpin()
		if err = conflict(rec.path(index), false, false, rec.Overwrite); err != nil {
			return clone(rec), err
		}
		if err = commitOpen(part.file, rec.path(index), rec.Overwrite); err != nil {
			return clone(rec), err
		}
		part.close()
		delete(r.parts, path)
		p.Done = true
	}
	all := true
	for _, progress := range rec.Progress {
		all = all && progress.Done
	}
	if all {
		rec.State = "completed"
	}
	if err = r.save(rec); err != nil {
		return clone(rec), err
	}
	return clone(rec), nil
}
func (r *Receiver) Change(owner, id, action string) (Record, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, err := r.find(owner, id)
	if err != nil {
		if action == "cancel" && validID(id) && r.records[id] == nil {
			return Record{ID: id, State: "cancelled"}, nil
		}
		return Record{}, err
	}
	switch action {
	case "pause":
		if rec.State == "running" {
			rec.State = "paused"
		}
	case "resume":
		if rec.State == "paused" {
			rec.State = "running"
			rec.Error = ""
		}
	case "cancel":
		r.closeParts(rec)
		for i, p := range rec.Progress {
			if !p.Done {
				path := rec.part(i)
				f, close, identity, err := openStable(path, true, false)
				if os.IsNotExist(err) {
					continue
				}
				if err != nil {
					return clone(rec), err
				}
				if p.Identity != "" && identity != p.Identity {
					close()
					return clone(rec), fmt.Errorf("PART_REPLACED")
				}
				if p.Identity == "" {
					stat, err := f.Stat()
					if err != nil || stat.Size() != 0 {
						close()
						return clone(rec), fmt.Errorf("UNCLAIMED_PART_NOT_EMPTY")
					}
				}
				err = removeOpen(f)
				close()
				if err != nil {
					return clone(rec), err
				}
			}
		}
		if err = os.Remove(filepath.Join(r.dir, id+".json")); err != nil && !os.IsNotExist(err) {
			return clone(rec), err
		}
		delete(r.records, id)
		rec.State = "cancelled"
		return clone(rec), nil
	default:
		return Record{}, fmt.Errorf("INVALID_ACTION")
	}
	if rec.State == "paused" {
		r.closeParts(rec)
	}
	if err = r.save(rec); err != nil {
		return clone(rec), err
	}
	return clone(rec), nil
}
func (r *Receiver) closeParts(rec *Record) {
	for i := range rec.Progress {
		path := rec.part(i)
		if part := r.parts[path]; part != nil {
			part.close()
			delete(r.parts, path)
		}
	}
}
func (r *Receiver) PauseAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rec := range r.records {
		r.closeParts(rec)
		if rec.State == "running" {
			rec.State = "paused"
			_ = r.save(rec)
		}
	}
}
func (r *Receiver) PauseOwner(owner string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rec := range r.records {
		if rec.Owner == owner {
			r.closeParts(rec)
			if rec.State == "running" {
				rec.State = "paused"
				_ = r.save(rec)
			}
		}
	}
}
func (r *Receiver) PauseRole(owner string, role int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rec := range r.records {
		if rec.Owner == owner && rec.RequiredRole > role {
			r.closeParts(rec)
			if rec.State == "running" {
				rec.State = "paused"
				_ = r.save(rec)
			}
		}
	}
}
func (r *Receiver) List(owner string) []Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Record
	for _, rec := range r.records {
		if rec.Owner == owner {
			out = append(out, clone(rec))
		}
	}
	return out
}

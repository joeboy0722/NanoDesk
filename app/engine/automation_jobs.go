package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"kvm/core/auth"
)

type WorkItem struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	State string `json:"state"`
	Label string `json:"label"`
}

func (p *Peer) humanJobs(r AutomationReply) (any, error) {
	role := p.automationRole()
	if role < auth.RoleStandard {
		return nil, fmt.Errorf("PERMISSION_DENIED")
	}
	var args struct {
		ID     string
		Kind   string
		Action string
	}
	if json.Unmarshal(r.Args, &args) != nil {
		return nil, fmt.Errorf("INVALID_ARGUMENTS")
	}
	if r.Action == "human_jobs" {
		var out []WorkItem
		if role == auth.RoleAdmin {
			s := p.engine.shellManager()
			s.mu.Lock()
			if w := s.owners[p.automationOwner]; w != nil {
				for _, j := range w.jobs {
					out = append(out, WorkItem{j.ID, "shell", j.State, "PowerShell " + j.Error})
				}
			}
			s.mu.Unlock()
		}
		t, err := p.engine.transferManager()
		if err != nil {
			return nil, err
		}
		for _, rec := range t.receiver.List(p.automationOwner) {
			if int(role) >= rec.RequiredRole {
				out = append(out, WorkItem{rec.ID, "remote_transfer", rec.State, rec.Destination})
			}
		}
		t.mu.Lock()
		for _, o := range t.offers {
			if o.Owner == p.automationOwner && int(role) >= o.Role {
				out = append(out, WorkItem{o.ID, "remote_source", o.State, o.Manifest.Source})
			}
		}
		t.mu.Unlock()
		return out, nil
	}
	if args.Kind == "shell" {
		if role != auth.RoleAdmin {
			return nil, fmt.Errorf("PERMISSION_DENIED")
		}
		s := p.engine.shellManager()
		switch args.Action {
		case "output":
			return s.output(p.automationOwner, args.ID, 0)
		case "cancel":
			return s.cancel(p.automationOwner, args.ID)
		case "remove":
			s.mu.Lock()
			defer s.mu.Unlock()
			w := s.owners[p.automationOwner]
			if w == nil || w.jobs[args.ID] == nil {
				return nil, fmt.Errorf("JOB_NOT_FOUND")
			}
			if w.current == w.jobs[args.ID] {
				return nil, fmt.Errorf("JOB_RUNNING")
			}
			delete(w.jobs, args.ID)
			return map[string]bool{"removed": true}, nil
		}
	}
	if args.Kind == "remote_transfer" {
		t, err := p.engine.transferManager()
		if err != nil {
			return nil, err
		}
		rec, err := t.receiver.Status(p.automationOwner, args.ID)
		if err != nil {
			return nil, err
		}
		if int(role) < rec.RequiredRole {
			return nil, fmt.Errorf("PERMISSION_DENIED")
		}
		return t.receiver.Change(p.automationOwner, args.ID, args.Action)
	}
	if args.Kind == "remote_source" {
		if role != auth.RoleAdmin {
			return nil, fmt.Errorf("PERMISSION_DENIED")
		}
		data, _ := json.Marshal(fileArgs{ID: args.ID, Kind: "source", Action: args.Action})
		return p.automationFiles(AutomationReply{Action: "work_change", Args: data})
	}
	return nil, fmt.Errorf("INVALID_ACTION")
}
func (e *Engine) HumanWorkList(ctx context.Context, sid string) ([]WorkItem, error) {
	p := e.get(sid)
	if p == nil {
		return nil, fmt.Errorf("REMOTE_OFFLINE")
	}
	t, err := e.transferManager()
	if err != nil {
		return nil, err
	}
	var out []WorkItem
	seen := map[string]bool{}
	t.mu.Lock()
	for _, j := range t.jobs {
		if j.Owner == p.automationOwner {
			out = append(out, WorkItem{j.ID, "transfer", j.State, fmt.Sprintf("%s → %s (%d/%d) %s", j.Args.Source, j.Args.Destination, j.Completed, j.Total, j.Error)})
			seen[j.ID] = true
		}
	}
	t.mu.Unlock()
	raw, err := e.AutomationCall(ctx, sid, "", 0, "human_jobs", map[string]any{})
	if err != nil {
		return out, err
	}
	var remote []WorkItem
	if err = json.Unmarshal(raw, &remote); err != nil {
		return out, err
	}
	for _, j := range remote {
		if !seen[j.ID] {
			out = append(out, j)
		}
	}
	return out, nil
}
func (e *Engine) HumanWorkAction(ctx context.Context, sid, id, kind, action string) (any, error) {
	if kind == "transfer" {
		return e.AutomationTransfer(ctx, sid, id, action)
	}
	raw, err := e.AutomationCall(ctx, sid, "", 0, "human_job_action", map[string]any{"id": id, "kind": kind, "action": action})
	if err != nil {
		return nil, err
	}
	return raw, nil
}

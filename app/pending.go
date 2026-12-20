package main

import "time"

type pendingConnection struct {
	tab, target, password, server string
	deadline                      time.Time
}

func (p *pendingConnection) begin(tab, target, server string, now time.Time) {
	*p = pendingConnection{tab: tab, target: target, server: server, deadline: now.Add(15 * time.Second)}
}

func (p pendingConnection) matches(attempt string) bool {
	return p.tab != "" && p.tab == attempt
}

func (p pendingConnection) expired(now time.Time) bool {
	return p.tab != "" && !now.Before(p.deadline)
}

func (p *pendingConnection) clear() {
	*p = pendingConnection{}
}

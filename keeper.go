package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
)

type keeperStatus struct {
	Enabled bool              `json:"enabled"`
	Busy    bool              `json:"busy,omitempty"`
	Error   string            `json:"error,omitempty"`
	Keys    map[string]string `json:"keys,omitempty"`
}
type observation struct{ hash, execution string }
type keeperSync struct {
	client *keeperClient
	cancel context.CancelFunc
	report atomic.Pointer[keeperStatus]
	queue  chan observation
	wake   chan struct{}
	file   string
}

func startKeeper(g *guard, dir string) *keeperSync {
	cfg, readErr := g.readSettings()
	if readErr == nil && !cfg.Enabled {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	c, err := newKeeperClient(cfg.URL)
	if readErr != nil {
		err = readErr
	}
	k := &keeperSync{client: c, cancel: cancel, file: filepath.Join(dir, "keeper.json")}
	if err != nil {
		k.report.Store(&keeperStatus{Enabled: true, Error: err.Error()})
		return k
	}
	c.password = cfg.Password
	c.useEnvironment = cfg.environmentPassword()
	k.queue = make(chan observation, 256)
	k.wake = make(chan struct{}, 1)
	k.report.Store(&keeperStatus{Enabled: true})
	go k.run(ctx, g)
	return k
}

func (k *keeperSync) status(method string) managementResponse {
	if k == nil {
		return apiJSON(200, keeperStatus{})
	}
	if method == "POST" && k.client != nil {
		k.schedule()
		return apiJSON(202, keeperStatus{Enabled: true, Busy: true})
	}
	return apiJSON(200, k.report.Load())
}

func (k *keeperSync) schedule() {
	select {
	case k.wake <- struct{}{}:
	default:
	}
}

// CPA forwards a copy after execution. Keep only the fingerprint and the
// execution UUID. Neither usage delivery nor local writes wait for Keeper.
func (k *keeperSync) observe(raw []byte) {
	var event struct {
		APIKey, RequestID, AccessProvider string
		IsNativeKey                       bool
	}
	if json.Unmarshal(raw, &event) != nil || event.IsNativeKey || event.AccessProvider != keeperProvider || len(event.RequestID) != 36 || event.APIKey == "" {
		return
	}
	select {
	case k.queue <- observation{fingerprint(event.APIKey), event.RequestID}:
	default:
	}
}

type binding struct {
	ID        string `json:"id"`
	Execution string `json:"execution"`
	AliasHash string `json:"aliasHash,omitempty"`
}
type keeperCache struct {
	Server string             `json:"server"`
	Links  map[string]binding `json:"links"`
}

func (g *guard) labels() map[string]string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.refresh() {
		return nil
	}
	labels := make(map[string]string, len(g.keys))
	for hash := range g.keys {
		labels[hash] = g.policies[hash].Label
	}
	return labels
}

// Worker-owned state. A saved row number alone is never proof of identity.
type syncState struct {
	keeperCache
	pending  map[string]sample
	verified map[string]bool
}

// Keep an older execution while new requests arrive faster than Keeper ingests
// them. Retire a missing sample instead of polling an expired export forever.
type sample struct {
	first, latest string
	misses        int
}

func (s *syncState) add(e observation) {
	if s.verified[e.hash] {
		return
	}
	p, found := s.pending[e.hash]
	if !found {
		if len(s.pending) >= 4096 {
			return
		}
		p.first = e.execution
	}
	p.latest = e.execution
	s.pending[e.hash] = p
}

func (k *keeperSync) run(ctx context.Context, g *guard) {
	s := syncState{pending: map[string]sample{}, verified: map[string]bool{}}
	data, err := os.ReadFile(k.file)
	if err != nil || json.Unmarshal(data, &s.keeperCache) != nil || s.Server != fingerprint(k.client.base) || s.Links == nil {
		s.keeperCache = keeperCache{fingerprint(k.client.base), map[string]binding{}}
	}
	for hash, b := range s.Links {
		s.add(observation{hash, b.Execution})
	}
	saved := maps.Clone(s.Links)
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	var retry time.Time
	var failures int
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-k.queue:
			s.add(e)
			continue
		case <-k.wake:
		case <-ticker.C:
			if time.Now().Before(retry) || (len(s.pending) == 0 && failures == 0) {
				continue
			}
		}
		if ctx.Err() != nil {
			return
		}
		k.report.Store(&keeperStatus{Enabled: true, Busy: true})
		status := &keeperStatus{Enabled: true, Keys: map[string]string{}}
		err := s.sync(ctx, k.client, g.labels(), status.Keys)
		if ctx.Err() != nil {
			return
		}
		if !maps.Equal(saved, s.Links) {
			if saveJSON(k.file, s.keeperCache) != nil {
				err = errors.New("Не удалось сохранить связи Keeper")
			} else {
				saved = maps.Clone(s.Links)
			}
		}
		if err != nil {
			status.Error = err.Error()
			failures = min(failures+1, 5)
			retry = time.Now().Add((10 * time.Second) << (failures - 1))
		} else {
			failures = 0
			retry = time.Time{}
		}
		k.report.Store(status)
	}
}

func (s *syncState) sync(ctx context.Context, c *keeperClient, labels, states map[string]string) error {
	if labels == nil {
		return errors.New("Не удалось прочитать подписи Api Key Manager")
	}
	aliases, err := c.identities(ctx)
	if err != nil {
		return err
	}
	for hash, b := range s.Links {
		if _, ok := labels[hash]; !ok {
			delete(s.Links, hash)
			delete(s.verified, hash)
			continue
		}
		if _, ok := aliases[b.ID]; !ok {
			delete(s.verified, hash)
		}
	}
	if len(s.pending) > 0 {
		events, err := c.events(ctx)
		if err != nil {
			return err
		}
		ids := map[string]string{}
		for _, event := range events {
			if event.Execution == "" || event.ID == "" {
				continue
			}
			if prev, ok := ids[event.Execution]; ok && prev != event.ID {
				ids[event.Execution] = ""
			} else {
				ids[event.Execution] = event.ID
			}
		}
		for hash, p := range s.pending {
			if _, ok := labels[hash]; !ok {
				delete(s.pending, hash)
				continue
			}
			exec := p.first
			if ids[exec] == "" {
				exec = p.latest
			}
			id := ids[exec]
			if _, ok := aliases[id]; !ok {
				p.misses++
				if p.misses >= 6 {
					delete(s.pending, hash)
					if p.first != p.latest {
						s.add(observation{hash, p.latest})
					}
				} else {
					s.pending[hash] = p
				}
				continue
			}
			b := s.Links[hash]
			if b.ID != id {
				b = binding{ID: id}
			}
			b.Execution = exec
			s.Links[hash] = b
			s.verified[hash] = true
			delete(s.pending, hash)
		}
	}
	counts := map[string]int{}
	for hash, b := range s.Links {
		if s.verified[hash] {
			counts[b.ID]++
		}
	}
	for hash, label := range labels {
		b := s.Links[hash]
		current, found := aliases[b.ID]
		switch {
		case !s.verified[hash] || !found:
			states[hash] = "waiting"
		case counts[b.ID] != 1:
			states[hash] = "conflict"
		case len([]rune(label)) > 128 || strings.IndexFunc(label, unicode.IsControl) >= 0:
			states[hash] = "invalid"
		case current == label:
			states[hash] = "synced"
		case current != "" && b.AliasHash != fingerprint(current):
			states[hash] = "conflict"
		default:
			if err := c.patch(ctx, b.ID, label); err != nil {
				return err
			}
			b.AliasHash = fingerprint(label)
			s.Links[hash] = b
			states[hash] = "synced"
		}
	}
	return nil
}

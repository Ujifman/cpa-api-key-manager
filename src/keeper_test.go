package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const execution = "6b748be3-b7f2-4c63-8cb1-786ce205d12b"

func TestKeeperSettings(t *testing.T) {
	pluginShutdown()
	t.Cleanup(pluginShutdown)
	f := fixture(t)
	t.Setenv("CPA_API_KEY_MANAGER_CONFIG", f.config)
	t.Setenv("CPA_API_KEY_MANAGER_DATA_DIR", filepath.Dir(f.file))
	t.Setenv("CPA_API_KEY_MANAGER_KEEPER_URL", "")
	t.Setenv("CPA_API_KEY_MANAGER_KEEPER_PASSWORD", "env-secret")
	register := func() *guard {
		pluginShutdown()
		if _, err := pluginCall("plugin.register", nil); err != nil {
			t.Fatal(err)
		}
		return active.Load()
	}
	g := register()
	check := func(body string, code int, want string) {
		t.Helper()
		method := "PUT"
		if body == "" {
			method = "GET"
		}
		res := g.manageSettings(managementRequest{Method: method, Body: []byte(body)})
		data := string(res.Body)
		if res.StatusCode != code || !strings.Contains(data, want) || strings.Contains(data, "secret") {
			t.Fatalf("bad settings response %d", res.StatusCode)
		}
		var settings map[string]any
		if code == 200 && (json.Unmarshal(res.Body, &settings) != nil || settings["dataDir"] != filepath.Dir(f.file)) {
			t.Fatal("settings response must show the active data directory")
		}
	}
	check("", 200, `"enabled":false`)
	check(`{"enabled":false,"dataDir":"/other"}`, 400, "error")
	check(`{"enabled":true,"url":"http://example.org"}`, 400, "error")
	check(`{"enabled":true,"url":"http://127.0.0.1:1","password":"ui-secret"}`, 200, `"restartRequired":true`)
	if info, err := os.Stat(g.settingsFile()); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("settings permissions")
	}
	check("", 200, `"hasPassword":true`)
	g = register()
	check("", 200, `"restartRequired":false`)
	if !g.subscribed || g.keeper.Load().client.password != "ui-secret" {
		t.Fatal("lost saved settings")
	}
	check(`{"enabled":true,"url":"http://127.0.0.1:1"}`, 200, `"hasPassword":true`)
	check(`{"enabled":true,"url":"http://127.0.0.1:2"}`, 200, `"hasPassword":false`)
	c := g.keeper.Load().client
	if c.password != "" || c.useEnvironment {
		t.Fatal("reused password on another host")
	}
	check(`{"enabled":false}`, 200, `"enabled":false`)
	if g.keeper.Load() != nil || !auth(g, key).Authenticated {
		t.Fatal("disable")
	}
	g = register()
	if g.subscribed {
		t.Fatal("unexpected subscription")
	}
}

func TestOptionalKeeper(t *testing.T) {
	for _, base := range []string{"", "http://example.invalid", "https://user:pass@example.invalid"} {
		t.Run(base, func(t *testing.T) {
			pluginShutdown()
			t.Cleanup(pluginShutdown)
			fixtureGuard := fixture(t)
			t.Setenv("CPA_API_KEY_MANAGER_CONFIG", fixtureGuard.config)
			t.Setenv("CPA_API_KEY_MANAGER_DATA_DIR", filepath.Dir(fixtureGuard.file))
			t.Setenv("CPA_API_KEY_MANAGER_KEEPER_URL", base)
			res, err := pluginCall("plugin.register", nil)
			if err != nil || res.(map[string]any)["capabilities"].(map[string]bool)["usage_plugin"] {
				t.Fatal("unexpected usage subscription")
			}
			g := active.Load()
			if (base == "") != (g.keeper.Load() == nil) {
				t.Fatal("unexpected integration state")
			}
			if !auth(g, key).Authenticated {
				t.Fatal("client unavailable")
			}
			patch(t, g, `"label":"Тест"`, 200)
			patch(t, g, `"disabled":true`, 200)
			if auth(g, key).DenyStatusCode != 403 {
				t.Fatal("disabled key accepted")
			}
		})
	}
}

func TestKeeperDoesNotBlockGuard(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-release
		http.Error(w, "private error", 503)
	}))
	defer server.Close()
	defer close(release)
	t.Setenv("CPA_API_KEY_MANAGER_KEEPER_URL", server.URL)
	g := fixture(t)
	g.keeper.Store(startKeeper(g, filepath.Dir(g.file)))
	defer g.keeper.Load().cancel()
	patch(t, g, `"label":"First"`, 200)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("sync not started")
	}
	patch(t, g, `"disabled":true`, 200)
	patch(t, g, `"label":"Next"`, 200)
	if auth(g, key).DenyStatusCode != 403 || !auth(g, "second").Authenticated {
		t.Fatal("authentication affected")
	}
	if g.keeper.Load().status("POST").StatusCode != 202 {
		t.Fatal("manual sync failed")
	}
	if !bytes.Contains(g.manage(managementRequest{Method: "GET"}).Body, []byte("Next")) {
		t.Fatal("local label lost")
	}
}

func TestKeeperMatchesOnlyVerifiedExecution(t *testing.T) {
	t.Setenv("CPA_API_KEY_MANAGER_KEEPER_PASSWORD_FILE", "")
	t.Setenv("CPA_API_KEY_MANAGER_KEEPER_PASSWORD", "test-pass")
	var alias string
	var patches int
	var events []keeperEvent
	var mu sync.Mutex
	setEvents := func(rows ...keeperEvent) { mu.Lock(); defer mu.Unlock(); events = rows }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("X-CPA-Usage-Keeper-Request") != "fetch" {
			t.Error("missing intent header")
		}
		if r.URL.Path == "/api/v1/auth/login" {
			var login map[string]string
			if json.NewDecoder(r.Body).Decode(&login) != nil || login["password"] != "test-pass" {
				t.Error("login")
			}
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "ok", Path: "/"})
			return
		}
		if _, err := r.Cookie("session"); err != nil {
			w.WriteHeader(401)
			return
		}
		row := keeperRow{ID: "19", SourceType: "plugin", AccessProvider: keeperProvider, KeyAlias: alias}
		switch r.URL.Path {
		case "/api/v1/usage/api-keys":
			json.NewEncoder(w).Encode(map[string]any{"items": []keeperRow{row, {ID: "3", SourceType: "native"}, {ID: "4", SourceType: "plugin", AccessProvider: "plugin:other:other"}}})
		case "/api/v1/usage/events/export":
			json.NewEncoder(w).Encode(map[string]any{"events": events})
		case "/api/v1/usage/api-keys/19":
			if r.Method != "PATCH" {
				t.Error("expected PATCH")
			}
			var change map[string]string
			if json.NewDecoder(r.Body).Decode(&change) != nil || len(change) != 1 {
				t.Error("bad patch")
			}
			patches++
			alias = change["keyAlias"]
			row.KeyAlias = alias
			json.NewEncoder(w).Encode(row)
		default:
			t.Error("wrong target")
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	client, err := newKeeperClient(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client.useEnvironment = true
	hash := fingerprint(key)
	s := syncState{keeperCache: keeperCache{Links: map[string]binding{}}, pending: map[string]sample{}, verified: map[string]bool{}}
	s.add(observation{hash, execution})
	syncLabel := func(label, want string, n int) {
		t.Helper()
		states := map[string]string{}
		if err := s.sync(context.Background(), client, map[string]string{hash: label}, states); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		if states[hash] != want || patches != n {
			t.Fatalf("got %v, %d patches", states, patches)
		}
	}
	for _, id := range []string{"", "3", "4"} {
		setEvents(keeperEvent{execution, id})
		syncLabel("Отдел", "waiting", 0)
	}
	setEvents(keeperEvent{execution, "19"}, keeperEvent{execution, "4"})
	syncLabel("Отдел", "waiting", 0)
	setEvents(keeperEvent{execution, "19"})
	syncLabel("Отдел", "synced", 1)
	syncLabel("Отдел", "synced", 1)
	syncLabel(strings.Repeat("я", 129), "invalid", 1)
	syncLabel("Новая", "synced", 2)
	syncLabel("", "synced", 3)
	mu.Lock()
	alias = "Ручная"
	mu.Unlock()
	syncLabel("Другая", "conflict", 3)
}

func TestKeeperCacheIsolation(t *testing.T) {
	g := fixture(t)
	dir := filepath.Dir(g.file)
	write(t, filepath.Join(dir, "keeper.json"), "{")
	t.Setenv("CPA_API_KEY_MANAGER_KEEPER_URL", "http://127.0.0.1:1")
	k := startKeeper(g, dir)
	defer k.cancel()
	k.schedule()
	deadline := time.Now().Add(2 * time.Second)
	for k.report.Load().Error == "" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if k.report.Load().Error == "" || !auth(g, key).Authenticated {
		t.Fatal("offline status or login")
	}
	if _, err := os.Stat(g.file); !os.IsNotExist(err) {
		t.Fatal("sync wrote guard state")
	}
}

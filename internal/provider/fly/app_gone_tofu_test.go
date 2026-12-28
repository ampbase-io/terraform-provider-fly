package fly

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// TestAppGone_DestroyKilledBeforeItSavedConverges: a destroy that deleted the
// app and died before saving its state leaves the address and the secret in a
// state whose app is gone. The next destroy has to finish. The kill is played
// by putting back the state from before the destroy.
//
// Its negative controls are removing the appGone call from either Read: the
// second destroy fails at refresh, as every one after it would.
func TestAppGone_DestroyKilledBeforeItSavedConverges(t *testing.T) {
	t.Parallel()
	h := newTofuHarness(t)
	fly := newAppFly(t)
	h.fly = &tofuFly{Server: fly.Server}
	h.writeModule(t, `
resource "fly_app" "org" {
  name = "ampbase-org-test"
}

resource "fly_ip" "flycast" {
  app  = fly_app.org.name
  type = "private_v6"
}

resource "fly_secret" "key" {
  app              = fly_app.org.name
  name             = "KEY"
  value_wo         = "v"
  value_wo_version = "1"
}
`)
	h.mustApply(t)

	statePath := filepath.Join(h.dir, "terraform.tfstate")
	saved, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	h.mustDestroy(t)
	if fly.exists() {
		t.Fatal("the first destroy left the app")
	}
	if err := os.WriteFile(statePath, saved, 0o600); err != nil {
		t.Fatalf("put the unsaved state back: %v", err)
	}

	h.mustDestroy(t)
	if out, err := h.tofu(t, "state", "list"); err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("state after the second destroy = %q (%v), want nothing", out, err)
	}
}

func (h *tofuHarness) mustDestroy(t *testing.T) {
	t.Helper()
	if out, err := h.tofu(t, "destroy", "-input=false", "-auto-approve", "-no-color"); err != nil {
		t.Fatalf("destroy: %v\n%s", err, out)
	}
}

// appFly is the Machines API for one app, its one address and its one secret.
// With the app gone, everything under it answers 404 "app not found".
type appFly struct {
	*httptest.Server

	mu         sync.Mutex
	live       bool
	ip, secret bool
}

func newAppFly(t *testing.T) *appFly {
	t.Helper()
	f := &appFly{}
	f.Server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.Close)
	return f
}

func (f *appFly) exists() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.live
}

func (f *appFly) handle(w http.ResponseWriter, r *http.Request) {
	const app, addr, digest = "/v1/apps/ampbase-org-test", "fdaa:0:1::2", "d1"
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method == http.MethodPost && r.URL.Path == "/v1/apps" {
		f.live = true
		w.WriteHeader(http.StatusCreated)
		return
	}
	if !f.live {
		writeErr(w, http.StatusNotFound, "app not found")
		return
	}
	secret := map[string]string{"name": "KEY", "digest": digest}
	switch r.Method + " " + r.URL.Path {
	case "GET " + app:
		writeJSON(w, http.StatusOK, map[string]any{"id": "app-1", "name": "ampbase-org-test", "organization": map[string]string{"slug": "test-org"}, "internal_numeric_id": 7})
	case "DELETE " + app:
		f.live = false
		w.WriteHeader(http.StatusAccepted)
	case "POST " + app + "/ip_assignments":
		f.ip = true
		writeJSON(w, http.StatusOK, map[string]string{"ip": addr})
	case "GET " + app + "/ip_assignments":
		writeJSON(w, http.StatusOK, map[string]any{"ips": present(f.ip, map[string]string{"ip": addr})})
	case "DELETE " + app + "/ip_assignments/" + addr:
		f.ip = false
		w.WriteHeader(http.StatusNoContent)
	case "POST " + app + "/secrets":
		f.secret = true
		writeJSON(w, http.StatusOK, map[string]any{"secrets": []any{secret}, "Version": 1})
	case "GET " + app + "/secrets":
		writeJSON(w, http.StatusOK, map[string]any{"secrets": present(f.secret, secret)})
	case "DELETE " + app + "/secrets/KEY":
		f.secret = false
		w.WriteHeader(http.StatusOK)
	default:
		writeErr(w, http.StatusNotImplemented, r.Method+" "+r.URL.Path)
	}
}

func present(is bool, v map[string]string) []any {
	if !is {
		return []any{}
	}
	return []any{v}
}

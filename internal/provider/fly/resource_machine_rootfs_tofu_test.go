package fly

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMachineRootfs_PlansAgainstRealTofu holds what the block does to machines
// that already exist: state written before the provider knew the block plans no
// change, adding it is an update in place, and removing it is another.
func TestMachineRootfs_PlansAgainstRealTofu(t *testing.T) {
	t.Parallel()
	h := newTofuHarness(t)

	h.writeRootfsMachine(t, "")
	h.mustApply(t)
	h.dropRootfsFromState(t)
	id := h.fly.live()["0"].id

	if got := h.planActions(t); len(got) != 0 {
		t.Fatalf("plan of a machine with no rootfs block = %v, want none", got)
	}

	update := map[string]string{"fly_machine.org": "update"}
	for _, step := range []struct{ name, block, sent string }{
		{"add", `rootfs {
    size_gb = 20
    persist = "always"
  }`, `{"persist":"always","size_gb":20}`},
		{"remove", "", ""},
	} {
		h.writeRootfsMachine(t, step.block)
		if got := h.planActions(t); !mapsEqual(got, update) {
			t.Errorf("%s: plan = %v, want %v", step.name, got, update)
		}
		h.mustApply(t)
		if got := h.fly.live()["0"]; got.id != id || got.rootfs != step.sent {
			t.Errorf("%s: machine %s was sent rootfs %q, want machine %s sent %q", step.name, got.id, got.rootfs, id, step.sent)
		}
		if got := h.planActions(t); len(got) != 0 {
			t.Errorf("%s: plan after the apply = %v, want none", step.name, got)
		}
	}
}

// TestMachineRootfs_BadValuesFailTheRealPlan holds the two validators.
func TestMachineRootfs_BadValuesFailTheRealPlan(t *testing.T) {
	t.Parallel()
	h := newTofuHarness(t)

	for attr, line := range map[string]string{
		"rootfs.size_gb": `size_gb = 0`,
		"rootfs.persist": `persist = "forever"`,
	} {
		h.writeRootfsMachine(t, "rootfs {\n    "+line+"\n  }")
		out, err := h.tofu(t, "plan", "-input=false", "-no-color")
		if err == nil || !strings.Contains(out, "Attribute "+attr) {
			t.Errorf("plan with %s: err %v, want it refused on %s:\n%s", line, err, attr, out)
		}
	}
}

func (h *tofuHarness) writeRootfsMachine(t *testing.T, block string) {
	t.Helper()
	h.writeModule(t, fmt.Sprintf(`
resource "fly_machine" "org" {
  app   = "ampbase-org-test"
  image = "img:v1"
  env   = { SLOT = "0" }
  %s
}
`, block))
}

// dropRootfsFromState rewrites the state as a provider without the block left
// it: with no rootfs key, where this one writes a null.
func (h *tofuHarness) dropRootfsFromState(t *testing.T) {
	t.Helper()
	path := filepath.Join(h.dir, "terraform.tfstate")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]any
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	instance := state["resources"].([]any)[0].(map[string]any)["instances"].([]any)[0].(map[string]any)
	attrs := instance["attributes"].(map[string]any)
	if _, ok := attrs["rootfs"]; !ok {
		t.Fatal("state has no rootfs key to drop: the old shape is no longer what this rewrites")
	}
	delete(attrs, "rootfs")
	if raw, err = json.Marshal(state); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

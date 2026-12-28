package fly

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ampbase-io/terraform-provider-fly/flyio"
)

// TestRead_OnlyAMissingAppDropsWhatIsUnderIt: a refresh removes an address or
// a secret when its app is gone, and keeps it, with an error, on every other
// failure. The expired-token rows are what Fly answered on 2026-12-25 for an
// app that exists: 404 on ip_assignments, 403 on the app. The negative control
// is dropping GetApp from appGone, and those rows lose a live address.
func TestRead_OnlyAMissingAppDropsWhatIsUnderIt(t *testing.T) {
	t.Parallel()
	for _, kind := range []struct {
		name, list string
		resource   func(*providerData) resource.Resource
		state      any
	}{
		{"ip", "/v1/apps/a/ip_assignments", func(pd *providerData) resource.Resource { return &ipResource{pd: pd} },
			&ipResourceModel{ID: types.StringValue("fdaa::1"), App: types.StringValue("a"), Type: types.StringValue("private_v6"), Address: types.StringValue("fdaa::1")}},
		{"secret", "/v1/apps/a/secrets", func(pd *providerData) resource.Resource { return &secretResource{pd: pd} },
			&secretResourceModel{ID: types.StringValue("a/S"), App: types.StringValue("a"), Name: types.StringValue("S"), ValueWOVersion: types.StringValue("1"), Digest: types.StringValue("d")}},
	} {
		for _, tc := range []struct {
			name      string
			list, app int
			dropped   bool
		}{
			{"app gone", http.StatusNotFound, http.StatusNotFound, true},
			{"expired token, app live", http.StatusNotFound, http.StatusForbidden, false},
			{"unauthorized, app live", http.StatusNotFound, http.StatusUnauthorized, false},
			{"listing 404s, app live", http.StatusNotFound, http.StatusOK, false},
			{"listing refused", http.StatusForbidden, http.StatusNotFound, false},
		} {
			t.Run(kind.name+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch {
					case r.Method == http.MethodGet && r.URL.Path == kind.list:
						writeErr(w, tc.list, "listing")
					case r.Method == http.MethodGet && r.URL.Path == "/v1/apps/a":
						writeJSON(w, tc.app, map[string]any{"id": "a", "name": "a"})
					default:
						t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
						http.NotFound(w, r)
					}
				}))
				t.Cleanup(srv.Close)
				expectRefresh(t, srv.URL, kind.resource, kind.state, tc.dropped)
			})
		}
	}
}

// expectRefresh reads state through a resource whose client talks to url, and
// holds the outcome to one of two: dropped from state without an error, or kept
// with one.
func expectRefresh(t *testing.T, url string, of func(*providerData) resource.Resource, model any, dropped bool) {
	t.Helper()
	client, err := flyio.New("org", flyio.WithToken("t"), flyio.WithBaseURL(url))
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	r := of(&providerData{client: client, orgSlug: "org"})
	var schema resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &schema)
	state := tfsdk.State{Schema: schema.Schema}
	if diags := state.Set(t.Context(), model); diags.HasError() {
		t.Fatalf("build state: %v", diags)
	}
	resp := &resource.ReadResponse{State: state}
	r.Read(t.Context(), resource.ReadRequest{State: state}, resp)

	if got := resp.State.Raw.IsNull(); got != dropped {
		t.Errorf("dropped from state = %v, want %v", got, dropped)
	}
	if got := resp.Diagnostics.HasError(); got == dropped {
		t.Errorf("errored = %v with dropped = %v; a refresh that keeps it must say why: %v", got, dropped, resp.Diagnostics)
	}
}

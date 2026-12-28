package fly

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// TestRead_OnlyAConfirmedMissingCertIsDropped: a refresh removes a certificate,
// and the validation of one, when Fly answers 404 for it to a token that can
// list the app's certificates, or when the app is gone. The expired-token row
// is what Fly answered on 2026-12-28 for a live certificate: 404 on it and on
// the listing, 403 on the app.
//
// Negative controls: drop certGone from either Read and its expired-token row
// loses a live certificate; ask only whether the app can be read, and the row
// whose token cannot see certificates does.
func TestRead_OnlyAConfirmedMissingCertIsDropped(t *testing.T) {
	t.Parallel()
	const app = "/v1/apps/a"
	for _, kind := range []struct {
		name     string
		resource func(*providerData) resource.Resource
		state    any
	}{
		{"cert", func(pd *providerData) resource.Resource { return &certResource{pd: pd} },
			&certResourceModel{ID: types.StringValue("a/h.example.com"), App: types.StringValue("a"), Hostname: types.StringValue("h.example.com"), ARecords: types.ListNull(types.StringType), AAAARecords: types.ListNull(types.StringType)}},
		{"validation", func(pd *providerData) resource.Resource { return &certValidationResource{pd: pd} },
			&certValidationResourceModel{ID: types.StringValue("a/h.example.com"), CertID: types.StringValue("a/h.example.com"), ValidationDependencies: types.SetNull(types.StringType)}},
	} {
		for _, tc := range []struct {
			name            string
			cert, list, app int
			dropped         bool
		}{
			{"cert gone", http.StatusNotFound, http.StatusOK, http.StatusOK, true},
			{"app gone", http.StatusNotFound, http.StatusNotFound, http.StatusNotFound, true},
			{"expired token", http.StatusNotFound, http.StatusNotFound, http.StatusForbidden, false},
			{"token cannot see certificates", http.StatusNotFound, http.StatusNotFound, http.StatusOK, false},
			{"listing refused", http.StatusNotFound, http.StatusForbidden, http.StatusOK, false},
			{"read refused", http.StatusForbidden, http.StatusOK, http.StatusOK, false},
		} {
			t.Run(kind.name+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch r.Method + " " + r.URL.Path {
					case "GET " + app + "/certificates/h.example.com":
						writeErr(w, tc.cert, "app not found")
					case "GET " + app + "/certificates":
						writeJSON(w, tc.list, map[string]any{"certificates": []any{}})
					case "GET " + app:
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

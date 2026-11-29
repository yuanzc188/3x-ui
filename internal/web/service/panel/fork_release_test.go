package panel

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type forkReleaseTransport func(*http.Request) (*http.Response, error)

func (f forkReleaseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestResolveForkUpdate(t *testing.T) {
	const revision = "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"
	const release = `{"tag_name":"v3.11.0-fw3","assets":[{"name":"x-ui-linux-amd64.tar.gz","state":"uploaded"},{"name":"x-ui-linux-amd64.tar.gz.sha256","state":"uploaded"}]}`
	for _, tc := range []struct {
		name       string
		comparison string
		arch       string
		isCurrent  bool
		wantError  string
	}{
		{name: "numbered prerelease", comparison: "ahead", arch: "amd64"},
		{name: "already current", comparison: "identical", arch: "amd64", isCurrent: true},
		{name: "no downgrade", comparison: "behind", arch: "amd64", wantError: "does not build on"},
		{name: "diverged", comparison: "diverged", arch: "amd64", wantError: "does not build on"},
		{name: "asset missing", comparison: "", arch: "arm64", wantError: "no complete Linux arm64 package"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: forkReleaseTransport(func(req *http.Request) (*http.Response, error) {
				var body string
				switch req.URL.String() {
				case forkReleaseAPI + "/releases?per_page=30":
					body = `[{"tag_name":"dev-latest"},{"tag_name":"v9.0.0","draft":true},` + release + `]`
				case forkReleaseAPI + "/compare/" + revision + "...v3.11.0-fw3?per_page=1":
					if tc.comparison == "" {
						t.Fatal("compared a release without the requisite assets")
					}
					body = `{"status":"` + tc.comparison + `"}`
				default:
					t.Fatalf("unexpected GitHub request: %s", req.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			tag, archive, current, err := resolveForkUpdate(t.Context(), client, revision, tc.arch)
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("resolve error = %v, want %q", err, tc.wantError)
				}
			} else if err != nil || tag != "v3.11.0-fw3" || archive != "x-ui-linux-amd64.tar.gz" || current != tc.isCurrent {
				t.Fatalf("resolve = %q, %q, %v, %v", tag, archive, current, err)
			}
		})
	}
}

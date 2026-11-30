package service

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestPublicPackageOnlyDownload(t *testing.T) {
	a := &App{data: t.TempDir(), token: strings.Repeat("a", 32), static: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("ok")}}}
	h := a.HandlerV2()
	for _, tc := range []struct {
		name, platform, lane, filename, jobStatus, resultStatus string
		want int
	}{
		{"mac-dmg", "macos", "macos-test", "Clip.dmg", "succeeded", "succeeded", 200},
		{"mac-pkg", "macos", "macos-test", "Clip.pkg", "succeeded", "succeeded", 200},
		{"simulator", "ios", "ios-simulator", "Clip.zip", "succeeded", "succeeded", 200},
		{"failed-job", "macos", "macos-test", "Clip.dmg", "failed", "succeeded", 409},
		{"unfinished", "ios", "ios-simulator", "Clip.zip", "running", "succeeded", 409},
		{"failed-result", "macos", "macos-test", "Clip.dmg", "succeeded", "failed", 409},
		{"private-log", "macos", "macos-test", "build.log", "succeeded", "succeeded", 404},
		{"wrong-simulator-type", "ios", "ios-simulator", "Clip.ipa", "succeeded", "succeeded", 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := randomID(16)
			out := filepath.Join(a.data, "builds", id, "output")
			if err := os.MkdirAll(out, 0700); err != nil { t.Fatal(err) }
			if err := os.WriteFile(filepath.Join(out, tc.filename), []byte("package-data"), 0600); err != nil { t.Fatal(err) }
			job := BuildJob{ID: id, ProjectID: "clip", Platform: tc.platform, Lane: tc.lane, Status: tc.jobStatus, Result: &BuildResult{Platform: tc.platform, Lane: tc.lane, Status: tc.resultStatus, Artifact: tc.filename}}
			if err := atomicJSON(a.buildJobPath(id), job); err != nil { t.Fatal(err) }
			target := "/api/builds/" + id + "/artifact"
			response := httptest.NewRecorder()
			h.ServeHTTP(response, httptest.NewRequest(http.MethodGet, target, nil))
			if response.Code != tc.want { t.Fatalf("anonymous status = %d, want %d: %s", response.Code, tc.want, response.Body.String()) }
			if tc.want == 200 {
				if response.Body.String() != "package-data" || !strings.Contains(response.Header().Get("Content-Disposition"), tc.filename) { t.Fatalf("incorrect artifact response: %s", response.Body.String()) }
				req := httptest.NewRequest(http.MethodGet, target, nil)
				req.Header.Set("Range", "bytes=0-3")
				partial := httptest.NewRecorder()
				h.ServeHTTP(partial, req)
				if partial.Code != http.StatusPartialContent || partial.Body.String() != "pack" { t.Fatalf("anonymous range response: %d %s", partial.Code, partial.Body.String()) }
			}
		})
	}
}

func TestPublicPackageDownloadRejectsEscapingArtifact(t *testing.T) {
	a := &App{data: t.TempDir(), token: strings.Repeat("a", 32), static: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("ok")}}}
	id := randomID(16)
	out := filepath.Join(a.data, "builds", id, "output")
	if err := os.MkdirAll(out, 0700); err != nil { t.Fatal(err) }
	outside := filepath.Join(a.data, "private.dmg")
	if err := os.WriteFile(outside, []byte("not public"), 0600); err != nil { t.Fatal(err) }
	if err := os.Symlink(outside, filepath.Join(out, "Clip.dmg")); err != nil { t.Fatal(err) }
	job := BuildJob{ID: id, ProjectID: "clip", Platform: "macos", Lane: "macos-test", Status: "succeeded", Result: &BuildResult{Platform: "macos", Lane: "macos-test", Status: "succeeded", Artifact: "Clip.dmg"}}
	if err := atomicJSON(a.buildJobPath(id), job); err != nil { t.Fatal(err) }
	r := httptest.NewRecorder()
	a.HandlerV2().ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/api/builds/"+id+"/artifact", nil))
	if r.Code != http.StatusNotFound { t.Fatalf("escaped artifact status = %d", r.Code) }
}

func TestPublicPackageDownloadDoesNotGrantAdmin(t *testing.T) {
	a := &App{data: t.TempDir(), token: strings.Repeat("a", 32), static: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("ok")}}}
	h := a.HandlerV2()
	id := strings.Repeat("b", 32)
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/admin/session"},
		{http.MethodPost, "/api/projects/clip/internal-builds"},
		{http.MethodDelete, "/api/builds/" + id},
		{http.MethodPost, "/api/builds/" + id + "/simulator-install"},
	} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(tc.method, tc.path, nil))
		if r.Code != http.StatusUnauthorized { t.Errorf("%s %s = %d, want 401", tc.method, tc.path, r.Code) }
	}
}

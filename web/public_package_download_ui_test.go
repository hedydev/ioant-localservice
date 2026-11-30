package web

import (
	"strings"
	"testing"
)

func TestPublicPackageDownloadUI(t *testing.T) {
	for _, name := range []string{"js/releases.js", "js/build-jobs.js"} {
		raw, err := Files.ReadFile(name)
		if err != nil { t.Fatal(err) }
		source := string(raw)
		start := strings.Index(source, "async function downloadInternalArtifact(")
		if start < 0 { t.Fatalf("%s: missing download function", name) }
		end := strings.Index(source[start:], "\n}\n")
		if end < 0 { t.Fatalf("%s: missing download function end", name) }
		body := source[start:start+end]
		if strings.Contains(body, "needAdmin(") || strings.Contains(body, "Authorization") || strings.Contains(body, "state.token") {
			t.Fatalf("%s: public package download must not require admin credentials", name)
		}
		if !strings.Contains(body, "'/api/builds/'+encodeURIComponent(jobID)+'/artifact'") {
			t.Fatalf("%s: missing public artifact URL", name)
		}
	}
}

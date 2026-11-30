package web

import (
	"strings"
	"testing"
)

func TestPublicPackageDownloadUI(t *testing.T) {
	for _, tc := range []struct{ file, marker, id string }{
		{"js/releases.js", "data-history-internal-download", "record.id"},
		{"js/build-jobs.js", "data-download-internal-artifact", "job.id"},
	} {
		raw, err := Files.ReadFile(tc.file)
		if err != nil {
			t.Fatal(err)
		}
		source := string(raw)
		for _, line := range strings.Split(source, "\n") {
			if !strings.Contains(line, "const download=") || !strings.Contains(line, tc.marker) {
				continue
			}
			if !strings.Contains(line, "<a class=") || !strings.Contains(line, "href=\"/api/builds/'+encodeURIComponent("+tc.id+")+'/artifact\" download>") {
				t.Fatalf("%s: expected native anonymous download link", tc.file)
			}
			goto checked
		}
		t.Fatalf("%s: missing download link", tc.file)
	checked:
		for _, forbidden := range []string{"downloadInternalArtifact(", "response.blob()", "准备下载…", "closest('["+tc.marker+"]')"} {
			if strings.Contains(source, forbidden) {
				t.Fatalf("%s: obsolete buffered download flow %q", tc.file, forbidden)
			}
		}
	}
}

package web

import (
	"strings"
	"testing"
)

func TestGuestHistoryDoesNotTreatNetworkFailureAsEmpty(t *testing.T) {
	raw, err := Files.ReadFile("js/projects.js")
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	for _, marker := range []string{"resetHistory(project)", "state.history.releaseKnown=true", "state.history.internalKnown=true", "state.history.errors=errors", "Array.isArray(releaseResult.value)", "Array.isArray(internalResult.value)"} {
		if !strings.Contains(body, marker) {
			t.Fatalf("missing history status guard: %s", marker)
		}
	}
	raw, err = Files.ReadFile("js/releases.js")
	if err != nil {
		t.Fatal(err)
	}
	body = string(raw)
	for _, marker := range []string{"构建记录暂时无法完整读取", "正在读取构建记录", "data-history-retry", "if(!historyKnown()||state.history.errors.length)"} {
		if !strings.Contains(body, marker) {
			t.Fatalf("missing guest status UI: %s", marker)
		}
	}
}

package service

import "testing"

func TestNextLocalAdHocBuildDoesNotReusePublishedNumber(t *testing.T) {
	data := []Release{{ProjectID: "iwb", Platform: "ios", Build: 2724, Delivery: "artifact"}, {ProjectID: "iwb", Platform: "ios", Build: 9000, Delivery: "testflight"}, {ProjectID: "iwb", Platform: "macos", Build: 8000}, {ProjectID: "other", Platform: "ios", Build: 9999}}
	for _, c := range []struct{ source, want int64 }{{2724, 2725}, {2720, 2725}, {2800, 2800}} {
		got, err := nextLocalAdHocBuild("iwb", c.source, data)
		if err != nil || got != c.want {
			t.Fatalf("source=%d got=%d want=%d err=%v", c.source, got, c.want, err)
		}
	}
	if _, err := nextLocalAdHocBuild("iwb", 0, data); err == nil {
		t.Fatal("invalid source accepted")
	}
}

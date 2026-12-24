package service

import (
	"os"
	"os/exec"
	"os/user"
	"reflect"
	"strconv"
	"testing"
)

func TestBuildHostEnvironmentIdentity(t *testing.T) {
	cases := []struct {
		name      string
		env, want []string
		lookup    string
		calls     int
	}{
		{"both omitted", []string{"HOME=/fixture", "SECRET=untouched", "PATH=/path"}, []string{"HOME=/fixture", "SECRET=untouched", "PATH=/path", "USER=actual", "LOGNAME=actual"}, "actual", 1},
		{"preserve explicit usernames", []string{"USER=explicit", "LOGNAME=defined", "PATH=/path"}, []string{"USER=explicit", "LOGNAME=defined", "PATH=/path"}, "actual", 0},
		{"missing logname only", []string{"USER=explicit", "PATH=/path"}, []string{"USER=explicit", "PATH=/path", "LOGNAME=actual"}, "actual", 1},
		{"empty user only", []string{"USER=", "LOGNAME=defined", "PATH=/path"}, []string{"LOGNAME=defined", "PATH=/path", "USER=actual"}, "actual", 1},
		{"both explicitly empty", []string{"USER=", "LOGNAME="}, []string{"USER=actual", "LOGNAME=actual"}, "actual", 1},
		{"lookup failed", []string{"HOME=/not-a-user-source"}, []string{"HOME=/not-a-user-source"}, "", 1},
		{"invalid account result", []string{"HOME=/not-a-user-source"}, []string{"HOME=/not-a-user-source"}, "fake\nVALUE", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			got := withBuildHostIdentity(tc.env, func() string { calls++; return tc.lookup })
			if calls != tc.calls || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v (%d lookups), want %#v (%d)", got, calls, tc.want, tc.calls)
			}
		})
	}
}

func TestBuildHostEnvironmentRealChild(t *testing.T) {
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		t.Skip("system account database unavailable")
	}
	t.Setenv("USER", "")
	t.Setenv("LOGNAME", "")
	cmd := exec.Command("/bin/sh", "-c", `test "$USER" = "$1" && test "$LOGNAME" = "$1"`, "fixture", account.Username)
	cmd.Env = buildHostEnvironment()
	if err := cmd.Run(); err != nil {
		t.Fatalf("child did not receive actual OS account: %v", err)
	}
	if os.Getenv("USER") != "" || os.Getenv("LOGNAME") != "" {
		t.Fatal("parent environment was modified")
	}
}

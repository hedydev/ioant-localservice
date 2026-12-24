package service

import (
	"os"
	"os/user"
	"strconv"
	"strings"
)

// buildHostEnvironment repairs only missing account environment variables for
// subprocesses launched by ILS. launchd/background starts can omit USER and
// LOGNAME, while tools such as XcodeGen rely on them. Do not use HOME/path
// guesses, override existing values, or modify the running server environment.
func buildHostEnvironment() []string {
	return withBuildHostIdentity(os.Environ(), func() string {
		current, err := user.Current()
		if err != nil || current.Uid != strconv.Itoa(os.Getuid()) {
			// Confirm the actual process UID using the system account database.
			current, err = user.LookupId(strconv.Itoa(os.Getuid()))
		}
		if err != nil || current == nil || current.Uid != strconv.Itoa(os.Getuid()) {
			return ""
		}
		return current.Username
	})
}

func withBuildHostIdentity(env []string, currentUsername func() string) []string {
	userValue, lognameValue := "", ""
	for _, item := range env {
		switch {
		case strings.HasPrefix(item, "USER="):
			userValue = strings.TrimPrefix(item, "USER=")
		case strings.HasPrefix(item, "LOGNAME="):
			lognameValue = strings.TrimPrefix(item, "LOGNAME=")
		}
	}
	if userValue != "" && lognameValue != "" {
		return env
	}
	name := currentUsername()
	if name == "" || strings.ContainsAny(name, "\x00\r\n=") {
		return env
	}
	// Remove existing blank instances of the missing keys and append their
	// actual account value; all other environment entries stay untouched.
	out := make([]string, 0, len(env)+2)
	for _, item := range env {
		if (userValue == "" && strings.HasPrefix(item, "USER=")) ||
			(lognameValue == "" && strings.HasPrefix(item, "LOGNAME=")) {
			continue
		}
		out = append(out, item)
	}
	if userValue == "" {
		out = append(out, "USER="+name)
	}
	if lognameValue == "" {
		out = append(out, "LOGNAME="+name)
	}
	return out
}

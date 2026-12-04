package main

import (
	"testing"
	"time"
)

func TestRetentionKeepSetting(t *testing.T) {
	lookup := func(value string, set bool) func(string) (string, bool) {
		return func(name string) (string, bool) {
			if name != "TRANSCRIPT_RETENTION_HOURS" {
				t.Fatalf("unexpected setting %s", name)
			}
			return value, set
		}
	}
	for _, c := range []struct {
		value string
		set   bool
		want  time.Duration
	}{
		{"", false, 7 * 24 * time.Hour},
		{"", true, 7 * 24 * time.Hour},
		{"1", true, time.Hour},
		{"24", true, 24 * time.Hour},
		{"720", true, 720 * time.Hour},
	} {
		if got, err := retentionKeep(lookup(c.value, c.set)); err != nil || got != c.want {
			t.Errorf("%q: %v %v", c.value, got, err)
		}
	}
	for _, bad := range []string{"0", "-1", "721", "7d", "1.5", " 24", "168h", "99999999999999999999"} {
		if _, err := retentionKeep(lookup(bad, true)); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestInvalidRetentionFailsStartup(t *testing.T) {
	t.Setenv("ENABLE_REAL_CALLS", "false")
	t.Setenv("TRANSCRIPT_RETENTION_HOURS", "0")
	if _, err := configuredRouter("development", nil, ""); err == nil {
		t.Fatal("an invalid retention setting must fail startup")
	}
	t.Setenv("TRANSCRIPT_RETENTION_HOURS", "48")
	if _, err := configuredRouter("development", nil, ""); err != nil {
		t.Fatalf("valid retention rejected: %v", err)
	}
}

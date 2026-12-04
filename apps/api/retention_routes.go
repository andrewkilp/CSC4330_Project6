package main

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/andrewkilp/CSC4330_Project6/packages/go/handlers/calls"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/handlers/history"
)

const retentionSweepEvery = 15 * time.Minute

// retentionKeep reads TRANSCRIPT_RETENTION_HOURS: how long an ended call's text is
// kept (#38). Unset or empty means seven days; otherwise a whole number of hours
// from 1 to 720. An invalid value fails startup instead of keeping text forever.
func retentionKeep(lookup func(string) (string, bool)) (time.Duration, error) {
	raw, ok := lookup("TRANSCRIPT_RETENTION_HOURS")
	if !ok || raw == "" {
		return history.DefaultKeep, nil
	}
	hours, err := strconv.Atoi(raw)
	if err != nil || hours < 1 || time.Duration(hours)*time.Hour > history.MaxKeep {
		return 0, errors.New("invalid transcript retention")
	}
	return time.Duration(hours) * time.Hour, nil
}

// startRetention expires ended calls for the life of the process. Without a database
// nothing is stored, so there is nothing to expire.
func startRetention(store calls.DraftStore, keep time.Duration) {
	if nilStore(store) {
		return
	}
	if ex, ok := store.(history.Expirer); ok {
		go (&history.Retention{Store: ex, Keep: keep}).Run(context.Background(), retentionSweepEvery)
	}
}

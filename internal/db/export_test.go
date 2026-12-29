package db

import (
	"testing"
	"time"
)

// SetLockReportEvery changes lockReportEvery until the test ends.
func SetLockReportEvery(t *testing.T, d time.Duration) {
	prev := lockReportEvery
	lockReportEvery = d
	t.Cleanup(func() { lockReportEvery = prev })
}

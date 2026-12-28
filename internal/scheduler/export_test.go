package scheduler

import (
	"testing"
	"time"
)

// WaitForModels makes a tick wait d for the model lists until the test ends.
func WaitForModels(t *testing.T, d time.Duration) {
	was := modelWait
	modelWait = d
	t.Cleanup(func() { modelWait = was })
}

package checks

import (
	"testing"

	"github.com/unkeyed/byname/internal/config"
)

// queueOf is a queue of questions asked on pairs, in the order a run plans
// them: every pair for one question, then the next.
func queueOf(slots, questions int, pairs ...int64) *callQueue {
	q := &callQueue{slots: slots, flying: map[int64]int{}, late: map[int64]bool{}}
	for i := range questions {
		for _, p := range pairs {
			q.waiting = append(q.waiting, call{question: config.Question{ID: int64(i)}, pair: config.Pair{ID: p}})
		}
	}
	return q
}

// takes is the pairs of the next n calls taken with none ending between.
func (q *callQueue) takes(n int) []int64 {
	var out []int64
	for range n {
		out = append(out, q.take(q.next()).pair.ID)
	}
	return out
}

func count(pairs []int64, pair int64) int {
	n := 0
	for _, p := range pairs {
		if p == pair {
			n++
		}
	}
	return n
}

func TestCallsKeepTheirOrderWhileNoAppIsLate(t *testing.T) {
	q := queueOf(8, 3, 1, 2, 3)
	for i, want := range []int64{1, 2, 3, 1, 2, 3, 1, 2, 3} {
		if c := q.take(q.next()); c.pair.ID != want || c.question.ID != int64(i/3) {
			t.Fatalf("call %d is question %d on pair %d, want question %d on pair %d", i, c.question.ID, c.pair.ID, i/3, want)
		}
	}
}

func TestLateAppsLeaveSlotsToTheOthers(t *testing.T) {
	q := queueOf(8, 10, 1, 2, 3)
	q.late[1] = true
	if got := q.takes(8); count(got, 1) != 1 {
		t.Errorf("pairs taken with pair 1 late: %v, want pair 1 once", got)
	}

	// Six late apps of seven: half the slots stay with the one that answers.
	q = queueOf(8, 10, 1, 2, 3, 4, 5, 6, 7)
	for p := range int64(6) {
		q.late[p+1] = true
	}
	if got := q.takes(8); count(got, 7) != 4 {
		t.Errorf("pairs taken with 1 to 6 late: %v, want pair 7 four times", got)
	}

	// One slot has no room to try a late app beside the others.
	q = queueOf(1, 2, 1, 2)
	q.late[1] = true
	if got := q.takes(4); got[0] != 2 || got[1] != 2 || got[2] != 1 || got[3] != 1 {
		t.Errorf("pairs taken in one slot with pair 1 late: %v, want 2 2 1 1", got)
	}
}

func TestLateAppsUseEverySlotOnceNothingElseWaits(t *testing.T) {
	q := queueOf(8, 10, 1)
	q.late[1] = true
	if got := q.takes(8); count(got, 1) != 8 {
		t.Errorf("pairs taken = %v, want all 8 slots used", got)
	}

	// A retry goes before new calls, whichever app is late.
	q = queueOf(8, 10, 1, 2)
	q.late[1], q.late[2] = true, true
	q.flying[2] = 1
	q.putBack(call{pair: config.Pair{ID: 2}, attempt: 1})
	if c := q.take(q.next()); c.attempt != 1 {
		t.Errorf("took a new call on pair %d before the retry", c.pair.ID)
	}
}

func TestOlderSpendCannotReopenACappedQueue(t *testing.T) {
	var out outcome
	out.setSpent(0.05)
	out.setSpent(0.04)
	if got := out.spentSoFar(); got != 0.05 {
		t.Fatalf("late update reduced recorded spend to %v", got)
	}
}

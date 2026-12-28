package service

import (
	"testing"
	"time"
)

func TestTaskDueBetweenChecks(t *testing.T) {
	// 07:59:30 in Vietnam.
	since := time.Date(2027, 1, 4, 0, 59, 30, 0, time.UTC)
	for _, test := range []struct {
		name, expression string
		after            time.Duration
		want             bool
	}{
		{"daily in Vietnam time", "0 0 8 * * *", time.Minute, true},
		{"daily in UTC is not used", "0 0 1 * * *", time.Minute, false},
		{"not reached yet", "0 0 8 * * *", 20 * time.Second, false},
		{"exactly on time", "0 0 8 * * *", 30 * time.Second, true},
		{"missed checks still run", "0 0 8 * * *", 3 * time.Hour, true},
		{"every second", "* * * * * *", time.Minute, true},
		{"interval reached", "@every 1h", time.Minute, true},
		{"interval not reached", "@every 24h", time.Minute, false},
		{"never", "0 0 0 31 2 *", time.Minute, false},
		{"clock went back", "* * * * * *", -time.Minute, false},
	} {
		schedule, err := taskScheduleParser.Parse(test.expression)
		if err != nil {
			t.Fatal(err)
		}
		if got := taskDue(schedule, since, since.Add(test.after)); got != test.want {
			t.Errorf("%s: due = %v", test.name, got)
		}
	}
}

func TestIntervalTaskRunsOncePerInterval(t *testing.T) {
	schedule, err := taskScheduleParser.Parse("@every 5m")
	if err != nil {
		t.Fatal(err)
	}
	last, runs := time.Date(2027, 1, 4, 0, 0, 30, 0, time.UTC), 0
	for range 60 {
		now := last.Add(time.Minute)
		if taskDue(schedule, last, now) {
			runs++
		}
		last = now
	}
	if runs != 12 {
		t.Fatalf("ran %d times in an hour", runs)
	}
}

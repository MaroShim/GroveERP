package benchmark

import (
	"context"
	"testing"
	"time"
)

func TestRunSoakCheck_HermeticStability(t *testing.T) {
	rep, err := RunSoakCheck(
		context.Background(),
		250*time.Millisecond,
		50*time.Millisecond,
		4,
		16,
		func(context.Context) error {
			time.Sleep(1 * time.Millisecond)
			return nil
		},
	)
	if err != nil {
		t.Fatalf("RunSoakCheck failed: %v (report=%+v)", err, rep)
	}
	if rep.Iterations == 0 || rep.Errors != 0 {
		t.Fatalf("unexpected soak report: %+v", rep)
	}
}

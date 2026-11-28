package progress

import (
	"context"
	"testing"
)

func TestReport(t *testing.T) {
	Report(context.Background(), "nobody listening", 1, 2) // no panic
	var got []int
	ctx := With(context.Background(), func(step string, done, total int) {
		if step != "Reading files" || total != 3 {
			t.Errorf("%q %d", step, total)
		}
		got = append(got, done)
	})
	for i := 1; i <= 3; i++ {
		Report(ctx, "Reading files", i, 3)
	}
	if len(got) != 3 || got[2] != 3 {
		t.Errorf("got %v", got)
	}
}

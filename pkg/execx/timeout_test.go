package execx

import (
	"context"
	"runtime"
	"testing"
	"time"
)

func TestTimeoutForPrecedence(t *testing.T) {
	bg := context.Background()
	if got := timeoutFor(bg, 0); got != DefaultTimeout {
		t.Fatalf("no runner bound and no override: got %v, want DefaultTimeout", got)
	}
	if got := timeoutFor(bg, 5*time.Second); got != 5*time.Second {
		t.Fatalf("runner bound must apply without an override: got %v", got)
	}
	ctx := WithTimeout(bg, 30*time.Minute)
	if got := timeoutFor(ctx, 5*time.Second); got != 30*time.Minute {
		t.Fatalf("a context override must beat the runner bound, even when longer: got %v", got)
	}
}

func TestWithTimeoutIgnoresNonPositive(t *testing.T) {
	bg := context.Background()
	for _, d := range []time.Duration{0, -time.Second} {
		if _, ok := TimeoutFrom(WithTimeout(bg, d)); ok {
			t.Fatalf("WithTimeout(%v) must not install an override", d)
		}
	}
}

// The bug this guards against: a Runner built with a short bound clamping a
// caller's longer override back down, which kills apt partway through dpkg.
func TestLocalHonoursLongerOverride(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sleep(1)")
	}
	short := Local{Timeout: 50 * time.Millisecond}

	if _, err := short.Run(context.Background(), "sleep", "0.3"); err == nil {
		t.Fatal("without an override the runner's 50ms bound should cut off a 300ms command")
	}
	ctx := WithTimeout(context.Background(), 5*time.Second)
	res, err := short.Run(ctx, "sleep", "0.3")
	if err != nil || !res.OK() {
		t.Fatalf("the 5s override should let a 300ms command finish: res=%+v err=%v", res, err)
	}
}

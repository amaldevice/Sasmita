package watchdog_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/watchdog"
)

type phaseProbe struct {
	mu    sync.Mutex
	alive bool
}

func (p *phaseProbe) Alive(context.Context) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.alive, nil
}

func (p *phaseProbe) set(alive bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.alive = alive
}

func TestIsHangOnlyTreatsRealProbeFailuresAsHangs(t *testing.T) {
	if watchdog.IsHang(nil) {
		t.Fatal("nil error is a hang")
	}
	if watchdog.IsHang(context.Canceled) || watchdog.IsHang(context.DeadlineExceeded) {
		t.Fatal("shutdown errors must not escalate a freeze")
	}
	if !watchdog.IsHang(errors.New("eval failed")) {
		t.Fatal("a real probe failure is a hang")
	}
}

// A cancelled probe is a shutdown signal, not proof that the renderer hung.
// The detector must keep waiting for the context instead of freezing an
// innocent artifact and reloading the page.
func TestDetectorDoesNotFreezeOnCancelledProbe(t *testing.T) {
	probe := &fakeProbe{errors: []error{context.Canceled}}
	rec := &recorder{live: []string{"plain-b"}}
	d := watchdog.New(probe, rec, rec, rec, watchdog.Config{Timeout: 15 * time.Millisecond, Interval: time.Millisecond})
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	if _, err := d.Watch(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Watch = %v, want the healthy context to expire first", err)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.marked) != 0 || rec.loads != 0 {
		t.Fatalf("shutdown escalated a freeze: marked=%v loads=%d", rec.marked, rec.loads)
	}
}

// After a reload the shell re-arms the same detector. Reset clears the old
// unresponsive streak, so a responsive page is not blamed for the old hang.
func TestDetectorResetReArmsAfterFreeze(t *testing.T) {
	probe := &phaseProbe{alive: false}
	rec := &recorder{live: []string{"webgl-a"}}
	d := watchdog.New(probe, rec, rec, rec, watchdog.Config{Timeout: 15 * time.Millisecond, Interval: 5 * time.Millisecond})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	report, err := d.Watch(ctx)
	if err != nil || report.Kind != watchdog.FrozeView {
		t.Fatalf("first Watch = %+v, %v", report, err)
	}

	probe.set(true)
	d.Reset()
	watchCtx, watchCancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer watchCancel()
	if _, err := d.Watch(watchCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("re-armed Watch = %v, want a healthy context", err)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.marked) != 1 || rec.loads != 1 {
		t.Fatalf("re-armed detector escalated a healthy page: marked=%v loads=%d", rec.marked, rec.loads)
	}
}

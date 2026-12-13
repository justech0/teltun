package engine

import (
	"testing"
	"time"
)

// A second tap while connecting must stop the connect at once and leave
// the engine idle, ready for a new attempt.
func TestCancelConnect(t *testing.T) {
	e := &Engine{status: Status{State: Idle}}
	done := make(chan error)
	go func() {
		done <- e.run(func() error {
			if err := e.step("stepFind"); err != nil {
				return err
			}
			<-e.abortCh() // a long step that ends when cancelled
			return e.step("stepLink")
		})
	}()
	for e.Status().State != Connecting {
		time.Sleep(5 * time.Millisecond)
	}
	e.Cancel()
	select {
	case err := <-done:
		if err != errCancelled {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("connect did not stop")
	}
	if s := e.Status(); s.State != Idle || s.Error != "" {
		t.Fatalf("status = %+v", s)
	}
}

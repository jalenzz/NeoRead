package neoread

import (
	"context"
	"testing"
)

func residentForTest() (*piResidentWorker, *piWorkerProcess, *[]*piWorkerProcess) {
	ctx, cancel := context.WithCancel(context.Background())
	p := &piWorkerProcess{ctx: ctx, cancel: cancel, frames: &piOutputReader{done: make(chan struct{})}}
	stopped := &[]*piWorkerProcess{}
	ready := make(chan struct{})
	close(ready)
	r := &piResidentWorker{process: p, ready: ready, stop: func(p *piWorkerProcess) { *stopped = append(*stopped, p) }}
	return r, p, stopped
}

func TestRefreshRetiresAnIdleResidentWorkerAtOnce(t *testing.T) {
	r, p, stopped := residentForTest()
	r.refresh()
	if len(*stopped) != 1 || (*stopped)[0] != p || r.acquire() != nil {
		t.Fatalf("idle worker was not retired: %v", *stopped)
	}
	select {
	case <-r.ready:
		t.Fatal("generations must wait for the replacement")
	default:
	}
}

func TestRefreshWaitsForRunningGenerations(t *testing.T) {
	r, p, stopped := residentForTest()
	first, second := r.acquire(), r.acquire()
	if first != p || second != p {
		t.Fatal("acquire did not return the resident worker")
	}
	r.refresh()
	if len(*stopped) != 0 {
		t.Fatal("refresh interrupted a running generation")
	}
	if r.acquire() == nil {
		t.Fatal("a stale worker still serves until it is replaced")
	}
	r.release(p)
	r.release(p)
	if len(*stopped) != 0 {
		t.Fatal("retired before the last generation finished")
	}
	r.release(p)
	if len(*stopped) != 1 || r.acquire() != nil {
		t.Fatalf("stale worker not retired after its generations: %v", *stopped)
	}
}

func TestRefreshWithoutAWorkerDoesNothing(t *testing.T) {
	r := &piResidentWorker{}
	r.refresh()
	if r.stale {
		t.Fatal("no worker to mark stale")
	}
}

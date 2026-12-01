package worker

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func TestRunner_RunUnknownJob(t *testing.T) {
	r := NewRunner()
	if _, err := r.Run(context.Background(), "nope"); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("esperava ErrJobNotFound, veio %v", err)
	}
}

func TestRunner_RejectsConcurrentRunOfSameJob(t *testing.T) {
	r := NewRunner()
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once

	r.Register("slow", func(ctx context.Context) (JobResult, error) {
		once.Do(func() { close(started) })
		<-release
		return JobResult{Summary: "ok"}, nil
	})
	r.Register("other", func(ctx context.Context) (JobResult, error) {
		return JobResult{Summary: "other"}, nil
	})

	done := make(chan error, 1)
	go func() {
		_, err := r.Run(context.Background(), "slow")
		done <- err
	}()
	<-started

	if _, err := r.Run(context.Background(), "slow"); !errors.Is(err, ErrJobRunning) {
		t.Fatalf("esperava ErrJobRunning, veio %v", err)
	}
	// A trava é por job: outro job roda normalmente
	if res, err := r.Run(context.Background(), "other"); err != nil || res.Summary != "other" {
		t.Fatalf("job independente deveria rodar, veio %v / %q", err, res.Summary)
	}

	close(release)
	if err := <-done; err != nil {
		t.Fatalf("primeira execução falhou: %v", err)
	}
	// Liberado, pode rodar de novo
	if _, err := r.Run(context.Background(), "slow"); err != nil {
		t.Fatalf("depois de liberar deveria rodar, veio %v", err)
	}
}

func TestRunner_PropagatesJobError(t *testing.T) {
	r := NewRunner()
	boom := errors.New("boom")
	r.Register("fail", func(ctx context.Context) (JobResult, error) { return JobResult{}, boom })

	if _, err := r.Run(context.Background(), "fail"); !errors.Is(err, boom) {
		t.Fatalf("esperava erro do job, veio %v", err)
	}
}

func TestRunner_NamesSorted(t *testing.T) {
	r := NewRunner()
	noop := func(ctx context.Context) (JobResult, error) { return JobResult{}, nil }
	r.Register(JobLowStock, noop)
	r.Register(JobBillsPayableOverdue, noop)
	r.Register(JobOverdueSales, noop)

	got := r.Names()
	want := []string{JobBillsPayableOverdue, JobLowStock, JobOverdueSales}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Names() = %v, esperado %v", got, want)
		}
	}
}

package worker

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"
)

// Nomes dos jobs que podem ser disparados manualmente (rota de admin / scripts/run-worker.sh)
const (
	JobOverdueSales        = "overdue-sales"
	JobBillsPayableOverdue = "bills-payable-overdue"
	JobLowStock            = "low-stock"
	JobPrivacyAnonymize    = "privacy-anonymize"
	JobWhatsAppAutomations = "whatsapp-automations"
)

// Tempo máximo de uma execução, agendada ou manual
const jobTimeout = 2 * time.Minute

var (
	ErrJobNotFound = errors.New("job não encontrado")
	ErrJobRunning  = errors.New("job já está em execução")
)

type JobResult struct {
	Summary string `json:"summary"`
}

type JobFunc func(ctx context.Context) (JobResult, error)

type job struct {
	run JobFunc
	mu  sync.Mutex
}

// Runner guarda os jobs registrados e garante que o mesmo job não rode duas
// vezes ao mesmo tempo (agendamento e disparo manual usam o mesmo Runner).
type Runner struct {
	jobs map[string]*job
}

func NewRunner() *Runner {
	return &Runner{jobs: make(map[string]*job)}
}

func (r *Runner) Register(name string, fn JobFunc) {
	r.jobs[name] = &job{run: fn}
}

func (r *Runner) Names() []string {
	names := make([]string, 0, len(r.jobs))
	for name := range r.jobs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Run executa o job agora. Não espera uma execução em andamento: devolve ErrJobRunning.
func (r *Runner) Run(ctx context.Context, name string) (JobResult, error) {
	j, ok := r.jobs[name]
	if !ok {
		return JobResult{}, ErrJobNotFound
	}
	if !j.mu.TryLock() {
		return JobResult{}, ErrJobRunning
	}
	defer j.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, jobTimeout)
	defer cancel()

	return j.run(ctx)
}

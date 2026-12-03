package domain

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestNormalize(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	past := now.Add(-time.Hour)
	future := now.Add(24 * time.Hour)

	tests := []struct {
		name     string
		req      CreatePlanInviteRequest
		wantErr  error
		wantUses int32
	}{
		{name: "max_uses omitido vira 1", req: CreatePlanInviteRequest{PlanID: uuid.New()}, wantUses: 1},
		{name: "max_uses informado", req: CreatePlanInviteRequest{PlanID: uuid.New(), MaxUses: 3}, wantUses: 3},
		{name: "max_uses negativo", req: CreatePlanInviteRequest{PlanID: uuid.New(), MaxUses: -1}, wantErr: ErrInvalidMaxUses},
		{name: "expira no passado", req: CreatePlanInviteRequest{PlanID: uuid.New(), ExpiresAt: &past}, wantErr: ErrExpiresInThePast},
		{name: "expira agora", req: CreatePlanInviteRequest{PlanID: uuid.New(), ExpiresAt: &now}, wantErr: ErrExpiresInThePast},
		{name: "expira no futuro", req: CreatePlanInviteRequest{PlanID: uuid.New(), ExpiresAt: &future}, wantUses: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Normalize(now)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("erro = %v, esperado %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && tt.req.MaxUses != tt.wantUses {
				t.Fatalf("max_uses = %d, esperado %d", tt.req.MaxUses, tt.wantUses)
			}
		})
	}
}

func TestStatus(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	past := now.Add(-time.Hour)
	future := now.Add(time.Hour)

	tests := []struct {
		name      string
		revokedAt *time.Time
		expiresAt *time.Time
		used, max int32
		want      string
	}{
		{name: "ativo sem expiração", used: 0, max: 1, want: StatusActive},
		{name: "ativo com expiração futura", expiresAt: &future, used: 1, max: 2, want: StatusActive},
		{name: "esgotado", used: 1, max: 1, want: StatusExhausted},
		{name: "expirado", expiresAt: &past, used: 0, max: 1, want: StatusExpired},
		{name: "revogado prevalece", revokedAt: &past, expiresAt: &past, used: 1, max: 1, want: StatusRevoked},
		{name: "expirado prevalece sobre esgotado", expiresAt: &past, used: 1, max: 1, want: StatusExpired},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Status(tt.revokedAt, tt.expiresAt, tt.used, tt.max, now); got != tt.want {
				t.Fatalf("status = %s, esperado %s", got, tt.want)
			}
		})
	}
}

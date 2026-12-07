package service

import (
	"context"
	"errors"
	"testing"

	"github.com/ProTrack-Solutions/protrack-api/internal/privacy/domain"
	"github.com/google/uuid"
)

func TestRecordAcceptancesTx_RequiresVersions(t *testing.T) {
	s := NewService(nil, 0)
	cases := []domain.Acceptance{
		{},
		{TermsVersion: "2026-12-07"},
		{PrivacyVersion: "2026-12-07"},
		{TermsVersion: "  ", PrivacyVersion: "2026-12-07"},
	}
	for _, a := range cases {
		err := s.RecordAcceptancesTx(context.Background(), nil, uuid.New(), uuid.New(), a)
		if !errors.Is(err, domain.ErrTermsNotAccepted) {
			t.Fatalf("aceite %+v: esperava ErrTermsNotAccepted, veio %v", a, err)
		}
	}
}

func TestNewService_DefaultRetention(t *testing.T) {
	if got := NewService(nil, 0).Retention(); got != DefaultRetention {
		t.Fatalf("retenção padrão = %v, esperava %v", got, DefaultRetention)
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("ação", 2); got != "aç" {
		t.Fatalf("truncate cortou errado: %q", got)
	}
	if got := truncate("abc", 10); got != "abc" {
		t.Fatalf("truncate alterou texto curto: %q", got)
	}
}

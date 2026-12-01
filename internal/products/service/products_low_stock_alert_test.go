package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	pgconv "github.com/ProTrack-Solutions/protrack-api/internal/adapters/pgtype"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	"github.com/ProTrack-Solutions/protrack-api/internal/products/mocks"
	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
)

func TestBuildLowStockAnnouncements(t *testing.T) {
	now := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
	companyA := uuid.New()
	companyB := uuid.New()
	companyC := uuid.New()

	ctrl := gomock.NewController(t)
	repo := mocks.NewMockRepositoryInterface(ctrl)
	repo.EXPECT().ListLowStockSummaryGlobal(gomock.Any()).Return([]db.ListLowStockSummaryGlobalRow{
		{
			CompanyID:       pgconv.ParseUUIDToPgType(companyA),
			OutOfStockCount: 2,
			LowStockCount:   3,
			SampleNames:     []string{"Camiseta P", "Boné", "Meia"},
		},
		{
			CompanyID:     pgconv.ParseUUIDToPgType(companyB),
			LowStockCount: 1,
			SampleNames:   []string{"Calça 42"},
		},
		{
			CompanyID:   pgconv.ParseUUIDToPgType(companyC),
			SampleNames: []string{},
		},
	}, nil)

	got, err := newService(t, repo).BuildLowStockAnnouncements(context.Background(), now, 24*time.Hour)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("esperava 2 avisos (empresa sem produto baixo é ignorada), veio %d", len(got))
	}

	a := got[0]
	if a.CompanyID != companyA {
		t.Errorf("company_id = %s, esperado %s", a.CompanyID, companyA)
	}
	wantA := "Sua empresa tem 2 produtos sem estoque e 3 produtos com estoque baixo. Mais críticos: Camiseta P, Boné, Meia e mais 2."
	if a.Message != wantA {
		t.Errorf("mensagem =\n%q\nesperado\n%q", a.Message, wantA)
	}
	if a.Type != "warning" || a.Title != "Estoque baixo" {
		t.Errorf("tipo/título inesperado: %q / %q", a.Type, a.Title)
	}
	if !a.StartsAt.Equal(now) || !a.ExpiresAt.Equal(now.Add(24*time.Hour)) {
		t.Errorf("vigência inesperada: %s até %s", a.StartsAt, a.ExpiresAt)
	}

	wantB := "Sua empresa tem 1 produto com estoque baixo. Mais críticos: Calça 42."
	if got[1].Message != wantB {
		t.Errorf("mensagem =\n%q\nesperado\n%q", got[1].Message, wantB)
	}
}

func TestBuildLowStockAnnouncements_RepoError(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockRepositoryInterface(ctrl)
	repo.EXPECT().ListLowStockSummaryGlobal(gomock.Any()).Return(nil, errors.New("db down"))

	if _, err := newService(t, repo).BuildLowStockAnnouncements(context.Background(), time.Now(), time.Hour); err == nil {
		t.Fatal("esperava erro do repositório")
	}
}

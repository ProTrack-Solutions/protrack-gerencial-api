package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	pgconv "github.com/ProTrack-Solutions/protrack-api/internal/adapters/pgtype"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	"github.com/ProTrack-Solutions/protrack-api/internal/privacy/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var ErrUserNotFound = errors.New("usuário não encontrado")

// Prazo padrão entre a exclusão e a anonimização: dá tempo de desfazer uma
// exclusão por engano e de a empresa exportar o que precisa.
const DefaultRetention = 90 * 24 * time.Hour

const exportNotice = "Dados de clientes, vendas e financeiro pertencem à empresa (controladora) " +
	"e podem ser exportados pelos relatórios do sistema. Dúvidas: entre em contato com o Encarregado de Dados."

type Service struct {
	db        db.DBTX
	retention time.Duration
}

func NewService(conn db.DBTX, retention time.Duration) *Service {
	if retention <= 0 {
		retention = DefaultRetention
	}
	return &Service{db: conn, retention: retention}
}

// RecordAcceptancesTx grava o aceite dos Termos e da Política dentro da
// transação do cadastro: sem aceite gravado, não há cadastro.
func (s *Service) RecordAcceptancesTx(ctx context.Context, tx db.DBTX, userID, companyID uuid.UUID, a domain.Acceptance) error {
	if strings.TrimSpace(a.TermsVersion) == "" || strings.TrimSpace(a.PrivacyVersion) == "" {
		return domain.ErrTermsNotAccepted
	}

	q := db.New(tx)
	for doc, version := range map[string]string{
		domain.DocumentTerms:   a.TermsVersion,
		domain.DocumentPrivacy: a.PrivacyVersion,
	} {
		err := q.CreateLegalAcceptance(ctx, db.CreateLegalAcceptanceParams{
			UserID:    pgconv.ParseUUIDToPgType(userID),
			CompanyID: pgconv.ParseUUIDToPgType(companyID),
			Document:  doc,
			Version:   truncate(strings.TrimSpace(version), 20),
			Ip:        truncate(a.IP, 64),
			UserAgent: truncate(a.UserAgent, 255),
		})
		if err != nil {
			return fmt.Errorf("gravar aceite de %s: %w", doc, err)
		}
	}
	return nil
}

// ExportUserData monta a cópia dos dados pessoais do usuário logado.
func (s *Service) ExportUserData(ctx context.Context, userID uuid.UUID) (domain.DataExport, error) {
	q := db.New(s.db)

	row, err := q.GetUserPersonalData(ctx, pgconv.ParseUUIDToPgType(userID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.DataExport{}, ErrUserNotFound
		}
		return domain.DataExport{}, err
	}

	acceptances, err := q.ListLegalAcceptancesByUser(ctx, row.ID)
	if err != nil {
		return domain.DataExport{}, err
	}

	exported := make([]domain.ExportedAcceptance, 0, len(acceptances))
	for _, a := range acceptances {
		exported = append(exported, domain.ExportedAcceptance{
			Document:   a.Document,
			Version:    a.Version,
			IP:         a.Ip,
			UserAgent:  a.UserAgent,
			AcceptedAt: pgconv.PgTimestamptzToTime(a.AcceptedAt),
		})
	}

	return domain.DataExport{
		GeneratedAt: time.Now().UTC(),
		User: domain.ExportedUser{
			ID:          pgconv.PgUUIDToUUID(row.ID),
			Name:        row.Name,
			Email:       row.Email,
			Username:    pgconv.ParsePgTextToString(row.Username),
			Role:        row.Role,
			LastLoginAt: pgconv.PgTimestamptzToTimePtr(row.LastLoginAt),
			CreatedAt:   pgconv.PgTimestamptzToTime(row.CreatedAt),
			UpdatedAt:   pgconv.PgTimestamptzToTime(row.UpdatedAt),
		},
		Company: domain.ExportedCompany{
			ID:                  pgconv.PgUUIDToUUID(row.CompanyID),
			Name:                row.CompanyName,
			TradeName:           pgconv.ParsePgTextToString(row.CompanyTradeName),
			Document:            pgconv.ParsePgTextToString(row.CompanyDocument),
			Email:               pgconv.ParsePgTextToString(row.CompanyEmail),
			Phone:               pgconv.ParsePgTextToString(row.CompanyPhone),
			Website:             pgconv.ParsePgTextToString(row.CompanyWebsite),
			AddressStreet:       pgconv.ParsePgTextToString(row.AddressStreet),
			AddressNumber:       pgconv.ParsePgTextToString(row.AddressNumber),
			AddressComplement:   pgconv.ParsePgTextToString(row.AddressComplement),
			AddressNeighborhood: pgconv.ParsePgTextToString(row.AddressNeighborhood),
			AddressCity:         pgconv.ParsePgTextToString(row.AddressCity),
			AddressState:        pgconv.ParsePgTextToString(row.AddressState),
			AddressZipcode:      pgconv.ParsePgTextToString(row.AddressZipcode),
			AddressCountry:      pgconv.ParsePgTextToString(row.AddressCountry),
			CreatedAt:           pgconv.PgTimestamptzToTime(row.CompanyCreatedAt),
		},
		Acceptances: exported,
		Notice:      exportNotice,
	}, nil
}

// AnonymizeExpired apaga os dados pessoais de usuários, clientes e empresas
// excluídos há mais tempo que o prazo de retenção. Idempotente.
func (s *Service) AnonymizeExpired(ctx context.Context, now time.Time) (domain.AnonymizeResult, error) {
	cutoff := pgconv.TimeToPgTimestamptz(now.Add(-s.retention))
	q := db.New(s.db)

	var res domain.AnonymizeResult
	var err error

	if res.Users, err = q.AnonymizeDeletedUsers(ctx, cutoff); err != nil {
		return res, fmt.Errorf("anonimizar usuários: %w", err)
	}
	if res.Customers, err = q.AnonymizeCustomersOfDeletedCompanies(ctx, cutoff); err != nil {
		return res, fmt.Errorf("anonimizar clientes: %w", err)
	}
	if res.Companies, err = q.AnonymizeDeletedCompanies(ctx, cutoff); err != nil {
		return res, fmt.Errorf("anonimizar empresas: %w", err)
	}
	return res, nil
}

func (s *Service) Retention() time.Duration { return s.retention }

func truncate(v string, max int) string {
	r := []rune(v)
	if len(r) <= max {
		return v
	}
	return string(r[:max])
}

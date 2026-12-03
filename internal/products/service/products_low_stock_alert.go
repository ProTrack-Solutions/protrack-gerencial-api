package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	pgconv "github.com/ProTrack-Solutions/protrack-api/internal/adapters/pgtype"
	"github.com/ProTrack-Solutions/protrack-api/internal/shared/events"
)

// BuildLowStockAnnouncements monta um aviso por empresa com produtos abaixo do
// limite low_stock. O aviso vale de now até now+validity, então rodando uma vez
// por dia com validity de 24h cada empresa tem sempre um único aviso ativo.
func (s *Service) BuildLowStockAnnouncements(ctx context.Context, now time.Time, validity time.Duration) ([]events.Announcement, error) {
	rows, err := s.repo.ListLowStockSummaryGlobal(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list low stock summary: %w", err)
	}

	announcements := make([]events.Announcement, 0, len(rows))
	for _, row := range rows {
		total := int(row.OutOfStockCount + row.LowStockCount)
		if total == 0 {
			continue
		}

		announcements = append(announcements, events.Announcement{
			CompanyID: pgconv.PgUUIDToUUID(row.CompanyID),
			Title:     "Estoque baixo",
			Message:   lowStockMessage(int(row.LowStockCount), int(row.OutOfStockCount), row.SampleNames),
			Type:      "warning",
			StartsAt:  now,
			ExpiresAt: now.Add(validity),
		})
	}

	return announcements, nil
}

func lowStockMessage(low, out int, sample []string) string {
	var parts []string
	if out > 0 {
		parts = append(parts, plural(out, "produto sem estoque", "produtos sem estoque"))
	}
	if low > 0 {
		parts = append(parts, plural(low, "produto com estoque baixo", "produtos com estoque baixo"))
	}

	msg := "Sua empresa tem " + strings.Join(parts, " e ") + "."
	if len(sample) > 0 {
		msg += " Mais críticos: " + strings.Join(sample, ", ")
		if low+out > len(sample) {
			msg += fmt.Sprintf(" e mais %d", low+out-len(sample))
		}
		msg += "."
	}
	return msg
}

func plural(n int, singular, pluralForm string) string {
	if n == 1 {
		return "1 " + singular
	}
	return fmt.Sprintf("%d %s", n, pluralForm)
}

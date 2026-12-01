package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	companySettingsDomain "github.com/ProTrack-Solutions/protrack-api/internal/company_settings/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/domain/enums"
	"github.com/google/uuid"
)

type companySettingsGetter interface {
	GetCompanySetting(ctx context.Context, companyId uuid.UUID, key enums.CompanySettingsKey) (companySettingsDomain.CompanySettingResponse, error)
}

// settingsAdapter lê o limite de estoque baixo pelo serviço de configurações
type settingsAdapter struct {
	settings companySettingsGetter
}

func NewSettingsAdapter(settings companySettingsGetter) SettingsService {
	return settingsAdapter{settings: settings}
}

func (a settingsAdapter) LowStockThreshold(ctx context.Context, companyId uuid.UUID) (float64, error) {
	setting, err := a.settings.GetCompanySetting(ctx, companyId, enums.LowStock)
	if err != nil {
		return 0, err
	}
	switch v := setting.Value.(type) {
	case float64:
		return v, nil
	case string:
		return strconv.ParseFloat(strings.TrimSpace(v), 64)
	default:
		return 0, fmt.Errorf("low_stock com tipo inesperado %T", v)
	}
}

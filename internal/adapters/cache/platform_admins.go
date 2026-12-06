package cache

import (
	"context"
	"fmt"
)

// Admin da plataforma desativado pelo painel: a marca derruba o acesso na hora,
// sem esperar o access token expirar. Sem TTL; some quando o admin é reativado.

func platformAdminDisabledKey(adminID string) string {
	return fmt.Sprintf("platform:admin:disabled:%s", adminID)
}

func (tb *TokenBlacklist) DisablePlatformAdmin(ctx context.Context, adminID string) error {
	return tb.client.Set(ctx, platformAdminDisabledKey(adminID), "1", 0).Err()
}

func (tb *TokenBlacklist) EnablePlatformAdmin(ctx context.Context, adminID string) error {
	return tb.client.Del(ctx, platformAdminDisabledKey(adminID)).Err()
}

func (tb *TokenBlacklist) IsPlatformAdminDisabled(ctx context.Context, adminID string) (bool, error) {
	n, err := tb.client.Exists(ctx, platformAdminDisabledKey(adminID)).Result()
	if err != nil {
		return false, fmt.Errorf("failed to check platform admin: %w", err)
	}
	return n > 0, nil
}

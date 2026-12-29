package worker

import (
	"context"
	"time"

	pushService "github.com/ProTrack-Solutions/protrack-api/internal/push_notifications/service"
	"github.com/rs/zerolog/log"
)

// Intervalo entre as buscas de avisos novos: é o atraso máximo da notificação.
const pushDispatchInterval = 15 * time.Second

// StartPushNotificationsMonitor envia por push os avisos que entram no ar. Olhar
// a tabela, em vez de enviar na criação, cobre também os avisos agendados.
func StartPushNotificationsMonitor(svc *pushService.Service) {
	go func() {
		for range time.Tick(pushDispatchInterval) {
			ctx, cancel := context.WithTimeout(context.Background(), jobTimeout)
			sent, err := svc.DispatchAnnouncements(ctx)
			cancel()
			if err != nil {
				log.Error().Err(err).Int("enviadas", sent).Msg("Erro ao enviar notificações de avisos")
			} else if sent > 0 {
				log.Info().Int("enviadas", sent).Msg("Notificações de avisos enviadas")
			}
		}
	}()
	log.Info().Msg("Serviço de notificações push iniciado")
}

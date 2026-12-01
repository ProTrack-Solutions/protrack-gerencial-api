package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/ProTrack-Solutions/protrack-api/internal/logger/discord"
	"github.com/ProTrack-Solutions/protrack-api/internal/logger/discord/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/products/service"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/robfig/cron/v3"
	"github.com/rs/zerolog/log"
)

// O aviso dura até a próxima execução, para não acumular um aviso por dia.
const lowStockAnnouncementValidity = 24 * time.Hour

// LowStockJob publica um aviso por empresa com produtos abaixo do limite de
// estoque baixo. Rodar de novo no mesmo dia cria um segundo aviso.
func LowStockJob(productsService *service.Service, amqpChan *amqp.Channel, discordLog *discord.DiscordLogger) JobFunc {
	return func(ctx context.Context) (JobResult, error) {
		log.Info().Msg("Executando rotina de verificação de estoque baixo...")

		announcements, err := productsService.BuildLowStockAnnouncements(ctx, time.Now(), lowStockAnnouncementValidity)
		if err != nil {
			log.Error().Err(err).Msg("Erro crítico no worker de estoque baixo")
			discordLog.Send(domain.LevelError, "Erro crítico no worker de estoque baixo", err.Error())
			return JobResult{}, err
		}

		published := 0
		for _, ann := range announcements {
			body, err := json.Marshal(ann)
			if err != nil {
				log.Error().Err(err).Str("company_id", ann.CompanyID.String()).Msg("Erro ao serializar aviso de estoque baixo")
				continue
			}

			if err := publishEvent(ctx, amqpChan, "annoucements.estoque.baixo.resumo", body); err != nil {
				log.Error().Err(err).Str("company_id", ann.CompanyID.String()).Msg("Falha ao enviar aviso de estoque baixo para o RabbitMQ")
				discordLog.Send(domain.LevelError, "Falha ao enviar aviso de estoque baixo para RabbitMQ", fmt.Sprintf("company_id: %s, erro: %v", ann.CompanyID.String(), err))
				continue
			}
			published++
		}

		summary := fmt.Sprintf("Avisos de estoque baixo publicados: %d de %d empresas", published, len(announcements))
		log.Info().Int("avisos_enviados", published).Msg("Rotina de estoque baixo concluída.")
		discordLog.Send(domain.LevelInfo, "Resumo de execução de estoque baixo", summary)
		return JobResult{Summary: summary}, nil
	}
}

// StartLowStockMonitor agenda o job todo dia às 08:00 (horário de Brasília).
// Não roda na subida da API: cada deploy geraria um aviso repetido.
func StartLowStockMonitor(runner *Runner, discordLog *discord.DiscordLogger) {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		loc = time.FixedZone("BRT", -3*60*60)
	}
	c := cron.New(cron.WithLocation(loc))

	run := func() {
		if _, err := runner.Run(context.Background(), JobLowStock); err != nil {
			log.Warn().Err(err).Str("job", JobLowStock).Msg("Execução agendada não concluída")
		}
	}

	if _, err := c.AddFunc("0 8 * * *", run); err != nil {
		log.Error().Err(err).Msg("Falha ao agendar worker de estoque baixo")
		discordLog.Send(domain.LevelError, "Falha ao agendar worker de estoque baixo", err.Error())
		return
	}
	c.Start()

	log.Info().Msg("Serviço de Monitoramento de estoque baixo iniciado")
	discordLog.Send(domain.LevelInfo, "Worker estoque baixo iniciado", "Serviço de monitoramento de estoque baixo iniciado (diário às 08:00)")
}

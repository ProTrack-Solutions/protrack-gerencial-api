package worker

import (
	"context"
	"fmt"
	"time"

	"github.com/ProTrack-Solutions/protrack-api/internal/logger/discord"
	"github.com/ProTrack-Solutions/protrack-api/internal/logger/discord/domain"
	automationsService "github.com/ProTrack-Solutions/protrack-api/internal/whatsapp_automations/service"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/robfig/cron/v3"
	"github.com/rs/zerolog/log"
)

// AMQPPublisher publica na exchange de eventos (usado pelas automações de WhatsApp).
type AMQPPublisher struct {
	Channel *amqp.Channel
}

func (p AMQPPublisher) Publish(ctx context.Context, routingKey string, body []byte) error {
	return publishEvent(ctx, p.Channel, routingKey, body)
}

// WhatsAppAutomationsJob enfileira as mensagens de aniversário cuja hora de
// envio já chegou no fuso de cada empresa. Rodar de novo não repete mensagens.
func WhatsAppAutomationsJob(svc *automationsService.Service, discordLog *discord.DiscordLogger) JobFunc {
	return func(ctx context.Context) (JobResult, error) {
		res, err := svc.RunBirthdayAutomations(ctx)
		if err != nil {
			log.Error().Err(err).Msg("Erro no job de automações de WhatsApp")
			discordLog.Send(domain.LevelError, "Erro no job de automações de WhatsApp", err.Error())
			return JobResult{}, err
		}

		summary := fmt.Sprintf("Automações de aniversário: %d verificadas, %d mensagens enfileiradas, %d puladas", res.Automations, res.Queued, res.Skipped)
		log.Info().Int("automacoes", res.Automations).Int("enfileiradas", res.Queued).Int("puladas", res.Skipped).Msg("Job de automações de WhatsApp concluído")
		if res.Queued > 0 {
			discordLog.Send(domain.LevelInfo, "Automações de WhatsApp", summary)
		}
		return JobResult{Summary: summary}, nil
	}
}

// StartWhatsAppAutomationsMonitor roda o job de hora em hora (minuto 5). A hora
// de envio de cada automação é conferida no fuso da empresa.
func StartWhatsAppAutomationsMonitor(runner *Runner, discordLog *discord.DiscordLogger) {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		loc = time.FixedZone("BRT", -3*60*60)
	}
	c := cron.New(cron.WithLocation(loc))

	run := func() {
		if _, err := runner.Run(context.Background(), JobWhatsAppAutomations); err != nil {
			log.Warn().Err(err).Str("job", JobWhatsAppAutomations).Msg("Execução agendada não concluída")
		}
	}

	if _, err := c.AddFunc("5 * * * *", run); err != nil {
		log.Error().Err(err).Msg("Falha ao agendar job de automações de WhatsApp")
		discordLog.Send(domain.LevelError, "Falha ao agendar job de automações de WhatsApp", err.Error())
		return
	}
	c.Start()
	log.Info().Msg("Job de automações de WhatsApp agendado (de hora em hora)")
}

package worker

import (
	"context"
	"fmt"
	"time"

	"github.com/ProTrack-Solutions/protrack-api/internal/logger/discord"
	"github.com/ProTrack-Solutions/protrack-api/internal/logger/discord/domain"
	privacyService "github.com/ProTrack-Solutions/protrack-api/internal/privacy/service"
	"github.com/robfig/cron/v3"
	"github.com/rs/zerolog/log"
)

// PrivacyAnonymizeJob anonimiza os dados pessoais de usuários, clientes e
// empresas excluídos há mais tempo que o prazo de retenção (LGPD art. 16).
func PrivacyAnonymizeJob(svc *privacyService.Service, discordLog *discord.DiscordLogger) JobFunc {
	return func(ctx context.Context) (JobResult, error) {
		res, err := svc.AnonymizeExpired(ctx, time.Now())
		if err != nil {
			log.Error().Err(err).Msg("Erro no worker de anonimização (LGPD)")
			discordLog.Send(domain.LevelError, "Erro no worker de anonimização (LGPD)", err.Error())
			return JobResult{}, err
		}

		summary := fmt.Sprintf("Anonimizados: %d usuários, %d clientes, %d empresas (retenção de %d dias).",
			res.Users, res.Customers, res.Companies, int(svc.Retention().Hours()/24))
		log.Info().Msg(summary)
		if res.Users+res.Customers+res.Companies > 0 {
			discordLog.Send(domain.LevelInfo, "Anonimização LGPD", summary)
		}
		return JobResult{Summary: summary}, nil
	}
}

// StartPrivacyAnonymizeMonitor roda a anonimização todo dia às 03:00 (Brasília).
func StartPrivacyAnonymizeMonitor(runner *Runner, discordLog *discord.DiscordLogger) {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		loc = time.FixedZone("BRT", -3*60*60)
	}
	c := cron.New(cron.WithLocation(loc))

	_, err = c.AddFunc("0 3 * * *", func() {
		if _, err := runner.Run(context.Background(), JobPrivacyAnonymize); err != nil {
			log.Warn().Err(err).Str("job", JobPrivacyAnonymize).Msg("Execução agendada não concluída")
		}
	})
	if err != nil {
		log.Error().Err(err).Msg("Falha ao agendar worker de anonimização")
		discordLog.Send(domain.LevelError, "Falha ao agendar worker de anonimização", err.Error())
		return
	}
	c.Start()
}

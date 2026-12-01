package worker

import (
	"context"
	"time"

	"github.com/ProTrack-Solutions/protrack-api/internal/bills_payable/service"
	"github.com/ProTrack-Solutions/protrack-api/internal/logger/discord"
	"github.com/ProTrack-Solutions/protrack-api/internal/logger/discord/domain"
	"github.com/rs/zerolog/log"
)

// BillsPayableOverdueJob marca como vencidas as contas a pagar com vencimento passado.
func BillsPayableOverdueJob(billPayableService *service.Service, discordLog *discord.DiscordLogger) JobFunc {
	return func(ctx context.Context) (JobResult, error) {
		log.Info().Msg("Executando rotina de verificação de contas a pagar vencidos...")

		if err := billPayableService.UpdateOverdueBillsPayable(ctx); err != nil {
			log.Error().Err(err).Msg("Erro crítico no worker de contas a pagar vencidas")
			discordLog.Send(domain.LevelError, "Erro crítico no worker de contas a pagar vencidas", err.Error())
			return JobResult{}, err
		}

		log.Info().Msg("Status de contas a pagar atualizado com sucesso.")
		discordLog.Send(domain.LevelInfo, "Resumo de execução contas a pagar vencidas", "Status de contas a pagar atualizado com sucesso.")
		return JobResult{Summary: "Status de contas a pagar atualizado com sucesso."}, nil
	}
}

func StartBillPayableOverdueMonitor(runner *Runner, discordLog *discord.DiscordLogger) {
	log.Info().Msg("Serviço de Monitoramento contas a pagar iniciado")
	discordLog.Send(domain.LevelInfo, "Worker contas a pagar iniciado", "Serviço de monitoramento de contas a pagar iniciado")
	startHourly(runner, JobBillsPayableOverdue)
}

// startHourly roda o job na subida e depois a cada hora
func startHourly(runner *Runner, name string) {
	go func() {
		run := func() {
			if _, err := runner.Run(context.Background(), name); err != nil {
				log.Warn().Err(err).Str("job", name).Msg("Execução agendada não concluída")
			}
		}

		run()
		ticker := time.NewTicker(1 * time.Hour)
		for range ticker.C {
			run()
		}
	}()
}

package service

import (
	"context"
	"fmt"
	"math"
	"time"

	reportsDomain "github.com/ProTrack-Solutions/protrack-api/internal/reports/domain"
	"github.com/google/uuid"
)

const (
	forecastHistoryDays = 90
	forecastRecentDays  = 28
	forecastMaxDays     = 90
	// z de 80%: a faixa cobre ~80% dos cenários se os dias forem independentes
	forecastZ80 = 1.2816
)

var weekdayNames = [7]string{"domingo", "segunda", "terça", "quarta", "quinta", "sexta", "sábado"}

// forecastResult resultado puro da projeção (sem I/O), para testar isolado
type forecastResult struct {
	Projected     float64
	Low           float64
	High          float64
	RecentAvg     float64
	PreviousAvg   float64
	TrendPct      float64
	WeekdayFactor [7]float64
	WeekdayAvg    [7]float64
	DaysWithSales int
	HistoryTotal  float64
}

// projectSales projeta o faturamento dos dias em horizon a partir do histórico
// diário (daily[i] = faturamento do dia firstDay+i, sem lacunas).
//
// Modelo simples e explicável: nível = média dos últimos 28 dias; cada dia
// projetado = nível × fator do dia da semana (média do dia da semana / média geral).
func projectSales(daily []float64, firstDay time.Time, horizon []time.Time) forecastResult {
	var res forecastResult
	n := len(daily)
	if n == 0 {
		return res
	}

	var sums [7]float64
	var counts [7]int
	for i, v := range daily {
		wd := firstDay.AddDate(0, 0, i).Weekday()
		sums[wd] += v
		counts[wd]++
		res.HistoryTotal += v
		if v > 0 {
			res.DaysWithSales++
		}
	}
	overallAvg := res.HistoryTotal / float64(n)

	for wd := range 7 {
		res.WeekdayFactor[wd] = 1
		if counts[wd] > 0 {
			res.WeekdayAvg[wd] = sums[wd] / float64(counts[wd])
			if overallAvg > 0 {
				res.WeekdayFactor[wd] = res.WeekdayAvg[wd] / overallAvg
			}
		}
	}

	recent := daily[max(0, n-forecastRecentDays):]
	res.RecentAvg = mean(recent)
	if n > forecastRecentDays {
		res.PreviousAvg = mean(daily[max(0, n-2*forecastRecentDays) : n-forecastRecentDays])
		if res.PreviousAvg > 0 {
			res.TrendPct = (res.RecentAvg/res.PreviousAvg - 1) * 100
		}
	}

	// Dispersão: quanto o dia real costuma fugir do esperado para aquele dia da semana
	var sq float64
	for i, v := range daily {
		wd := firstDay.AddDate(0, 0, i).Weekday()
		d := v - overallAvg*res.WeekdayFactor[wd]
		sq += d * d
	}
	sigma := math.Sqrt(sq / float64(n))

	for _, d := range horizon {
		res.Projected += res.RecentAvg * res.WeekdayFactor[d.Weekday()]
	}
	band := forecastZ80 * sigma * math.Sqrt(float64(len(horizon)))
	res.Low = math.Max(0, res.Projected-band)
	res.High = res.Projected + band
	return res
}

func mean(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	var s float64
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

func (s *Service) toolForecast(ctx context.Context, companyID uuid.UUID, args toolArgs) (any, error) {
	_, now, err := s.reports.CompanyClock(ctx, companyID)
	if err != nil {
		return nil, err
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	tomorrow := today.AddDate(0, 0, 1)
	monthStart := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	monthEnd := monthStart.AddDate(0, 1, -1)

	// Histórico: os 90 dias anteriores a hoje (hoje ainda está em andamento)
	histStart := today.AddDate(0, 0, -forecastHistoryDays)
	histEnd := today.AddDate(0, 0, -1)
	daily, err := s.dailyTotals(ctx, companyID, histStart, histEnd)
	if err != nil {
		return nil, err
	}
	monthDaily, err := s.dailyTotals(ctx, companyID, monthStart, today)
	if err != nil {
		return nil, err
	}
	var monthToDate float64
	for _, v := range monthDaily {
		monthToDate += v
	}

	// O fechamento do mês é sempre calculado: assim a IA não precisa acertar
	// quantos dias faltam (o gpt-oss tende a chutar "30 dias" para "este mês")
	rest := projectSales(daily, histStart, dateRange(tomorrow, monthEnd))
	best, worst := bestAndWorstWeekday(rest)

	weekdays := map[string]any{}
	for wd := range 7 {
		weekdays[weekdayNames[wd]] = map[string]any{
			"media_diaria": round2(rest.WeekdayAvg[wd]),
			"fator":        round2(rest.WeekdayFactor[wd]),
		}
	}

	out := map[string]any{
		"hoje": today.Format(dateLayout),
		"mes_atual": map[string]any{
			"mes":                     today.Format("01/2006"),
			"realizado_ate_agora":     round2(monthToDate),
			"dias_restantes_no_mes":   len(dateRange(tomorrow, monthEnd)),
			"previsto_dias_restantes": round2(rest.Projected),
			"projecao_fechamento":     round2(monthToDate + rest.Projected),
			"faixa_fechamento_min":    round2(monthToDate + rest.Low),
			"faixa_fechamento_max":    round2(monthToDate + rest.High),
		},
		"historico_usado": map[string]any{
			"inicio":                   histStart.Format(dateLayout),
			"fim":                      histEnd.Format(dateLayout),
			"faturamento_total":        round2(rest.HistoryTotal),
			"dias_com_venda":           rest.DaysWithSales,
			"media_ultimos_28_dias":    round2(rest.RecentAvg),
			"media_28_dias_anteriores": round2(rest.PreviousAvg),
			"tendencia_percentual":     round2(rest.TrendPct),
			"melhor_dia_da_semana":     best,
			"pior_dia_da_semana":       worst,
			"por_dia_da_semana":        weekdays,
		},
		"metodo": "Média diária dos últimos 28 dias ajustada pelo peso de cada dia da semana nos últimos 90 dias. " +
			"Faixa provável ≈ 80% de confiança. Não considera sazonalidade anual, feriados ou promoções. " +
			"O dia de hoje entra só com o que já foi vendido até agora.",
	}

	if today.Equal(monthEnd) {
		// Último dia do mês: o útil é olhar o mês seguinte inteiro
		nextStart, nextEnd := tomorrow, tomorrow.AddDate(0, 1, -1)
		next := projectSales(daily, histStart, dateRange(nextStart, nextEnd))
		out["proximo_mes"] = horizonJSON(nextStart, nextEnd, next)
	}
	if days := args.int("dias", 0); days > 0 {
		hEnd := tomorrow.AddDate(0, 0, clamp(days, 1, forecastMaxDays)-1)
		h := projectSales(daily, histStart, dateRange(tomorrow, hEnd))
		out["proximos_dias"] = horizonJSON(tomorrow, hEnd, h)
	}
	if rest.DaysWithSales < 14 {
		out["aviso"] = fmt.Sprintf("Só %d dias com venda nos últimos %d: a projeção é pouco confiável.", rest.DaysWithSales, forecastHistoryDays)
	}
	return out, nil
}

func horizonJSON(start, end time.Time, r forecastResult) map[string]any {
	return map[string]any{
		"inicio":               start.Format(dateLayout),
		"fim":                  end.Format(dateLayout),
		"dias":                 len(dateRange(start, end)),
		"faturamento_previsto": round2(r.Projected),
		"faixa_provavel_min":   round2(r.Low),
		"faixa_provavel_max":   round2(r.High),
	}
}

// dateRange dias de start a end, inclusivos (vazio se end < start)
func dateRange(start, end time.Time) []time.Time {
	var out []time.Time
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		out = append(out, d)
	}
	return out
}

// bestAndWorstWeekday nomes dos dias da semana com maior e menor média
func bestAndWorstWeekday(r forecastResult) (string, string) {
	best, worst := 0, 0
	for wd := 1; wd < 7; wd++ {
		if r.WeekdayAvg[wd] > r.WeekdayAvg[best] {
			best = wd
		}
		if r.WeekdayAvg[wd] < r.WeekdayAvg[worst] {
			worst = wd
		}
	}
	return weekdayNames[best], weekdayNames[worst]
}

// dailyTotals faturamento líquido por dia, de start a end (inclusivos), sem lacunas
func (s *Service) dailyTotals(ctx context.Context, companyID uuid.UUID, start, end time.Time) ([]float64, error) {
	report, err := s.reports.GenerateReport(ctx, companyID, reportsDomain.ReportRequest{
		Type:      reportsDomain.ReportSalesByDay,
		StartDate: start.Format(dateLayout),
		EndDate:   end.Format(dateLayout),
	})
	if err != nil {
		return nil, err
	}
	iDay, iTotal := columnIndex(report, "day"), columnIndex(report, "total")
	if iDay < 0 || iTotal < 0 {
		return nil, fmt.Errorf("relatório diário sem as colunas esperadas")
	}

	days := int(end.Sub(start).Hours()/24) + 1
	out := make([]float64, days)
	for _, row := range report.Rows {
		day, ok := row[iDay].(time.Time)
		if !ok {
			continue
		}
		civil := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
		idx := int(civil.Sub(start).Hours() / 24)
		if idx < 0 || idx >= days {
			continue
		}
		if v, ok := toFloat(row[iTotal]); ok {
			out[idx] += v
		}
	}
	return out, nil
}

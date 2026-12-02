package domain

import (
	"time"

	"github.com/google/uuid"
)

// Consulta flexível de vendas: a IA escolhe peças de uma lista fechada (o que
// medir, como agrupar, filtros) e o repositório monta o SQL só com fragmentos
// conhecidos. A IA nunca escreve SQL e o company_id vem sempre do token.

// Métricas disponíveis (calculadas pelos itens vendidos, como a curva ABC)
var FlexMetrics = []string{"faturamento", "quantidade", "lucro", "custo", "margem", "vendas", "ticket_medio", "desconto"}

// Agrupamentos disponíveis
var FlexDimensions = []string{"produto", "modelo", "categoria", "vendedor", "cliente", "forma_pagamento", "dia", "semana", "mes", "dia_semana", "hora"}

// Filtros disponíveis (texto parcial, exceto forma_pagamento que é exato)
var FlexFilters = []string{"produto", "categoria", "vendedor", "cliente", "forma_pagamento", "dia_semana"}

// Dimensões de tempo: por padrão ordenam cronologicamente
var FlexTimeDimensions = map[string]bool{"dia": true, "semana": true, "mes": true, "dia_semana": true, "hora": true}

const (
	FlexMaxGroupBy = 2
	FlexMaxLimit   = 100
)

type FlexQuery struct {
	CompanyID uuid.UUID
	TZ        string
	Start     time.Time // inclusivo (data local)
	End       time.Time // exclusivo (dia seguinte ao último)
	Metrics   []string
	GroupBy   []string
	Filters   map[string]string
	OrderBy   string // uma métrica ou dimensão escolhida
	Asc       bool
	Limit     int
}

type FlexRow struct {
	Groups []string
	Values []float64
}

func FlexContains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

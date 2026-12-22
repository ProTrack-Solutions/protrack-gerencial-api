# Metas de vendas

## Objetivo

O ADMIN da empresa define metas de vendas: uma meta geral da empresa e metas
para cada usuário (vendedor). Todos os usuários acompanham as próprias metas e
a meta da empresa. O realizado **não é digitado**: a API calcula a partir das
vendas e devoluções registradas no sistema.

## Escopo do MVP (decisões)

| Tema | Decisão |
| --- | --- |
| Tipos | `revenue` (faturamento líquido) e `sales_count` (quantidade de vendas) |
| Período | Mensal. A API recebe `month` (`AAAA-MM`) e grava do primeiro ao último dia do mês |
| Escopo | `company` (meta geral, `user_id` nulo) ou `user` (meta de um usuário da empresa) |
| Unicidade | Uma meta por (empresa, tipo, usuário ou empresa, mês). Duplicada → 409 |
| Fuso | Datas locais no fuso da empresa (`companies.timezone`, padrão `America/Sao_Paulo`) |
| Quem define | Só `ADMIN` cria, altera, exclui e vê o acompanhamento de todos |
| Quem consulta | Qualquer usuário autenticado vê as próprias metas e as da empresa |
| Edição | Só `target_value` e `notes`. Para mudar tipo, escopo ou mês: excluir e criar outra |
| Exclusão | Física (meta é configuração; o realizado vem das vendas e não se perde) |
| Módulo | As rotas não exigem `RequireModule`: as metas aparecem para qualquer usuário |

## Modelo de dados

Migration `000077_create_goals` (vai ser renumerada no merge, se outra branch
ocupar o número antes).

```
goal_metric ENUM ('revenue', 'sales_count')

goals
  id            UUID PK
  company_id    UUID NOT NULL → companies (cascade)
  user_id       UUID NULL     → users (cascade)    -- NULL = meta da empresa
  metric        goal_metric NOT NULL
  period_start  DATE NOT NULL                       -- data local, incluída
  period_end    DATE NOT NULL                       -- data local, incluída
  target_value  NUMERIC(14,2) NOT NULL CHECK (> 0)
  notes         TEXT NULL
  created_by / updated_by / created_at / updated_at

UNIQUE (company_id, metric, COALESCE(user_id, uuid zero), period_start)
CHECK (period_end >= period_start)
```

O banco já guarda início e fim para que outros períodos (semanal, trimestral,
personalizado) entrem depois sem migration.

## Regras de cálculo

Consulta `GetGoalSalesTotalsByUser` (`sqlc/queries/goals.sql`), feita uma vez
por período em cada requisição. Período = `[period_start, period_end + 1)`
convertido do fuso da empresa.

- **Vendedor**: `sales.created_by` (o usuário que registrou a venda). É o
  mesmo critério do relatório "vendas por vendedor".
- **Vendas válidas**: `deleted_at IS NULL` e `status <> 'canceled'`, pela data
  da venda (`sale_at`). Venda cancelada não conta, mesmo que seja do mês.
- **Faturamento bruto**: soma de `sales.total_amount` (já com desconto).
- **Devoluções**: `sale_returns.returned_total` registradas no período (pela
  data da devolução, como no DRE), descontadas do **vendedor da venda
  original**, mesmo que a venda seja de outro mês.
- **Faturamento líquido** (`revenue`) = bruto − devoluções. Se der negativo no
  mês, o realizado da meta conta como zero; os valores separados aparecem em
  `totals`.
- **Trocas**: a venda nova da troca (`sale_returns.exchange_sale_id`) entra no
  faturamento de quem a registrou, e o valor devolvido sai do vendedor
  original. Quando é a mesma pessoa, sobra só a diferença paga pelo cliente.
  Na quantidade (`sales_count`) a venda da troca **não** conta como venda nova.
- **Quantidade** (`sales_count`) = número de vendas válidas, sem contar trocas.
  Devolução parcial ou total não diminui a quantidade.
- **Meta da empresa** = soma de todos os vendedores (inclusive usuários
  inativos ou excluídos que venderam no período).

### Andamento (`domain.CalculateProgress`)

`hoje` = data local da empresa.

| Campo | Regra |
| --- | --- |
| `achieved` | realizado conforme o tipo |
| `percent` | `achieved / target × 100` (pode passar de 100) |
| `remaining` | `max(target − achieved, 0)` |
| `reached` | `achieved >= target` |
| `days_total` | dias do período |
| `days_elapsed` | dias corridos contando hoje (0 antes do início, total depois do fim) |
| `days_remaining` | dias que faltam contando hoje (total antes do início, 0 depois do fim) |
| `projected` | em andamento: `achieved / days_elapsed × days_total` (linear); antes do início: 0; encerrada: o realizado |
| `projected_percent` | `projected / target × 100` |
| `daily_needed` | `remaining / days_remaining` (0 quando encerrada) |
| `status` | `upcoming`, `in_progress` ou `finished` |

Como o dia de hoje conta como dia corrido inteiro, a projeção tende a ficar um
pouco abaixo do real no começo do dia.

## Endpoints

Todos exigem token (`AuthMiddleware`). `month` é opcional e o padrão é o mês
atual no fuso da empresa.

| Método | Rota | Quem | Descrição |
| --- | --- | --- | --- |
| GET | `/goals/me?month=` | qualquer usuário | `{month, company: [...], mine: [...]}` com andamento |
| GET | `/goals?month=&scope=&user_id=` | ADMIN | metas do mês, com filtros |
| GET | `/goals/users?month=` | ADMIN | acompanhamento: totais e metas da empresa e de cada usuário ativo (e de quem tem meta no mês) |
| GET | `/goals/:id` | ADMIN | detalhe com andamento |
| POST | `/goals` | ADMIN | cria (`metric`, `scope`, `user_id`, `month`, `target_value`, `notes`) |
| PUT | `/goals/:id` | ADMIN | altera `target_value` e `notes` |
| DELETE | `/goals/:id` | ADMIN | exclui (204) |

Erros: 400 validação, 404 meta não encontrada (ou de outra empresa), 409 meta
duplicada, 422 `user_id` que não é usuário ativo da empresa.

### Validações

- `metric` ∈ {`revenue`, `sales_count`}; `scope` ∈ {`company`, `user`}.
- `scope = user` exige `user_id` de usuário não excluído da mesma empresa;
  `scope = company` não aceita `user_id`.
- `target_value > 0` (com duas casas), até 999.999.999.999,99; `sales_count`
  precisa ser inteiro.
- `month` no formato `AAAA-MM`, entre 2000 e 2100.
- `notes` vazio vira nulo.

## Para depois

- Outros períodos (semanal, trimestral, anual, datas livres) e metas
  recorrentes (copiar as do mês anterior).
- Outros tipos: ticket médio, itens vendidos, margem/lucro, clientes novos,
  vendas por produto/categoria.
- Metas por departamento/equipe.
- Faixas de premiação/comissão por atingimento.
- Notificações (meta batida, ritmo abaixo do necessário) e ranking no app.
- Histórico de alterações da meta (hoje só `updated_by/updated_at`).
- Projeção por dias úteis/horário da loja em vez de linear por dia corrido.
- Liberar por plano (`plan_features`) ou por módulo, se for recurso pago.
- Front (protrack-gerencial-web): tela do admin e card "Minhas metas".

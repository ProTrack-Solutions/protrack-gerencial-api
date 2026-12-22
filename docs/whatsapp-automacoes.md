# Disparos automáticos de WhatsApp e catálogo de templates

## Objetivo

A empresa configura **disparos automáticos** (aniversário do cliente, cobrança
vencida, lembrete de vencimento) escolhendo qual template de WhatsApp vai em
cada gatilho.

| | Conta da ProTrack (`platform_shared`) | Conta própria (`own_waba`) |
|---|---|---|
| Configurar disparos | sim | sim |
| Templates disponíveis | só o catálogo da ProTrack, filtrado pela finalidade (`allowed_triggers`) | catálogo + templates próprios |
| Cadastrar templates | não | sim (fase 2) |
| Quem paga a Meta | ProTrack (franquia + excedente no Stripe) | a empresa, direto na Meta |

O catálogo da ProTrack é cadastrado pelos admins da plataforma no
**protrack-adm-web** (aba *WhatsApp › Templates*). O cadastro envia o template
para aprovação no WABA da ProTrack; o status volta pelo webhook
`message_template_status_update` ou pelo botão *Sincronizar*.

## Regras

1. **Finalidade do template.** Cada template do catálogo tem `allowed_triggers`.
   Na conta da ProTrack, uma automação só aceita template aprovado, ativo e cuja
   finalidade inclua o gatilho.
2. **Variáveis por gatilho.** O template guarda, em ordem, a chave de cada
   variável (`{{1}}` = `variables[0]`). Cada gatilho oferece um conjunto de
   chaves; o template só pode ser usado num gatilho que ofereça todas as chaves
   dele.

   | Chave | birthday | sale_overdue | due_reminder |
   |---|---|---|---|
   | `customer_name`, `customer_first_name` | ✓ | ✓ | ✓ |
   | `company_name`, `company_contact` | ✓ | ✓ | ✓ |
   | `custom_text` (valor digitado pela empresa na automação) | ✓ | ✓ | ✓ |
   | `amount`, `due_date`, `purchase_date` | | ✓ | ✓ |

3. **Opt-in.** Mensagem de categoria *marketing* só vai para cliente com
   `whatsapp_marketing_opt_in = true` e sem opt-out (política da Meta + LGPD),
   nos dois modos. Resposta "SAIR" registra opt-out (webhook de mensagens).
4. **Idempotência.** `whatsapp_automation_dispatches` tem
   `UNIQUE (automation_id, customer_id, occurrence_date)`: o job pode rodar de
   novo sem repetir mensagem.
5. **Fuso.** O horário de envio (`send_hour`) é no fuso da empresa
   (`companies.timezone`). 29/02 é tratado como 28/02 em ano não bissexto.

## Modelo de dados (migration 000078)

- `whatsapp_templates` ganha: `company_id` (NULL = catálogo da ProTrack),
  `display_name`, `description`, `header_text`, `header_variable`,
  `footer_text`, `allowed_triggers TEXT[]`, `meta_template_id`,
  `rejection_reason`, `is_active`. A unicidade passa a ser por
  (dono, nome, idioma).
- `whatsapp_automations`: `company_id`, `trigger_type`, `template_id`,
  `static_values JSONB`, `send_hour`, `days_offset`, `is_active`.
  Uma automação por gatilho por empresa.
- `whatsapp_automation_dispatches`: histórico + trava de idempotência.
- `customers`: `whatsapp_marketing_opt_in`, `whatsapp_opt_in_at`,
  `whatsapp_opt_out_at`.

## API

Painel adm (`/platform`, SUPER_ADMIN):

| Método | Rota | O que faz |
|---|---|---|
| GET | `/platform/whatsapp-templates` | lista o catálogo |
| POST | `/platform/whatsapp-templates` | cria e envia para aprovação na Meta |
| PUT | `/platform/whatsapp-templates/:id` | edita metadados (nome de exibição, descrição, finalidades) |
| PATCH | `/platform/whatsapp-templates/:id/active` | ativa/desativa no catálogo |
| POST | `/platform/whatsapp-templates/:id/sync` | busca o status atual na Meta |
| GET | `/platform/whatsapp-templates/variables` | chaves de variável e gatilhos disponíveis |

Empresa (`/whatsapp-automations`, módulo `whatsapp`):

| Método | Rota | O que faz |
|---|---|---|
| GET | `/whatsapp-automations/triggers` | gatilhos + templates compatíveis + automação atual de cada um |
| PUT | `/whatsapp-automations/:trigger` | cria/atualiza a automação do gatilho |
| PATCH | `/whatsapp-automations/:trigger/active?active=` | liga/desliga |
| GET | `/whatsapp-automations/birthday/preview?month=` | aniversariantes do mês aptos e custo estimado |
| PUT | `/customers/:id/whatsapp-opt-in` | consentimento do cliente (módulo `customers`) |

## Execução

Job `whatsapp-automations` (cron de hora em hora, registrado no `workerRunner`
para também rodar manualmente):

1. Lista automações `birthday` ativas cujo `send_hour` já chegou no fuso da
   empresa (`>=`: recupera execuções perdidas; a trava impede repetir) e checa a
   elegibilidade (plano, franquia, WhatsApp ativo, empresa demo).
2. Busca aniversariantes do dia (não deletados, com WhatsApp e opt-in).
3. Insere em `dispatches` (`ON CONFLICT DO NOTHING`); só publica no RabbitMQ
   (`whatsapp.automacao`) as linhas realmente inseridas.
4. O `whatsapp_consumer` roteia pela routing key, monta as variáveis a partir do
   template e envia via `SendMessage`; atualiza o dispatch com o resultado.

## Fases

1. **Catálogo + aniversário** (esta branch)
   - [x] Plano
   - [x] Migration 000078 (depois de 000076 assistant_interactions e 000077 goals; ordem de merge: assistente → metas → WhatsApp)
   - [x] CRUD do catálogo no `/platform` + envio para aprovação na Meta + sincronização
   - [x] Webhook `message_template_status_update` e `template_category_update`
   - [x] Aba *Templates WhatsApp* no protrack-adm-web
   - [x] Automações (API da empresa) + validação de finalidade/variáveis
   - [x] Opt-in do cliente (API: `PUT /customers/:id/whatsapp-opt-in`; campo `whatsapp_marketing_opt_in` no GET do cliente)
   - [x] Job de aniversário + roteamento no consumer
   - [ ] Telas no protrack-gerencial-web: *Disparos automáticos* e checkbox de consentimento no cliente
2. **Conta própria**: tela de conexão com validação do token na Graph API,
   `POST /{waba_id}/subscribed_apps`, cadastro de templates da empresa,
   sincronização dos templates existentes, mensagens `own_waba` fora da franquia.
3. **Embedded Signup** (ProTrack como Tech Provider) e novos gatilhos;
   migrar `sale_overdue_template`/`due_reminder_template` de `company_settings`
   para automações; opt-out por "SAIR".

## Configuração

- `META_WABA_ID`: WABA da ProTrack, onde os templates do catálogo são criados.

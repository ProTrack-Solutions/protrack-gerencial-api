#!/usr/bin/env bash
# Dispara um worker da API agora, pela rota de admin da plataforma.
#
# Uso:
#   scripts/run-worker.sh list
#   scripts/run-worker.sh <job> [-y]
#
# Jobs: overdue-sales | bills-payable-overdue | low-stock | privacy-anonymize
#
# Variáveis de ambiente:
#   API_URL                   padrão http://localhost:8080
#   PLATFORM_ADMIN_EMAIL      e-mail do platform admin (pergunta se vazio)
#   PLATFORM_ADMIN_PASSWORD   senha (pergunta sem eco se vazio; evite deixar no histórico do shell)
#
# O job roda dentro da API em execução, com a mesma trava do agendamento:
# se ele já estiver rodando, a API responde 409 e nada é feito.
set -euo pipefail

API_URL="${API_URL:-http://localhost:8080}"
API_URL="${API_URL%/}"

usage() {
  sed -n '2,12p' "$0" | sed 's/^# \{0,1\}//'
  exit 1
}

[[ $# -ge 1 ]] || usage
JOB="$1"
ASSUME_YES="${2:-}"

case "$JOB" in
  list | overdue-sales | bills-payable-overdue | low-stock | privacy-anonymize) ;;
  -h | --help) usage ;;
  *) echo "Job desconhecido: $JOB" >&2; usage ;;
esac

# Senha e cookie de sessão não trafegam em texto puro fora da máquina local
if [[ "$API_URL" == http://* && ! "$API_URL" =~ ^http://(localhost|127\.0\.0\.1)(:[0-9]+)?$ ]]; then
  echo "Recusado: use https:// para servidores remotos ($API_URL)." >&2
  exit 1
fi

if [[ "$JOB" == "low-stock" && "$ASSUME_YES" != "-y" ]]; then
  echo "Atenção: low-stock cria um novo aviso para cada empresa com estoque baixo,"
  echo "mesmo que o aviso de hoje já tenha sido criado pelo agendamento das 08:00."
  read -r -p "Continuar? [s/N] " answer
  [[ "$answer" =~ ^[sS]$ ]] || { echo "Cancelado."; exit 0; }
fi

EMAIL="${PLATFORM_ADMIN_EMAIL:-}"
PASSWORD="${PLATFORM_ADMIN_PASSWORD:-}"
[[ -n "$EMAIL" ]] || read -r -p "E-mail do platform admin: " EMAIL
if [[ -z "$PASSWORD" ]]; then
  read -r -s -p "Senha: " PASSWORD
  echo
fi

COOKIE_JAR="$(mktemp)"
chmod 600 "$COOKIE_JAR"
trap 'rm -f "$COOKIE_JAR"' EXIT

# Monta o JSON sem interpolar a senha no shell (aspas e barras ficam escapadas)
LOGIN_BODY="$(EMAIL="$EMAIL" PASSWORD="$PASSWORD" python3 -c \
  'import json, os; print(json.dumps({"email": os.environ["EMAIL"], "password": os.environ["PASSWORD"]}))')"
unset PASSWORD

status="$(curl -sS -o /dev/null -w '%{http_code}' -c "$COOKIE_JAR" \
  -H 'Content-Type: application/json' \
  --data-binary @- "$API_URL/api/v1/auth/platform/login" <<<"$LOGIN_BODY")"
unset LOGIN_BODY

if [[ "$status" != "200" ]]; then
  echo "Falha no login (HTTP $status)." >&2
  exit 1
fi

if [[ "$JOB" == "list" ]]; then
  curl -sS -b "$COOKIE_JAR" "$API_URL/api/v1/admin/workers"
  echo
  exit 0
fi

echo "Executando $JOB..."
response_file="$(mktemp)"
trap 'rm -f "$COOKIE_JAR" "$response_file"' EXIT

status="$(curl -sS -o "$response_file" -w '%{http_code}' -b "$COOKIE_JAR" \
  --max-time 180 -X POST "$API_URL/api/v1/admin/workers/$JOB/run")"

cat "$response_file"
echo

case "$status" in
  200) exit 0 ;;
  409) echo "O job já está em execução (agendamento ou outro disparo)." >&2; exit 2 ;;
  *) echo "Falhou (HTTP $status)." >&2; exit 1 ;;
esac

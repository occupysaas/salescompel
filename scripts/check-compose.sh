#!/bin/sh
# Starts the Compose quickstart from a source build, signs in as its
# administrator, reads the API, then starts it again to show a second start
# changes nothing. It always removes the stack, its data and its .env.
# Usage: sh scripts/check-compose.sh (from the repository root).
set -eu
cd "$(dirname "$0")/.."
if [ -e .env ]; then
  echo "check-compose: .env exists; move it away first" >&2
  exit 1
fi
port=18080
base="http://localhost:$port"
admin=admin@example.com
compose() { docker compose -p sc-compose-check -f compose.yaml -f compose.build.yaml "$@"; }
secret() { head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n' | cut -c1-24; }
admin_password=$(secret)
cleanup() {
  status=$?
  if [ "$status" -ne 0 ]; then compose logs --no-color || true; fi
  compose down -v --remove-orphans || true
  rm -f .env
  exit "$status"
}
trap cleanup EXIT
{
  echo "SALESCOMPEL_VERSION=local"
  echo "SALESCOMPEL_PORT=$port"
  echo "POSTGRES_PASSWORD=$(secret)"
  echo "SALESCOMPEL_OPERATOR_PASSWORD=$(secret)"
  echo "SALESCOMPEL_RECORDS_PASSWORD=$(secret)"
  echo "SALESCOMPEL_IDENTITY_PASSWORD=$(secret)"
  echo "SALESCOMPEL_ADMIN_USERNAME=$admin"
  echo "SALESCOMPEL_ADMIN_PASSWORD=$admin_password"
  echo "SALESCOMPEL_TENANT=default"
} > .env

# wait_ready waits up to five minutes for the sign-in page, which answers
# without a token (docs/compat/plan-50-first-run-docs.md, D50-08).
wait_ready() {
  i=0
  until curl -s -o /dev/null "$base/services/oauth2/authorize"; do
    i=$((i + 1))
    if [ "$i" -gt 150 ]; then echo "check-compose: the server did not answer" >&2; return 1; fi
    sleep 2
  done
}

# sign_in prints an access token for the administrator. It uses the sign-in
# page with the PlatformCLI client, as `sf org login web` does (D50-07).
sign_in() {
  jar=$(mktemp)
  verifier=$(secret)$(secret)
  challenge=$(printf %s "$verifier" | openssl dgst -sha256 -binary | base64 | tr '+/' '-_' | tr -d '=\n')
  redirect=http://localhost:1717/OauthRedirect
  page=$(curl -sf -c "$jar" -G "$base/services/oauth2/authorize" \
    --data-urlencode client_id=PlatformCLI --data-urlencode "redirect_uri=$redirect" \
    --data-urlencode response_type=code --data-urlencode "scope=api web refresh_token" \
    --data-urlencode "code_challenge=$challenge" --data-urlencode code_challenge_method=S256)
  id=$(printf %s "$page" | sed -n 's/.*name="request_id"[[:space:]]*value="\([^"]*\)".*/\1/p' | head -n 1)
  location=$(curl -s -b "$jar" -o /dev/null -w '%{redirect_url}' -H "Origin: $base" \
    --data-urlencode "request_id=$id" --data-urlencode "username=$admin" \
    --data-urlencode "password=$admin_password" --data-urlencode decision=allow \
    "$base/services/oauth2/authorize")
  rm -f "$jar"
  code=$(printf %s "$location" | sed -n 's/.*[?&]code=\([^&]*\).*/\1/p')
  if [ -z "$code" ]; then echo "check-compose: sign-in was refused" >&2; return 1; fi
  curl -sf --data-urlencode grant_type=authorization_code --data-urlencode client_id=PlatformCLI \
    --data-urlencode "redirect_uri=$redirect" --data-urlencode "code=$code" \
    --data-urlencode "code_verifier=$verifier" "$base/services/oauth2/token" |
    sed -n 's/.*"access_token":"\([^"]*\)".*/\1/p'
}

check_api() {
  token=$(sign_in)
  if [ -z "$token" ]; then echo "check-compose: no access token" >&2; return 1; fi
  curl -sf -o /dev/null -H "Authorization: Bearer $token" "$base/services/data/v65.0/sobjects"
}

# one_shots_ok fails unless migrate and setup exited 0.
one_shots_ok() {
  for service in migrate setup; do
    code=$(docker inspect -f '{{.State.ExitCode}}' "$(compose ps -a -q "$service")")
    if [ "$code" != 0 ]; then echo "check-compose: $service exited $code" >&2; return 1; fi
  done
}

compose up -d --build
wait_ready
one_shots_ok
check_api
echo "check-compose: first start ok"

# A second start with another administrator password must keep the first.
first_password=$admin_password
sed -i.bak "s/^SALESCOMPEL_ADMIN_PASSWORD=.*/SALESCOMPEL_ADMIN_PASSWORD=$(secret)/" .env
rm -f .env.bak
compose up -d
wait_ready
one_shots_ok
admin_password=$first_password
check_api
echo "check-compose: second start ok"

# A restarted server must still be reachable on the published port, as after
# a crash or a host reboot.
compose restart server
wait_ready
check_api
echo "compose check: ok"

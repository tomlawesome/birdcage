#!/usr/bin/env bash
# alerts-stack.sh -- the infrastructure scripts/e2e/alerts.sh needs
# (#60, phone alerts): a real ntfy server and a real Apprise API server,
# both from their official images pinned by digest, both inside the
# job's own closed network -- and birdcage restarted with the settings
# an operator would give it (docs/configuration.md, "Phone alerts").
#
#   E2E_NET_INTERNAL=1 E2E_KEEP_LOGIN=1 eval "$(scripts/e2e/stack.sh up)"
#   eval "$(scripts/e2e/alerts-stack.sh up)"
#   scripts/e2e/alerts.sh
#   scripts/e2e/alerts-stack.sh down
#   scripts/e2e/stack.sh down
#
# What is real, and what is not:
#
#   - ntfy serves HTTPS itself, from a certificate of a throwaway CA made
#     for this run, with auth-default-access deny-all, a sender user that
#     may only write to one topic, a phone user that may only read it, and
#     one access token for each, made the way the operator guide says.
#     There is no upstream-base-url, so it calls nothing. This is what
#     exercises BIRDCAGE_ALERTS_CA_FILE and the token file for real.
#   - Apprise API serves plain http on the stack network, with sign-in
#     required, stateful mode on and stateless mode off, and one saved
#     configuration holding one json:// service tagged `alerts`. A login
#     made for that configuration (POST /auth/<key>, access `locked`) is
#     the one birdcage is given. This is what exercises
#     BIRDCAGE_ALERTS_ALLOW_HTTP and its warning for real.
#   - The one service Apprise forwards to is a listener in this stack
#     (the harness's own helper image, busybox nc, a handler that stores
#     each request body). Nothing leaves the stack: run stack.sh
#     with E2E_NET_INTERNAL set, so the network has no way out, and no
#     image here is given an upstream, a relay or an address to call
#     outside it. Nothing is ever sent to ntfy.sh.
#
# The third-party containers (ntfy, Apprise, the listener) do not sit on
# stack.sh's network. They sit on a network of their own, made here with
# --internal and bridge gateway mode "isolated": the bridge has no address
# on the Docker host, so a container on it cannot reach a service the host
# (in CI, the job's Docker daemon on tcp 2375, without TLS) listens on, and
# has no route out. Birdcage is joined to it as well; the journey proves
# both claims from a container on it.
#
# Every token and password is made inside a container at run time and
# lives in a volume: the sender's and the reader's ntfy tokens, Apprise's
# locked login and, for the journey's try-out cases that use the
# administrator's login, a copy of the Apprise administrator's password,
# all in CLIENT_VOL, which is mounted read-only into birdcage for the whole
# run. So birdcage can read the administrator's password here; the operator
# guide says never to give it that, and only the try-out cases ask birdcage
# to use it. The original is in OPS_VOL, which birdcage never sees. None is
# printed, put on a command line, or committed. Two more, a made-up ntfy token and a
# wrong password, are made for the journey's negative checks, as
# crowdsec-stack.sh does.
#
# Everything is named from stack.sh's own E2E_PREFIX, so `down` only
# touches what this file created and two parallel pipelines never
# collide.
set -eu
set -o pipefail

[ -n "${E2E_PREFIX:-}" ] || {
  echo "alerts-stack: E2E_PREFIX unset -- run: eval \"\$(scripts/e2e/stack.sh up)\" first" >&2
  exit 2
}

# The one place the fixtures' versions live. Both are throwaway test
# images for this one closed job, owner-approved on #60, never shipped.
# binwiederhier/ntfy v2.38.4 (Apache-2.0); caronc/apprise 2.4.0 (the
# Apprise API server, MIT). Manifest-list digests, so the runner's own
# architecture is pulled. E2E_REGISTRY_PREFIX is an optional registry
# override; unset, Docker Hub is named directly.
NTFY_IMAGE_REF="binwiederhier/ntfy@sha256:921f9adcb8687d2e72904519b572f7dafdcba51fc37984d0df5466c88ec15559"
APPRISE_IMAGE_REF="caronc/apprise@sha256:f45f635d939ec647b5f99a410020ee8fc17eea122290137072d3b5825af0703f"
NTFY_IMAGE="${E2E_REGISTRY_PREFIX:-docker.io}/$NTFY_IMAGE_REF"
APPRISE_IMAGE="${E2E_REGISTRY_PREFIX:-docker.io}/$APPRISE_IMAGE_REF"

NTFY="${E2E_PREFIX}-ntfy"
APPRISE="${E2E_PREFIX}-apprise"
LISTENER="${E2E_PREFIX}-listener"
NTFY_TLS_VOL="${E2E_PREFIX}-ntfy-tls"
NTFY_DATA_VOL="${E2E_PREFIX}-ntfy-data"
APPRISE_DATA_VOL="${E2E_PREFIX}-apprise-data"
CLIENT_VOL="${E2E_PREFIX}-alerts-client"
OPS_VOL="${E2E_PREFIX}-alerts-ops"
LISTEN_VOL="${E2E_PREFIX}-alerts-received"
# stack.sh builds this (build_helper_image): alpine with curl, openssl,
# jq and busybox. Its name is derivable from the prefix.
HELPER_IMAGE="${E2E_PREFIX}-helper"
# The third-party containers' own network (see the header): internal, with
# an isolated bridge gateway.
ALERTS_NET="${E2E_PREFIX}-alerts-net"
BIRDCAGE_CONTAINER="${E2E_BIRDCAGE:-${E2E_PREFIX}-birdcage}"

TOPIC=birdcage-alerts
APPRISE_KEY=birdcage
APPRISE_TAG=alerts
APPRISE_LOGIN=birdcage
LISTENER_PORT=9000

log() { echo "alerts-stack: $*" >&2; }
die() { log "$*"; exit 1; }

VOLUMES=("$NTFY_TLS_VOL" "$NTFY_DATA_VOL" "$APPRISE_DATA_VOL" "$CLIENT_VOL" "$OPS_VOL" "$LISTEN_VOL")

create_volumes() {
  local vol
  for vol in "${VOLUMES[@]}"; do
    docker volume create "$vol" >/dev/null || die "creating volume $vol failed"
  done
}

# generate_material makes the throwaway CA and ntfy's leaf (SAN covers the
# container name birdcage connects to), a second CA that signed nothing,
# the Apprise passwords, and a made-up ntfy token for the negative
# check. uid 1000 is what the birdcage image runs as; the secrets are
# readable by it alone.
generate_material() {
  docker run --rm \
    --volume "$NTFY_TLS_VOL:/tls" --volume "$CLIENT_VOL:/client" --volume "$OPS_VOL:/ops" \
    "$HELPER_IMAGE" sh -c "
set -eu
umask 077
cd /tmp
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
  -keyout ca-key.pem -out /tls/ca.pem -days 1 \
  -subj /CN=$E2E_PREFIX-alerts-throwaway-ca
openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
  -keyout /tls/ntfy-key.pem -out ntfy.csr -subj /CN=$NTFY
printf 'subjectAltName=DNS:%s,DNS:localhost\nbasicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\n' \
  '$NTFY' > ntfy.ext
openssl x509 -req -in ntfy.csr -CA /tls/ca.pem -CAkey ca-key.pem \
  -CAcreateserial -days 1 -extfile ntfy.ext -out /tls/ntfy.pem
rm -f ca-key.pem ntfy.csr ntfy.ext /tls/ca.srl
chmod 644 /tls/ca.pem /tls/ntfy.pem
cp /tls/ca.pem /client/ca.pem
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
  -keyout untrusted-key.pem -out /client/untrusted-ca.pem -days 1 \
  -subj /CN=$E2E_PREFIX-alerts-unrelated-ca
rm -f untrusted-key.pem
openssl rand -hex 24 > /client/apprise-password
openssl rand -hex 24 > /client/apprise-wrong-password
printf 'tk_%s\n' \"\$(head -c 4096 /dev/urandom | tr -dc 'a-z0-9' | head -c 29)\" > /client/ntfy-token-unknown
openssl rand -hex 24 > /ops/apprise-admin-password
# For the journey's one try-out with the administrator's login: birdcage is
# handed it only so a case can show what Apprise does with it. The operator
# guide says never to give birdcage this login.
cp /ops/apprise-admin-password /client/apprise-admin-password
# curl reads this with -K: the administrator's password is never an argument.
printf 'user = \"admin:%s\"\n' \"\$(cat /ops/apprise-admin-password)\" > /ops/apprise-admin.curl
chown 1000:1000 /client/*
chmod 644 /client/ca.pem /client/untrusted-ca.pem
chmod 400 /client/apprise-password /client/apprise-admin-password /client/apprise-wrong-password /client/ntfy-token-unknown
[ -s /tls/ntfy.pem ] && [ -s /tls/ntfy-key.pem ] && [ -s /client/apprise-password ] \
  && [ \"\$(wc -c < /client/ntfy-token-unknown)\" -eq 33 ]
" || die "generating the throwaway CA, certificate and passwords failed"
}

# run_ntfy starts the server alone: HTTPS only (no plain listener, so the
# journey can point an http:// address at the HTTPS port), every topic
# closed by default, no upstream.
run_ntfy() {
  docker run --detach --name "$NTFY" --network "$ALERTS_NET" \
    --pids-limit 128 --memory 256m \
    --volume "$NTFY_TLS_VOL:/tls:ro" \
    --volume "$NTFY_DATA_VOL:/var/lib/ntfy" \
    --env NTFY_BASE_URL="https://$NTFY" \
    --env NTFY_LISTEN_HTTP=- \
    --env NTFY_LISTEN_HTTPS=:443 \
    --env NTFY_CERT_FILE=/tls/ntfy.pem \
    --env NTFY_KEY_FILE=/tls/ntfy-key.pem \
    --env NTFY_AUTH_FILE=/var/lib/ntfy/user.db \
    --env NTFY_AUTH_DEFAULT_ACCESS=deny-all \
    --env NTFY_CACHE_FILE=/var/lib/ntfy/cache.db \
    "$NTFY_IMAGE" serve >/dev/null || die "starting $NTFY failed"
}

create_network() {
  docker network create --internal \
    --opt com.docker.network.bridge.gateway_mode_ipv4=isolated "$ALERTS_NET" >/dev/null \
    || die "creating network $ALERTS_NET failed (needs a Docker that supports bridge gateway mode isolated)"
  [ "$(docker network inspect --format '{{.Internal}}' "$ALERTS_NET")" = true ] || die "network $ALERTS_NET is not internal"
}

tools() { # run a command in a helper-image container on the alerts network
  docker run --rm --network "$ALERTS_NET" \
    --volume "$NTFY_TLS_VOL:/tls:ro" --volume "$CLIENT_VOL:/client:ro" \
    --volume "$OPS_VOL:/ops:ro" --volume "$LISTEN_VOL:/received:ro" \
    "$HELPER_IMAGE" sh -c "$*"
}

ntfy_ready() {
  local attempt
  for attempt in $(seq 1 60); do
    if grep -q '"healthy": *true' <<< "$(tools "curl -sS --max-time 5 --cacert /tls/ca.pem https://$NTFY/v1/health" 2>/dev/null)"; then
      log "$NTFY answered /v1/health over TLS (attempt $attempt)"
      return 0
    fi
    sleep 1
  done
  log "$NTFY never answered /v1/health; its log follows"
  docker logs "$NTFY" >&2 || true
  die "ntfy did not come up"
}

# make_token_file runs `ntfy token add` for a user and writes only the
# token to a file in the client volume: the output goes through a pipe
# into a container, never to a terminal or a log.
make_token_file() { # make_token_file <user> <file>
  docker exec "$NTFY" ntfy token add --label=birdcage "$1" \
    | docker run --rm --interactive --volume "$CLIENT_VOL:/client" "$HELPER_IMAGE" sh -c "
set -eu
umask 077
sed -n 's/.*\\(tk_[A-Za-z0-9]*\\).*/\\1/p' > /client/$2
[ \"\$(wc -c < /client/$2)\" -eq 33 ]
chown 1000:1000 /client/$2
chmod 400 /client/$2
" || die "making the token file $2 failed"
}

# setup_ntfy is the operator guide's step: a sender that may only write to
# one topic, a phone that may only read it, a token each. The users'
# passwords are made inside the container and never leave it; both users
# are used by token alone.
setup_ntfy() {
  local user
  for user in birdcage-sender birdcage-phone; do
    docker exec "$NTFY" sh -c "NTFY_PASSWORD=\$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n') ntfy user add $user" >/dev/null 2>&1 \
      || die "ntfy user add $user failed"
  done
  docker exec "$NTFY" ntfy access birdcage-sender "$TOPIC" write-only >/dev/null 2>&1 || die "ntfy access (sender) failed"
  docker exec "$NTFY" ntfy access birdcage-phone "$TOPIC" read-only >/dev/null 2>&1 || die "ntfy access (phone) failed"
  make_token_file birdcage-sender ntfy-token
  make_token_file birdcage-phone ntfy-reader-token
}

# run_listener starts the one service Apprise forwards to: a busybox nc
# server whose handler answers 200 and stores each POST body under
# /received (the helper image has no httpd applet).
run_listener() {
  docker run --detach --name "$LISTENER" --network "$ALERTS_NET" \
    --pids-limit 64 --memory 32m \
    --volume "$LISTEN_VOL:/received" \
    "$HELPER_IMAGE" sh -c "
set -eu
cat > /handler.sh <<'HANDLER'
#!/bin/sh
len=0
while IFS= read -r line; do
  line=\$(printf '%s' \"\$line\" | tr -d '\\r')
  [ -z \"\$line\" ] && break
  case \$line in [Cc]ontent-[Ll]ength:*) len=\${line#*:} ;; esac
done
head -c \$((len)) > \"/received/\$(date +%s)-\$\$.json\"
printf 'HTTP/1.1 200 OK\\r\\nContent-Length: 2\\r\\nConnection: close\\r\\n\\r\\nok'
HANDLER
chmod 755 /handler.sh
exec nc -lk -p $LISTENER_PORT -e /handler.sh
" >/dev/null || die "starting $LISTENER failed"
}

# run_apprise <yes|no> starts the server the way the operator guide says:
# sign-in required, stateless mode disabled, and (the argument) the
# configuration lock. The guide's lock stops the saving of a configuration,
# so it is `no` while setup_apprise saves one and `yes` for the journey. The administrator's
# password is read from a mounted file by a wrapper, never passed as an
# environment value or an argument.
run_apprise() {
  docker run --detach --name "$APPRISE" --network "$ALERTS_NET" \
    --pids-limit 256 --memory 768m \
    --volume "$APPRISE_DATA_VOL:/config" \
    --volume "$OPS_VOL:/ops:ro" \
    --env APPRISE_WORKER_COUNT=2 \
    --env APPRISE_AUTH_REQUIRED=yes \
    --env APPRISE_USER=admin \
    --env APPRISE_STATEFUL_MODE=simple \
    --env APPRISE_STATELESS_MODE=disabled \
    --env "APPRISE_CONFIG_LOCK=$1" \
    --entrypoint sh \
    "$APPRISE_IMAGE" -c 'APPRISE_PASSWORD="$(cat /ops/apprise-admin-password)"; export APPRISE_PASSWORD; exec /opt/apprise/webapp/supervisord-startup' \
    >/dev/null || die "starting $APPRISE failed"
}

apprise_ready() {
  local attempt
  for attempt in $(seq 1 90); do
    if grep -q '^200$' <<< "$(tools "curl -sS --max-time 5 -K /ops/apprise-admin.curl -o /dev/null -w '%{http_code}' http://$APPRISE:8000/status" 2>/dev/null)"; then
      log "$APPRISE answered /status (attempt $attempt)"
      return 0
    fi
    sleep 1
  done
  log "$APPRISE never answered /status; its log follows"
  docker logs "$APPRISE" >&2 || true
  die "Apprise API did not come up"
}

# setup_apprise saves the one configuration (one tagged json:// service
# that points at the listener) and makes the `locked` login birdcage uses
# for it, as the operator guide's last paragraph says.
setup_apprise() {
  local code
  code="$(tools "
jq -nc --arg c '$APPRISE_TAG=json://$LISTENER:$LISTENER_PORT/hook' '{config: \$c, format: \"text\"}' \
  | curl -sS --max-time 10 -K /ops/apprise-admin.curl -o /dev/null -w '%{http_code}' \
    -H 'Content-Type: application/json' --data-binary @- http://$APPRISE:8000/add/$APPRISE_KEY
")" || die "saving the Apprise configuration failed"
  [ "$code" = 200 ] || die "saving the Apprise configuration answered $code, want 200"
  code="$(tools "
jq -nc --arg u '$APPRISE_LOGIN' --rawfile p /client/apprise-password '{username: \$u, password: (\$p | rtrimstr(\"\\n\")), access: \"locked\"}' \
  | curl -sS --max-time 10 -K /ops/apprise-admin.curl -o /dev/null -w '%{http_code}' \
    -H 'Content-Type: application/json' --data-binary @- http://$APPRISE:8000/auth/$APPRISE_KEY
")" || die "making the locked Apprise login failed"
  [ "$code" = 200 ] || die "making the locked Apprise login answered $code, want 200"
}

# birdcage's settings are the operator's: nothing but names, addresses
# and the paths of mounted files.
restart_birdcage_with_alerts() {
  "$E2E_STACK" restart-birdcage \
    --volume "$CLIENT_VOL:/alerts:ro" \
    --env "BIRDCAGE_PUBLIC_URL=https://$BIRDCAGE_CONTAINER:8080" \
    --env "BIRDCAGE_ALERTS_NTFY_URL=https://$NTFY" \
    --env "BIRDCAGE_ALERTS_NTFY_TOPIC=$TOPIC" \
    --env BIRDCAGE_ALERTS_NTFY_TOKEN_FILE=/alerts/ntfy-token \
    --env BIRDCAGE_ALERTS_CA_FILE=/alerts/ca.pem \
    --env "BIRDCAGE_ALERTS_APPRISE_URL=http://$APPRISE:8000" \
    --env "BIRDCAGE_ALERTS_APPRISE_KEY=$APPRISE_KEY" \
    --env "BIRDCAGE_ALERTS_APPRISE_TAG=$APPRISE_TAG" \
    --env "BIRDCAGE_ALERTS_APPRISE_USER=$APPRISE_LOGIN" \
    --env BIRDCAGE_ALERTS_APPRISE_PASSWORD_FILE=/alerts/apprise-password \
    --env BIRDCAGE_ALERTS_ALLOW_HTTP=true \
    >&2 || die "restarting birdcage with phone alerts configured failed"
}

up() {
  command -v docker >/dev/null 2>&1 || die "docker is not on PATH"
  [ -n "${E2E_STACK:-}" ] && [ -n "${E2E_NET:-}" ] && [ -n "${E2E_BIRDCAGE:-}" ] \
    || die "E2E_STACK/E2E_NET/E2E_BIRDCAGE unset -- run: eval \"\$(scripts/e2e/stack.sh up)\" first"
  down_alerts >/dev/null 2>&1 || true

  # The whole point of the closed network: if the stack was brought up
  # without E2E_NET_INTERNAL, nothing here may run.
  [ "$(docker network inspect --format '{{.Internal}}' "$E2E_NET")" = true ] \
    || die "network $E2E_NET is not internal -- run stack.sh up with E2E_NET_INTERNAL=1; this stack may have no way out"

  docker pull --quiet "$NTFY_IMAGE" >/dev/null || die "pulling $NTFY_IMAGE failed"
  docker pull --quiet "$APPRISE_IMAGE" >/dev/null || die "pulling $APPRISE_IMAGE failed"
  create_network
  create_volumes
  generate_material
  run_ntfy
  ntfy_ready
  setup_ntfy
  run_listener
  run_apprise no
  apprise_ready
  setup_apprise
  docker rm --force "$APPRISE" >/dev/null || die "removing $APPRISE failed"
  run_apprise yes
  apprise_ready
  restart_birdcage_with_alerts
  docker network connect "$ALERTS_NET" "$BIRDCAGE_CONTAINER" || die "joining birdcage to $ALERTS_NET failed"

  cat <<EOF
export ALERTS_NET=$ALERTS_NET
export ALERTS_NTFY=$NTFY
export ALERTS_APPRISE=$APPRISE
export ALERTS_LISTENER=$LISTENER
export ALERTS_TOPIC=$TOPIC
export ALERTS_APPRISE_KEY=$APPRISE_KEY
export ALERTS_APPRISE_TAG=$APPRISE_TAG
export ALERTS_APPRISE_LOGIN=$APPRISE_LOGIN
export ALERTS_STACK=$(cd "$(dirname "$0")" && pwd)/alerts-stack.sh
EOF
}

down_alerts() {
  local name vol
  for name in "$NTFY" "$APPRISE" "$LISTENER"; do
    docker rm --force "$name" >/dev/null 2>&1 || true
  done
  for vol in "${VOLUMES[@]}"; do
    docker volume rm --force "$vol" >/dev/null 2>&1 || true
  done
  docker network disconnect --force "$ALERTS_NET" "$BIRDCAGE_CONTAINER" >/dev/null 2>&1 || true
  docker network rm "$ALERTS_NET" >/dev/null 2>&1 || true
  # The images are shared, digest-pinned pulls, not something this file
  # built, so they are left for the next run.
}

# down also removes the birdcage container, which stack.sh owns and would
# remove a moment later anyway: restart_birdcage_with_alerts started it
# with this file's client volume mounted, and Docker will not delete a
# volume a container still holds.
down() {
  docker rm --force "$BIRDCAGE_CONTAINER" >/dev/null 2>&1 || true
  down_alerts
}

# received prints the request bodies the Apprise listener stored, one JSON
# object per line, oldest first.
received() {
  # shellcheck disable=SC2016  # the loop runs inside the helper, not here
  tools 'for f in $(ls /received | sort); do cat /received/$f; echo; done'
}

case "${1:-}" in
  up) up ;;
  down) down ;;
  # tools <sh command>: the helper image on the stack's network with the
  # stack's volumes read-only at /tls, /client, /ops and /received.
  tools) shift; tools "$@" ;;
  # ntfy-messages [topic] [token-file]: what the ntfy server holds for a
  # topic, as one JSON object per line, read with the phone user's token.
  ntfy-messages)
    shift
    tools "curl -sS --max-time 10 --cacert /tls/ca.pem -K - https://$NTFY/${1:-$TOPIC}/json?poll=1 <<EOT
header = \"Authorization: Bearer \$(cat /client/ntfy-reader-token)\"
EOT" ;;
  # received: the request bodies the Apprise listener stored, one JSON
  # object per line, oldest first.
  received) received ;;
  listener) shift; docker "$1" "$LISTENER" ;;
  *)
    echo "usage: $0 {up|down|tools <sh command>|ntfy-messages [topic]|received|listener {stop|start}}" >&2
    exit 2 ;;
esac

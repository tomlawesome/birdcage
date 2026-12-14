#!/usr/bin/env bash
# stack.sh -- stand up the real birdcage stack (both shipped images, a
# private network, real TLS, one enrolled canary) and hand back the
# environment every scripts/e2e/*.sh journey runs against.
#
# Shape borrowed from mikroview's scripts/live-container.sh, which
# proved it: `up` prints shell assignments you eval, `down` tears
# everything down, `logs` shows a container's output. Names are fixed
# (E2E_PREFIX), so `down` still cleans up after a run that was killed
# half way.
#
#   eval "$(scripts/e2e/stack.sh up)"
#   scripts/e2e/enrol-and-hit.sh
#   scripts/e2e/refusals.sh
#   scripts/e2e/stack.sh down
#
# Add a journey by adding a file next to this one (see #79 port scan,
# #80 mail, #81 dashboard). Do not add journey logic here: this file
# deploys the stack and nothing else, exactly as live-container.sh
# stays out of the scenarios that import it.
#
# What it deploys, and why each part is the real thing rather than a
# stand-in:
#
#   - Both images, built from this checkout by the same Dockerfiles
#     `docker build` ships, so a journey exercises the distroless
#     runtime, the non-root uid and the hardening flags, not a
#     `go build` on the host.
#   - The dashboard listener runs HTTPS with an operator-supplied
#     certificate (issue #63's ModeCert) minted here from a throwaway
#     CA -- never the loopback-plain-HTTP escape hatch, which is the
#     one mode a real deployment must not be in.
#   - The ingest (8443) and enrolment (8444) listeners serve
#     certificates birdcage's own CA mints, and BIRDCAGE_ADVERTISE_HOST
#     is the container name, so the canary reaches birdcage at the
#     address that certificate actually covers.
#   - The dashboard needs a sign-in (#8, ADR-0016): birdcage starts
#     with a fresh sign-in key, and `up` creates the first admin from
#     the setup code it logs, signs in with a password and an
#     authenticator code, and mints the read API token every journey
#     carries (sign_in below) -- the same steps an operator takes.
#   - The canary is enrolled by running the `docker run` command
#     `birdcage canary enrol` printed, not a hand-written equivalent --
#     see run_printed_command below for the three things the test
#     environment forces us to change and why.
#
# Storage is either engine the product ships. E2E_BACKEND=postgres
# starts a Postgres on the stack's network and points birdcage at it;
# the default is SQLite. E2E_DATABASE_URL overrides both and aims the
# stack at a server somebody else is running.
#
# Journeys never ask which engine is underneath: anything they cannot
# reach through the API goes through `stack.sh query`, which speaks to
# whichever one is there. That is deliberate -- a journey written
# against SQLite proves nothing about Postgres, which is how a project
# ends up saying it supports an engine it only compiles against.
set -eu

E2E_PREFIX="${E2E_PREFIX:-birdcage-e2e}"

NET="$E2E_PREFIX-net"
BIRDCAGE="$E2E_PREFIX-birdcage"
CANARY="$E2E_PREFIX-canary"
# The address holder (#126) and OpenCanary's own container (#132): since
# #132, OpenCanary is always a separate container joining the holder,
# whether or not the SMB lure is also deployed -- so this base stack
# needs both now, not only scripts/e2e/smb-lure-stack.sh's own second
# canary.
HOLDER="$E2E_PREFIX-holder"
OPENCANARY="$E2E_PREFIX-opencanary"
HELPER_IMAGE="$E2E_PREFIX-helper"
DATA_VOL="$E2E_PREFIX-data"
TLS_VOL="$E2E_PREFIX-tls"
WORK_VOL="$E2E_PREFIX-work"
PG="$E2E_PREFIX-postgres"
STATE_VOL="$E2E_PREFIX-state"
LOG_VOL="$E2E_PREFIX-log"
# The sign-in key (#8, ADR-0016): its own volume, mounted read-only into
# birdcage and into nothing else -- not even the helper, which mounts
# every other volume.
KEY_VOL="$E2E_PREFIX-key"

# Default tags are prefixed, which is also what makes `down` safe to
# let remove them: it only ever deletes an image tag beginning with
# E2E_PREFIX, so pointing this at an image you built yourself
# (E2E_BIRDCAGE_IMAGE=birdcage:local) never deletes it.
#
# `up` also treats a set override differently from the default (#98):
# CI sets these to the tags build:images already built from this exact
# commit, so the journey tests those bytes rather than a second build of
# the same source. build_image below skips building when the tag already
# exists either way, but only dies loudly on a miss when one of these was
# set -- a workstation with neither set still builds from scratch, which
# is the only way to debug a red job with no pipeline to hand it images.
BIRDCAGE_IMAGE="${E2E_BIRDCAGE_IMAGE:-$E2E_PREFIX-birdcage-image}"
MOCKINGBIRD_IMAGE="${E2E_MOCKINGBIRD_IMAGE:-$E2E_PREFIX-mockingbird-image}"
# OpenCanary's own image (#132) and the address holder's (#126), same
# override convention as the two above: E2E_OPENCANARY_IMAGE/
# E2E_HOLDER_IMAGE are what CI points at build:images' own tags; unset,
# a workstation builds both here.
OPENCANARY_IMAGE="${E2E_OPENCANARY_IMAGE:-$E2E_PREFIX-opencanary-image}"
HOLDER_IMAGE="${E2E_HOLDER_IMAGE:-$E2E_PREFIX-holder-image}"
# Always this harness's own build, never overridable the way the two
# images above are: the certificate baked into it is generated fresh
# every run (build_postgres_tls_image below), so there is never a
# reason to point this at one built by hand.
PG_IMAGE="$E2E_PREFIX-postgres-image"

# E2E_BACKEND picks the database: sqlite (the default) or postgres.
# Postgres is not an exotic variant to get to later -- it is one of the
# two engines the product ships, migrations behave differently on it,
# and a journey that only ever ran on SQLite has not tested it. `up`
# starts the server itself, so a caller says E2E_BACKEND=postgres and
# nothing else.
#
# E2E_DATABASE_URL still works and wins: it points the stack at a
# Postgres somebody else is running.
E2E_BACKEND="${E2E_BACKEND:-sqlite}"

# The canary name and lane journey 1 asserts on.
CANARY_NAME="${E2E_CANARY_NAME:-e2e-canary}"
CANARY_LANE="${E2E_CANARY_LANE:-e2e}"

# E2E_DASHBOARD_MODE picks which of issue #63's dashboard TLS modes the
# stack runs: "cert" (the default -- an operator-supplied certificate
# from a throwaway CA, generate_tls below) or "own-ca" (no dashboard
# certificate configured at all, so birdcage mints its own from its own
# CA -- the new default this issue adds; see
# scripts/e2e/dashboard-own-ca.sh). Existing journeys ask for "cert"
# unchanged, matching the comment above about why: an operator
# certificate is the one mode a real deployment must not be missing
# coverage for either.
E2E_DASHBOARD_MODE="${E2E_DASHBOARD_MODE:-cert}"

# E2E_CLIENT_CERT_TTL, when set, is handed to birdcage as
# BIRDCAGE_TEST_CLIENT_CERT_TTL (docs/configuration.md) -- a Go
# duration that shortens every issued or renewed client certificate's
# life, for scripts/e2e/agent-credentials.sh's renewal and expiry
# journeys (#130). Unset by default: every other journey gets the real
# seven-day certificate, which is what "test only" means.
E2E_CLIENT_CERT_TTL="${E2E_CLIENT_CERT_TTL:-}"

REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
. "$REPO_ROOT/scripts/e2e/delivered-conf.sh"

log() { echo "stack: $*" >&2; }
die() { echo "stack: $*" >&2; exit 1; }

# birdcage_log shows birdcage's log on stderr for a failure, with the
# one-time setup and unlock codes (#8) blanked: until the first admin
# exists, the setup code makes whoever reads it the admin, and the
# unlock code (logged after repeated failed admin sign-ins) lifts that
# admin's sign-in disable.
birdcage_log() {
  docker logs "$BIRDCAGE" 2>&1 | sed -E 's/with (setup|unlock) code [A-Za-z0-9-]+/with \1 code <redacted>/g' >&2 || true
}

# ---------------------------------------------------------------------
# helper -- one throwaway container with curl, openssl and sqlite, on
# the stack's network, holding every volume a journey needs to look
# into. Built once by `up` so a journey does not pay for `apk add` on
# every assertion.
#
# Mounts: /tls (the throwaway dashboard CA and leaf), /work (this
# harness's own scratch: the enrolment output, birdcage's CA
# certificate, the dashboard API token's header file), /data (birdcage's data directory, read-only -- the
# SQLite database and the CA live here), /state (the canary's state
# directory, read-only -- its bearer token and client certificate).
# ---------------------------------------------------------------------
helper() {
  docker run --rm --network "$NET" \
    --volume "$TLS_VOL:/tls:ro" \
    --volume "$WORK_VOL:/work" \
    --volume "$DATA_VOL:/data:ro" \
    --volume "$STATE_VOL:/state:ro" \
    "$HELPER_IMAGE" sh -c "$*"
}

# helper_in is helper with stdin attached, for writing a file into the
# work volume without it ever touching the host filesystem (the runner
# job container's filesystem is not the docker host's).
helper_in() {
  docker run --rm --interactive \
    --volume "$WORK_VOL:/work" \
    "$HELPER_IMAGE" sh -c "$*"
}

# helper_script is helper with a script on stdin rather than a command
# line: `sh -s -- <args>` reads it. For sign_in below, whose script is
# two files of this checkout that the helper container cannot otherwise
# see (under a remote Docker socket there is no shared filesystem).
helper_script() {
  docker run --rm --interactive --network "$NET" \
    --volume "$TLS_VOL:/tls:ro" \
    --volume "$WORK_VOL:/work" \
    "$HELPER_IMAGE" sh -s -- "$@"
}

build_helper_image() {
  # E2E_HELPER_IMAGE_SOURCE: an image to tag as the helper instead of building
  # one. live-check.sh runs where no Alpine mirror is reachable, so it builds
  # the helper from local layers and hands it over under its own name (down
  # removes $HELPER_IMAGE, so it cannot be built before `up`).
  if [ -n "${E2E_HELPER_IMAGE_SOURCE:-}" ]; then
    docker tag "$E2E_HELPER_IMAGE_SOURCE" "$HELPER_IMAGE" \
      || die "E2E_HELPER_IMAGE_SOURCE=$E2E_HELPER_IMAGE_SOURCE does not exist"
    return 0
  fi
  printf 'FROM %s\nRUN apk add --no-cache curl openssl sqlite jq\n' "${ALPINE_IMAGE:-alpine:3.25}" \
    | docker build --quiet --tag "$HELPER_IMAGE" - >/dev/null
}

build_image() { # build_image <tag> <dockerfile> <override-var-name-or-empty>
  if docker image inspect "$1" >/dev/null 2>&1; then
    log "using existing image $1"
    return 0
  fi
  # $3 is only non-empty when the tag came from E2E_BIRDCAGE_IMAGE or
  # E2E_MOCKINGBIRD_IMAGE (#98): those name an image CI already built
  # from this exact commit (build:images), so a miss there is not "build
  # one" but "the thing that was supposed to exist is not there" -- a CI
  # wiring bug, not a reason to test different bytes than the job
  # claims to. Silently building a substitute is the failure this issue
  # removes: a journey that does that is testing a build nobody judged.
  if [ -n "$3" ]; then
    die "$3=$1 names no local image -- it should have been built by build:images and handed to this job; refusing rather than building a different one"
  fi
  log "building $1 from $2 (this takes a few minutes the first time)"
  # The same release stamp build:images gives every image, so a local
  # run reports a release version the way CI's does: scripts/e2e/upgrade.sh
  # (#54) needs one on birdcage and the agent, since "dev" is never behind
  # anything. Unstamped ("dev", the Dockerfiles' default) when this is not
  # a git checkout.
  local stamp="" commit
  if commit="$(git -C "$REPO_ROOT" rev-parse HEAD 2>/dev/null)"; then
    stamp="$("$REPO_ROOT/scripts/release-version.sh" --stamp "$commit")" \
      || die "scripts/release-version.sh could not stamp $commit"
  fi
  docker build ${stamp:+--build-arg "VERSION=$stamp"} --file "$REPO_ROOT/$2" --tag "$1" "$REPO_ROOT" >/dev/null \
    || die "building $1 from $2 failed"
}

# ---------------------------------------------------------------------
# generate_tls -- a throwaway CA and a leaf for the dashboard listener,
# the same shape test:image:mockingbird already uses for its state
# volume. The leaf's SANs must cover the container name, because that
# is the host a journey's curl asks for; without them every request
# fails certificate verification and the journey reads as a product
# failure rather than a harness one.
#
# The CA key is deleted as soon as the leaf is signed: nothing else is
# ever issued from it, and leaving it in a volume a journey mounts
# would be a private key sitting somewhere it need not be.
# ---------------------------------------------------------------------
generate_tls() {
  # Its own container rather than helper(), which mounts /tls read-only
  # on purpose: a journey has no business rewriting the certificate the
  # thing under test is serving.
  docker run --rm --volume "$TLS_VOL:/tls" "$HELPER_IMAGE" sh -c "
set -eu
cd /tmp
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
  -keyout ca-key.pem -out /tls/dashboard-ca.pem -days 1 \
  -subj /CN=$E2E_PREFIX-throwaway-ca
openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
  -keyout /tls/server-key.pem -out server.csr -subj /CN=$BIRDCAGE
printf 'subjectAltName=DNS:%s,DNS:localhost,IP:127.0.0.1\nbasicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\n' \
  '$BIRDCAGE' > server.ext
openssl x509 -req -in server.csr -CA /tls/dashboard-ca.pem -CAkey ca-key.pem \
  -CAcreateserial -days 1 -extfile server.ext -out /tls/server.pem
rm -f ca-key.pem server.csr server.ext /tls/dashboard-ca.srl
# uid 1000 is what the birdcage image runs as; it must be able to read
# both files it was pointed at, and only it should read the key.
chown 1000:1000 /tls/server.pem /tls/server-key.pem /tls/dashboard-ca.pem
chmod 644 /tls/server.pem /tls/dashboard-ca.pem
chmod 600 /tls/server-key.pem
" || die "generating the throwaway dashboard CA and leaf failed"
}

# ---------------------------------------------------------------------
# generate_auth_key -- the sign-in key birdcage seals its accounts and
# API tokens under (#8, BIRDCAGE_AUTH_KEY_FILE): 32 fresh random bytes
# per run, made inside a container straight into KEY_VOL, so they never
# touch the host, a log or the repository. Owned by uid 1000 (the
# birdcage image's user), readable by it alone, and mounted read-only.
# A restart of birdcage (restart_birdcage, lifecycle.sh) reuses the same
# volume, so the accounts and the journeys' token survive it, as they
# would for an operator.
# ---------------------------------------------------------------------
generate_auth_key() {
  docker run --rm --volume "$KEY_VOL:/key" "$HELPER_IMAGE" sh -c "
set -eu
umask 077
head -c 32 /dev/urandom > /key/auth.key
[ \"\$(wc -c < /key/auth.key)\" -eq 32 ]
chown 1000:1000 /key/auth.key
chmod 400 /key/auth.key
" || die "generating the sign-in key failed"
}

# build_postgres_tls_image builds a one-line derived Postgres image
# carrying a throwaway server certificate, the same way mikroview's e2e
# harness does (its scripts/live-container.sh and the test:postgres job
# in its .gitlab-ci.yml) -- because birdcage now refuses (#84) any
# DATABASE_URL weaker than sslmode=verify-full, and the stock
# postgres:18-alpine image serves no certificate at all, so a plain
# server would be refused at boot before a single query runs.
#
# `docker build <dir>` tars the given local directory and sends it to
# the daemon as the build's context over the API, the same as
# build_image above -- so this needs no filesystem shared with a
# remote DOCKER_HOST, and nothing is written to the repository.
#
# Self-signed, CN/SAN = $PG: the certificate is its own CA (there is
# nothing else to sign it), and $PG is the hostname birdcage's
# DATABASE_URL will name and verify-full will check the certificate
# against -- the same reason generate_tls's dashboard leaf above covers
# $BIRDCAGE. One day's validity: this is a throwaway server that lives
# only for the length of one job.
build_postgres_tls_image() {
  local ctx
  ctx="$(mktemp -d)" || die "creating the postgres TLS build context failed"
  openssl req -x509 -newkey rsa:2048 -nodes -days 1 \
    -keyout "$ctx/server.key" -out "$ctx/server.crt" \
    -subj "/CN=$PG" -addext "subjectAltName=DNS:$PG" \
    || { rm -rf "$ctx"; die "generating the postgres TLS certificate failed"; }
  # $POSTGRES18_IMAGE is CI's image pin (refs #128,
  # .gitlab-ci.yml); unset on a workstation, where the plain Docker Hub
  # tag is what was always pulled here.
  cat > "$ctx/Dockerfile" <<DOCKERFILE
FROM ${POSTGRES18_IMAGE:-postgres:18-alpine}
COPY server.crt server.key /certs/
RUN chown postgres:postgres /certs/server.crt /certs/server.key \\
 && chmod 644 /certs/server.crt && chmod 600 /certs/server.key
DOCKERFILE
  docker build --quiet --tag "$PG_IMAGE" "$ctx" >/dev/null \
    || { rm -rf "$ctx"; die "building the TLS-enabled postgres image failed"; }

  # Into the same throwaway-TLS volume generate_tls uses: start_birdcage
  # mounts it read-only at /tls, and this is the CA birdcage's
  # DATABASE_URL sslrootcert will be pointed at -- the certificate is
  # its own CA, so the file birdcage trusts and the file the server
  # presents are the same bytes.
  docker run --rm --interactive --volume "$TLS_VOL:/tls" "$HELPER_IMAGE" \
    sh -c "cat > /tls/postgres-ca.pem && chmod 644 /tls/postgres-ca.pem" \
    < "$ctx/server.crt" \
    || { rm -rf "$ctx"; die "could not export the postgres CA certificate"; }
  rm -rf "$ctx"
}

# start_postgres runs the second engine the product supports, serving
# the certificate build_postgres_tls_image just baked in.
start_postgres() {
  docker run --detach --name "$PG" --network "$NET" \
    --env POSTGRES_PASSWORD=e2e --env POSTGRES_DB=birdcage \
    --pids-limit 128 --memory 512m \
    "$PG_IMAGE" \
    -c ssl=on -c ssl_cert_file=/certs/server.crt -c ssl_key_file=/certs/server.key \
    >/dev/null || die "starting $PG failed"

  # pg_isready, not a port check: Postgres accepts connections on 5432
  # well before it will answer a query, and a port check hands over a
  # server that then refuses the first migration. Run inside the
  # container over its local socket, so this needs no client
  # certificate of its own and says nothing about whether TLS is
  # actually configured right -- start_birdcage's own wait, connecting
  # over the network with sslmode=verify-full, is what proves that.
  local attempt
  for attempt in $(seq 1 60); do
    if docker exec "$PG" pg_isready -U postgres -d birdcage >/dev/null 2>&1; then
      log "postgres ready on attempt $attempt"
      return 0
    fi
    sleep 1
  done
  log "postgres never became ready; its log follows"
  docker logs "$PG" >&2 || true
  die "postgres did not become ready"
}

# start_birdcage's arguments, if any, are extra `docker run` flags placed
# before the image name -- only ever from restart_birdcage below, for a
# journey whose configuration has to exist before birdcage reads it.
start_birdcage() {
  # Hardening matches test:image:birdcage: read-only root, every
  # capability dropped, no-new-privileges. A journey that only passes
  # with these relaxed is a finding about the shipped image, not a
  # harness problem. (The canary is the opposite case -- see
  # run_printed_command.)
  local db_env=()
  if [ -n "${E2E_DATABASE_URL:-}" ]; then
    db_env=(--env "DATABASE_URL=$E2E_DATABASE_URL")
  fi

  local ttl_env=()
  if [ -n "$E2E_CLIENT_CERT_TTL" ]; then
    log "BIRDCAGE_TEST_CLIENT_CERT_TTL=$E2E_CLIENT_CERT_TTL -- every certificate this stack issues is short-lived, test only"
    ttl_env=(--env "BIRDCAGE_TEST_CLIENT_CERT_TTL=$E2E_CLIENT_CERT_TTL")
  fi

  # dashboard_env picks the two dashboard TLS modes this harness
  # exercises: "cert" points BIRDCAGE_HTTP_TLS_CERT/_KEY at the
  # throwaway CA's leaf (generate_tls above); "own-ca" sets neither, so
  # birdcage falls to issue #63's new default and mints its own leaf
  # from BIRDCAGE_CA_DIR -- BIRDCAGE_DASHBOARD_HOST names this
  # container so the leaf's SAN actually covers the name a journey
  # connects to, the same reason BIRDCAGE_ADVERTISE_HOST is set for the
  # ingest listener below.
  local dashboard_env=()
  case "$E2E_DASHBOARD_MODE" in
    own-ca)
      dashboard_env=(--env "BIRDCAGE_DASHBOARD_HOST=$BIRDCAGE")
      ;;
    cert)
      dashboard_env=(
        --env BIRDCAGE_HTTP_TLS_CERT=/tls/server.pem
        --env BIRDCAGE_HTTP_TLS_KEY=/tls/server-key.pem
      )
      ;;
    *)
      die "unknown E2E_DASHBOARD_MODE=$E2E_DASHBOARD_MODE (want cert or own-ca)"
      ;;
  esac

  docker run --detach --name "$BIRDCAGE" --network "$NET" \
    --read-only --tmpfs /tmp:rw,noexec,nosuid,size=16m \
    --cap-drop ALL --security-opt no-new-privileges \
    --pids-limit 128 --memory 512m --cpus 1.0 \
    --volume "$DATA_VOL:/var/lib/birdcage" \
    --volume "$TLS_VOL:/tls:ro" \
    --volume "$KEY_VOL:/auth:ro" \
    --env BIRDCAGE_AUTH_KEY_FILE=/auth/auth.key \
    --env BIRDCAGE_HTTP_ADDR=:8080 \
    "${dashboard_env[@]}" \
    --env BIRDCAGE_INGEST_ADDR=:8443 \
    --env BIRDCAGE_ENROL_ADDR=:8444 \
    --env BIRDCAGE_ADVERTISE_HOST="$BIRDCAGE" \
    "${db_env[@]}" \
    "${ttl_env[@]}" \
    "$@" \
    "$BIRDCAGE_IMAGE" >/dev/null || die "starting $BIRDCAGE failed"

  # own-ca mode has no throwaway dashboard CA to trust against -- wait
  # for birdcage to write its own CA certificate (generated at process
  # start, well before the dashboard listener binds) and use that
  # instead. copy_birdcage_ca is safe to call again later in `up`; it
  # just re-copies the same file.
  local dashboard_cacert=/tls/dashboard-ca.pem
  if [ "$E2E_DASHBOARD_MODE" = own-ca ]; then
    local ca_attempt
    for ca_attempt in $(seq 1 60); do
      if helper "test -f /data/ca/ca.pem" 2>/dev/null; then
        break
      fi
      sleep 1
    done
    copy_birdcage_ca
    dashboard_cacert=/work/birdcage-ca.pem
  fi

  # GET /api/auth/session is the one route that answers without a
  # credential both before the first admin exists and after (#8): the
  # rest of /api/ answers 503 until setup and 401 after it.
  local attempt
  for attempt in $(seq 1 60); do
    if helper "curl -sS --cacert $dashboard_cacert https://$BIRDCAGE:8080/api/auth/session" 2>/dev/null | grep -q '"setupRequired"'; then
      log "dashboard answered over TLS on attempt $attempt"
      return 0
    fi
    sleep 1
  done
  log "the dashboard never answered GET /api/auth/session over TLS; birdcage log follows"
  birdcage_log
  die "birdcage did not become ready"
}

# restart_birdcage replaces the birdcage container with a new one on the
# same data volume, the same flags start_birdcage always uses, plus the
# `docker run` flags it was given -- for configuration birdcage only
# reads at startup and that depends on something a later stack script
# stands up (scripts/e2e/mail-stack.sh's mail server, #80). The database
# and birdcage's own CA live in the data volume, so the canary enrolled
# by `up` carries on against the new process without re-enrolling.
#
# Everything start_birdcage reads from `up`'s own variables arrives here
# through the environment `up` exported (E2E_BACKEND and the rest), so a
# restart comes back on the same engine and in the same dashboard mode.
restart_birdcage() {
  [ -n "${E2E_BIRDCAGE:-}" ] || die "E2E_BIRDCAGE unset -- run: eval \"\$(scripts/e2e/stack.sh up)\" first"
  if [ "$E2E_BACKEND" = postgres ] && [ -z "${E2E_DATABASE_URL:-}" ]; then
    E2E_DATABASE_URL="$(postgres_url)"
  fi
  docker rm --force "$BIRDCAGE" >/dev/null || die "removing $BIRDCAGE failed"
  start_birdcage "$@"
  log "restarted $BIRDCAGE with $# extra docker run argument(s)"
}

# postgres_url is the DATABASE_URL for the Postgres `up` starts itself.
# sslrootcert names a path inside the birdcage container, not this
# host: /tls is TLS_VOL, mounted read-only into $BIRDCAGE, and
# build_postgres_tls_image already wrote the CA there.
postgres_url() {
  printf 'postgres://postgres:e2e@%s:5432/birdcage?sslmode=verify-full&sslrootcert=/tls/postgres-ca.pem' "$PG"
}

# dashboard_cacert names, inside the helper, the CA a dashboard call
# trusts: the throwaway one in cert mode, birdcage's own in own-ca mode.
dashboard_cacert() {
  case "$E2E_DASHBOARD_MODE" in
    own-ca) echo /work/birdcage-ca.pem ;;
    *) echo /tls/dashboard-ca.pem ;;
  esac
}

# ---------------------------------------------------------------------
# sign_in -- birdcage's dashboard needs a sign-in (#8, ADR-0016), so
# before any journey can read it this creates the first admin with the
# one-time setup code birdcage logged, enrols an authenticator app,
# signs in and mints the read API token every journey carries
# (scripts/e2e/first-admin.sh, which also checks the 503 before setup
# and the refused wrong code -- the only moment either can be seen).
# The token ends up in /work/dashboard-auth as a header line; journey.sh's
# DASHBOARD_AUTH points curl at it.
#
# The setup code goes from birdcage's log to the work volume through a
# pipe, never a command line or this script's output; first-admin.sh
# deletes it as it reads it.
# ---------------------------------------------------------------------
sign_in() {
  local code="" attempt
  for attempt in $(seq 1 30); do
    code="$(docker logs "$BIRDCAGE" 2>&1 | sed -n 's/.*with setup code \([A-Za-z0-9-]*\).*/\1/p' | tail -1)"
    [ -n "$code" ] && break
    sleep 1
  done
  [ -n "$code" ] || die "birdcage never logged a setup code for the first admin"
  printf '%s\n' "$code" | helper_in "umask 077; cat > /work/setup-code" \
    || die "could not hand the setup code to the helper"
  code=""
  cat "$REPO_ROOT/scripts/e2e/totp.sh" "$REPO_ROOT/scripts/e2e/first-admin.sh" \
    | helper_script "https://$BIRDCAGE:8080" "$(dashboard_cacert)" ${E2E_KEEP_LOGIN:+keep-login} >&2 \
    || { log "signing in to the dashboard failed; birdcage log follows"; birdcage_log; die "the first admin could not sign in"; }
}

# copy_birdcage_ca puts birdcage's *own* CA certificate (the one that
# signs the ingest and enrolment listeners' leaves, not the throwaway
# dashboard CA above) where journeys can hand it to curl.
copy_birdcage_ca() {
  helper "set -eu; cp /data/ca/ca.pem /work/birdcage-ca.pem; chmod 644 /work/birdcage-ca.pem" \
    || die "could not read birdcage's CA certificate from its data volume"
}

# ---------------------------------------------------------------------
# enrol_canary -- mint a deploy token the way an operator does, and
# keep the whole printed output for journey 1 to check and for
# run_printed_command below to execute.
#
# The two addresses are set first because `birdcage canary enrol`
# refuses to mint until they are (docs/enrolment.md); release_address
# must be an https URL (#331). Both are
# .invalid: nothing in this stack sends mail, and a real-looking
# address in a test fixture is an address somebody eventually mails.
# ---------------------------------------------------------------------
enrol_canary() {
  docker exec "$BIRDCAGE" /birdcage settings set admin_approval_address e2e-admin@e2e.invalid >/dev/null \
    || die "setting admin_approval_address failed"
  docker exec "$BIRDCAGE" /birdcage settings set release_address https://e2e.invalid/releases >/dev/null \
    || die "setting release_address failed"

  local output
  # MOCKINGBIRD_IMAGE and OPENCANARY_IMAGE are the product's own
  # documented overrides for the images the printed commands name, so
  # using them means neither printed command needs editing on that line
  # at all.
  output="$(docker exec --env "MOCKINGBIRD_IMAGE=$MOCKINGBIRD_IMAGE" --env "OPENCANARY_IMAGE=$OPENCANARY_IMAGE" "$BIRDCAGE" \
    /birdcage canary enrol --address 192.0.2.20 --name "$CANARY_NAME" --lane "$CANARY_LANE")" \
    || die "birdcage canary enrol failed"

  # Straight into the work volume. The output carries the deploy token,
  # so it is never echoed to a terminal or a CI log by this harness.
  printf '%s\n' "$output" | helper_in "cat > /work/enrol-output.txt; chmod 600 /work/enrol-output.txt" \
    || die "could not store the enrolment output"
}

# ---------------------------------------------------------------------
# start_holder -- the address holder (#126), unconditional since #132:
# OpenCanary is now always a separate container joining it, whether or
# not the SMB lure is also deployed, so this base stack needs one even
# though it deploys no lure. Attached to $NET directly -- the one thing
# that differs from the printed command, which has no --network at all
# because an operator's holder sits on whatever network they choose --
# the canary and OpenCanary below both join *this* container's namespace
# instead of owning one, which is how they reach $BIRDCAGE at all.
#
# No audit volume: this stack deploys no SMB lure, so there is nothing
# for the holder to hold besides the network address (matches
# printHolderRunCommand's own smbLure=false shape).
# ---------------------------------------------------------------------
start_holder() {
  # --network-alias "$CANARY": since #132 the canary (and OpenCanary)
  # join this container's namespace rather than owning one, so neither
  # gets its own Docker embedded-DNS entry -- the same finding
  # smb-lure-stack.sh's own start_holder/wait_for_lure comments already
  # made for the lure and the canary before this change. Every existing
  # journey resolves $CANARY by name (curl, nc, smbclient against it),
  # so the holder answers to that name too, on this network alone,
  # rather than every journey needing to learn a second name.
  docker run --detach --name "$HOLDER" \
    --network "$NET" \
    --network-alias "$CANARY" \
    --read-only \
    --cap-drop ALL \
    --security-opt no-new-privileges \
    --pids-limit 16 \
    --memory 32m \
    "$HOLDER_IMAGE" >/dev/null || die "starting $HOLDER failed"
}

# ---------------------------------------------------------------------
# run_printed_command -- take the agent's (Mockingbird's) `docker run`
# command birdcage printed and run it verbatim except for what this test
# environment forces. This is the point of journey 1: if what we print
# does not work, this is what finds out, so the command is edited by
# rule rather than rewritten.
#
# The edits, all of them collisions with the test environment rather
# than disagreements with the product:
#
#   1. --name mockingbird -> --name $CANARY. A fixed name cannot be
#      used by a harness that must not collide with a second run, or
#      with a canary somebody already has on this machine.
#   2. the two named volumes -> the prefixed ones, for the same reason,
#      and so `down` can delete them without touching a real canary's
#      state.
#   3. --network container:holder -> --network container:$HOLDER. Since
#      #132 this line is unconditional in the printed command (OpenCanary
#      always joins the same namespace), so this is a substitution, not
#      a deletion: start_holder above already gave this harness its own
#      holder, under its own prefixed name, and this container has to
#      join *that* one rather than a literal `holder` nothing on this
#      daemon has.
#
# Everything else -- -d, --restart, --cap-add NET_RAW, both -e flags on
# the log/state volumes' line, the three -e flags carrying the URL/pin/
# token, the image -- runs exactly as printed. Note what is *not* added:
# --security-opt no-new-privileges, which the printed command
# deliberately omits, because it would make the kernel ignore the
# agent's file capability and turn port-scan detection off
# (docs/enrolment.md, and the trap comment in test:image:mockingbird).
# Note also what is *not* present any more since #132: no --sysctl and
# no --init on this container's own line -- both moved to OpenCanary's
# command below, which run_opencanary_command runs unedited on that
# front.
# ---------------------------------------------------------------------
# The two remaining edits below are deletions: this stack deploys no SMB
# lure, so its canary must not carry the lure's audit mount or
# MOCKINGBIRD_SMB_AUDIT_PATH. Left in, `-v smb-audit:` has Docker create
# a volume of that literal name -- unprefixed, shared by every stack on
# the host, and removed by nobody's `down`. Found by finding one sitting
# there after a run, which is also why this harness names everything
# else from E2E_PREFIX.
#
# The sed range's start pattern names the canary's own line
# (`--name mockingbird`) rather than matching any `docker run`, and takes
# only that one block before quitting. Since #126 the enrolment output
# carries multiple blocks -- the address holder's, then the canary's,
# then (since #132) OpenCanary's, then optionally the SMB lure's -- and
# matching the first `docker run` line unconditionally would now capture
# the holder's block instead. A range that did not quit even then would
# print more than one block and eval a concatenation of them. Found by
# running this, not by reading it: the first stack.sh run after the lure
# landed failed with docker's own usage message and nothing pointing at
# why.
run_printed_command() {
  local command
  command="$(helper "
sed -n '/^docker run -d --name mockingbird /,/[^\\\\]\$/{p;/[^\\\\]\$/q;}' /work/enrol-output.txt \
  | sed -e 's|--name mockingbird |--name $CANARY |' \
        -e 's|-v mockingbird-state:|-v $STATE_VOL:|' \
        -e 's|-v mockingbird-log:|-v $LOG_VOL:|' \
        -e 's|--network container:holder|--network container:$HOLDER|' \
        -e '/-v smb-audit:/d' \
        -e '/MOCKINGBIRD_SMB_AUDIT_PATH/d'
")" || die "could not read the printed docker run command"

  case "$command" in
    docker\ run\ *"$CANARY"*"$MOCKINGBIRD_IMAGE"*) ;;
    *) die "the printed docker run command did not look the way this harness expects; got: $(printf '%s' "$command" | sed 's/MOCKINGBIRD_DEPLOY_TOKEN=[^ ]*/MOCKINGBIRD_DEPLOY_TOKEN=<redacted>/')" ;;
  esac

  log "running the printed command: $(printf '%s' "$command" | tr -d '\\' | tr -s ' \n' ' ' | sed 's/MOCKINGBIRD_DEPLOY_TOKEN=[^ ]*/MOCKINGBIRD_DEPLOY_TOKEN=<redacted>/')"
  eval "$command" >/dev/null || die "the printed docker run command failed to start the canary"
}

# ---------------------------------------------------------------------
# run_opencanary_command -- OpenCanary's own printed `docker run`
# command (#132), run the same way run_printed_command runs the agent's:
# verbatim except for the name, the shared log volume's prefixed name,
# and joining this harness's own holder rather than the literal name
# `holder`. Everything else -- --init, the sysctl, every hardening flag
# -- runs exactly as printed, which is the point: if OpenCanary does not
# actually start under these flags, this is what finds out.
#
# Run after run_printed_command, so the agent's receiver is already
# listening before OpenCanary makes its first webhook attempt
# (build/opencanary/README.md has the reproduction of what happens the
# other way round) -- though --restart unless-stopped, carried through
# unedited, means a start the wrong way round self-heals rather than
# wedging the journey.
# ---------------------------------------------------------------------
run_opencanary_command() {
  local command
  # #141: the conf enrol delivers is written first, as an operator's paste
  # would, and the printed mount of it is run (from the work volume).
  delivered_conf_extract enrol-output.txt "opencanary-$OPENCANARY.conf"
  command="$(helper "
sed -n '/^docker run -d --name opencanary /,/[^\\\\]\$/{p;/[^\\\\]\$/q;}' /work/enrol-output.txt \
  | sed -e 's|--name opencanary |--name $OPENCANARY |' \
        -e 's|--network container:holder|--network container:$HOLDER|' \
        -e 's|-v mockingbird-log:|-v $LOG_VOL:|' \
        -e '$(delivered_conf_mount_sed "$WORK_VOL" "opencanary-$OPENCANARY.conf")'
")" || die "could not read OpenCanary's printed docker run command"
  delivered_conf_check "$command"

  case "$command" in
    docker\ run\ *"$OPENCANARY"*"$OPENCANARY_IMAGE"*) ;;
    *) die "OpenCanary's printed docker run command did not look the way this harness expects; got: $command" ;;
  esac

  log "running OpenCanary's printed command: $(printf '%s' "$command" | tr -d '\\' | tr -s ' \n' ' ')"
  eval "$command" >/dev/null || die "OpenCanary's printed docker run command failed to start"
}

# wait_for_enrolment blocks until the session reaches "provisioned" --
# the canary has spent its enrolment secret and holds a bearer token and
# a client certificate. Journeys assert the consequences of that; the
# harness only has to make sure it happened before it hands over.
wait_for_enrolment() {
  local attempt status
  for attempt in $(seq 1 60); do
    status="$(docker exec "$BIRDCAGE" /birdcage canary enrol --status 2>/dev/null || true)"
    case "$status" in
      *state=provisioned*)
        log "the canary enrolled on attempt $attempt"
        CANARY_ID="$(printf '%s\n' "$status" | sed -n 's/.*[[:space:]]canary=\([^[:space:]]*\).*/\1/p' | tail -1)"
        [ -n "$CANARY_ID" ] || die "the session is provisioned but --status printed no canary id"
        return 0
        ;;
    esac
    sleep 1
  done
  log "the canary never contacted birdcage; its log follows"
  docker logs "$CANARY" >&2 || true
  log "opencanary log follows"
  docker logs "$OPENCANARY" >&2 || true
  log "birdcage log follows"
  birdcage_log
  die "enrolment never completed"
}

up() {
  command -v docker >/dev/null 2>&1 || die "docker is not on PATH"
  down >/dev/null 2>&1 || true

  build_image "$BIRDCAGE_IMAGE" build/birdcage/Dockerfile "${E2E_BIRDCAGE_IMAGE:+E2E_BIRDCAGE_IMAGE}"
  build_image "$MOCKINGBIRD_IMAGE" build/mockingbird/Dockerfile "${E2E_MOCKINGBIRD_IMAGE:+E2E_MOCKINGBIRD_IMAGE}"
  build_image "$OPENCANARY_IMAGE" build/opencanary/Dockerfile "${E2E_OPENCANARY_IMAGE:+E2E_OPENCANARY_IMAGE}"
  build_image "$HOLDER_IMAGE" build/holder/Dockerfile "${E2E_HOLDER_IMAGE:+E2E_HOLDER_IMAGE}"
  build_helper_image

  docker network create ${E2E_NET_INTERNAL:+--internal} "$NET" >/dev/null || die "creating network $NET failed"
  local vol
  for vol in "$DATA_VOL" "$TLS_VOL" "$WORK_VOL" "$STATE_VOL" "$LOG_VOL" "$KEY_VOL"; do
    docker volume create "$vol" >/dev/null || die "creating volume $vol failed"
  done

  generate_tls
  generate_auth_key
  if [ "$E2E_BACKEND" = postgres ] && [ -z "${E2E_DATABASE_URL:-}" ]; then
    build_postgres_tls_image
    start_postgres
    E2E_DATABASE_URL="$(postgres_url)"
  fi
  start_birdcage
  copy_birdcage_ca
  sign_in
  start_holder
  enrol_canary
  run_printed_command
  run_opencanary_command
  wait_for_enrolment

  # The environment every journey consumes. Nothing secret is printed:
  # the deploy token, the canary's bearer token and the dashboard API
  # token stay in volumes, and a journey that needs one asks for it
  # (`stack.sh deploy-token`, reads /state inside `stack.sh helper`, or
  # hands curl journey.sh's DASHBOARD_AUTH).
  cat <<EOF
export E2E_PREFIX=$E2E_PREFIX
export E2E_STACK=$REPO_ROOT/scripts/e2e/stack.sh
export E2E_NET=$NET
export E2E_BIRDCAGE=$BIRDCAGE
export E2E_CANARY=$CANARY
export E2E_HOLDER=$HOLDER
export E2E_OPENCANARY=$OPENCANARY
export E2E_OPENCANARY_IMAGE_REF=$OPENCANARY_IMAGE
export E2E_BACKEND=$E2E_BACKEND
export E2E_DASHBOARD_MODE=$E2E_DASHBOARD_MODE
export E2E_CLIENT_CERT_TTL=$E2E_CLIENT_CERT_TTL
export E2E_CANARY_ID=$CANARY_ID
export E2E_CANARY_NAME=$CANARY_NAME
export E2E_CANARY_LANE=$CANARY_LANE
export BIRDCAGE_URL=https://$BIRDCAGE:8080
export BIRDCAGE_INGEST_URL=https://$BIRDCAGE:8443
export BIRDCAGE_ENROL_URL=https://$BIRDCAGE:8444
EOF
}

# Runs one cleanup command. An object that was never there (or already
# gone) is not a failure -- down() must stay safe to run against a
# stack that only partly came up -- but any other error is logged and
# recorded, rather than the blanket `|| true` that used to hide a stuck
# object on a shared runner from every log and exit code.
cleanup_step() { # cleanup_step <label> <cmd...>
  local label="$1" out
  shift
  out="$("$@" 2>&1)" && return 0
  # Docker's "already gone" wording varies by subcommand ("No such
  # container", "no such volume", and "network X not found"), so match
  # each form case-insensitively rather than risk one of them logging
  # every ordinary down() as a failure.
  case "${out,,}" in
    *"no such"*|*"not found"*) return 0 ;;
    *) log "cleanup failed: $label: $out"; CLEANUP_FAILED=1 ;;
  esac
}

down() {
  CLEANUP_FAILED=0
  cleanup_step "canary container" docker rm --force "$CANARY"
  cleanup_step "opencanary container" docker rm --force "$OPENCANARY"
  cleanup_step "holder container" docker rm --force "$HOLDER"
  cleanup_step "birdcage container" docker rm --force "$BIRDCAGE"
  cleanup_step "postgres container" docker rm --force "$PG"
  local vol
  for vol in "$DATA_VOL" "$TLS_VOL" "$WORK_VOL" "$STATE_VOL" "$LOG_VOL" "$KEY_VOL"; do
    cleanup_step "volume $vol" docker volume rm --force "$vol"
  done
  cleanup_step "network $NET" docker network rm "$NET"
  cleanup_step "helper image $HELPER_IMAGE" docker image rm --force "$HELPER_IMAGE"
  # Only ever an image tag this harness named itself -- see
  # BIRDCAGE_IMAGE's comment above.
  local image
  for image in "$BIRDCAGE_IMAGE" "$MOCKINGBIRD_IMAGE" "$OPENCANARY_IMAGE" "$HOLDER_IMAGE"; do
    case "$image" in
      "$E2E_PREFIX"*) cleanup_step "image $image" docker image rm --force "$image" ;;
    esac
  done
  # PG_IMAGE is never overridable (see its definition above), so it is
  # always safe to remove -- always this harness's own build, rebuilt
  # fresh on every `up`.
  cleanup_step "postgres image $PG_IMAGE" docker image rm --force "$PG_IMAGE"
  return "$CLEANUP_FAILED"
}

case "${1:-}" in
  up) up ;;
  down) down ;;
  logs) shift; docker logs "${1:-$BIRDCAGE}" 2>&1 ;;
  helper) shift; helper "$@" ;;
  birdcage) shift; docker exec "$BIRDCAGE" /birdcage "$@" ;;
  restart-birdcage) shift; restart_birdcage "$@" ;;
  # query runs one read-only SQL statement against whichever engine is
  # underneath and prints the rows, so a journey asserting on something
  # with no API -- the audit log, today -- reads the same on both.
  # Without this a journey silently only ever proves itself on SQLite,
  # which is how "we support Postgres" turns out to mean "we compile
  # against it".
  query)
    shift
    [ $# -eq 1 ] || die "usage: $0 query <sql>"
    if [ "$E2E_BACKEND" = postgres ] || [ -n "${E2E_DATABASE_URL:-}" ]; then
      docker exec "$PG" psql -U postgres -d birdcage -At -c "$1" \
        || die "the query failed against postgres"
    else
      # Copied first: the database is open in the birdcage container
      # and sqlite3 would otherwise take a lock on a live file.
      helper "set -eu; cp /data/birdcage.db /tmp/db; sqlite3 /tmp/db \"$1\"" \
        || die "the query failed against sqlite"
    fi ;;
  # write-work reads stdin into the work volume, so a journey can park
  # something a container needs to read without it ever reaching the
  # host filesystem (under a remote docker socket there is no shared
  # one) or a CI log. A second enrolment's printed output -- which
  # carries a live deploy token -- is why this exists.
  write-work)
    shift
    [ $# -eq 1 ] || die "usage: $0 write-work <name>"
    case "$1" in */*|"") die "write-work takes a bare file name, not a path" ;; esac
    helper_in "cat > /work/$1; chmod 600 /work/$1" ;;
  *)
    echo "usage: $0 {up|down|logs [container]|helper <sh command>|birdcage <args>|restart-birdcage [docker run flags]|query <sql>|write-work <name>}" >&2
    exit 2 ;;
esac

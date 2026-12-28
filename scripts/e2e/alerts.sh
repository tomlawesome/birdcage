#!/usr/bin/env bash
# alerts.sh -- the live journey for phone alerts (#60): the real
# `birdcage alerts test` and the real deploy-token-reuse alert against a
# real ntfy server and a real Apprise API server, both inside the job's
# closed network, and each server asked what it holds afterwards.
#
# Needs the base stack, on a network with no way out, and
# alerts-stack.sh up (E2E_KEEP_LOGIN keeps the throwaway admin's login in
# the work volume, which step 3 uses to ask birdcage for its own account
# of the channels):
#
#   E2E_NET_INTERNAL=1 E2E_KEEP_LOGIN=1 eval "$(scripts/e2e/stack.sh up)"
#   eval "$(scripts/e2e/alerts-stack.sh up)"
#   scripts/e2e/alerts.sh
#
# What it proves, in order: the test command reaches both servers; a
# replayed deploy token is refused with the same 401 as before and raises
# the alert on both (priority 5, the fixed title, the link); with ntfy
# stopped the next replay still answers in under 2 seconds, birdcage
# reports the channel as failing, and the dashboard stays up; then the
# try-out table of docs/live-checks: every case from the page's section
# 7 answered by the real servers, each with the server's own status (the
# same request sent by hand), the status and reason code birdcage gave,
# and whether they agree. The `ROW` lines are that table.
#
# Nothing is asserted away: a case's expected server status and expected
# birdcage reason are written on its line, and either differing fails the
# journey at that case. Cases where a server answers differently from the
# page (ai/agent-infra#239) say so on their line: birdcage follows what
# the server did.
set -eu

. "$(dirname "$0")/journey.sh"

[ -n "${ALERTS_STACK:-}" ] && [ -n "${ALERTS_NTFY:-}" ] || {
  echo "alerts: ALERTS_STACK/ALERTS_NTFY unset -- run: eval \"\$(scripts/e2e/alerts-stack.sh up)\" first" >&2
  exit 2
}

TITLE_REUSE='Birdcage: a deploy token was used twice'
APPRISE_URL="http://$ALERTS_APPRISE:8000"
NTFY_URL="https://$ALERTS_NTFY"
LAST_TEST=0
# Everything every `birdcage alerts test` call printed, searched for secrets at the end.
ALL_OUT=
collect() { ALL_OUT="$ALL_OUT$1"$'\n'; }

# Every call into the stack's helper container is bounded: a hung docker run
# must fail the journey, not stall it.
alerts_stack() { timeout 60 "$ALERTS_STACK" "$@"; }
stack_tools() { alerts_stack tools "$@"; }

# --- the admin session ------------------------------------------------
# GET /api/settings/phone-alerts is admin-session only (a read token gets
# 404), so this signs in the way a person does with the login
# E2E_KEEP_LOGIN left in the work volume, and keeps the session as a
# Cookie header file next to it. The script runs inside the helper
# container, which has no other way to see this checkout.
login_admin() {
  { cat "$(dirname "$0")/totp.sh"; cat <<'LOGIN'
set -eu
URL="$1"; CACERT="$2"
[ -s /work/ui-login ] || { echo "alerts: no kept login in /work/ui-login -- run stack.sh up with E2E_KEEP_LOGIN=1" >&2; exit 1; }
USERNAME="$(sed -n 1p /work/ui-login)"; PW="$(sed -n 2p /work/ui-login)"; SECRET="$(sed -n 3p /work/ui-login)"
: > /tmp/cookies
send() { # send <path> <jq filter body on stdin>
  [ -s /tmp/cookies ] && tr '\n' ';' < /tmp/cookies | sed 's/;$//; s/;/; /g; s/^/Cookie: /' > /tmp/cookie.h || : > /tmp/cookie.h
  curl -sS -o /tmp/body -D /tmp/headers -w '%{http_code}' --cacert "$CACERT" -H @/tmp/cookie.h \
    -H 'X-Requested-With: birdcage' -H 'Content-Type: application/json' --data-binary @- "$URL$1"
  tr -d '\r' < /tmp/headers | sed -n 's/^[Ss]et-[Cc]ookie: \([^;]*\).*/\1/p' | while IFS= read -r c; do
    name="${c%%=*}"; grep -v "^$name=" /tmp/cookies > /tmp/cookies.new || true
    case "$c" in *=) ;; *) printf '%s\n' "$c" >> /tmp/cookies.new ;; esac
    mv /tmp/cookies.new /tmp/cookies
  done
}
[ "$(USERNAME="$USERNAME" PW="$PW" jq -nc '{username: env.USERNAME, password: env.PW}' | send /api/auth/login)" = 200 ] || { echo "alerts: login refused" >&2; exit 1; }
for step in 0 1 -1; do
  code="$(totp_code "$SECRET" "$(($(date +%s) / 30 + step))")"
  if [ "$(CODE="$code" jq -nc '{code: env.CODE}' | send /api/auth/login/factor)" = 200 ]; then
    tr '\n' ';' < /tmp/cookies | sed 's/;$//; s/;/; /g; s/^/Cookie: /' > /work/alerts-cookie.h
    chmod 600 /work/alerts-cookie.h
    exit 0
  fi
done
echo "alerts: the authenticator code was refused" >&2
exit 1
LOGIN
  } | "$E2E_STACK" write-work alerts-login.sh
  # This is a browser the account has never used, so birdcage would hold the
  # sign-in (#189). The command for that is run first, as an operator would.
  docker exec "$E2E_BIRDCAGE" /birdcage auth forget-browsers "$(helper "sed -n 1p /work/ui-login")" >/dev/null \
    || fail "birdcage auth forget-browsers failed"
  helper "sh /work/alerts-login.sh $BIRDCAGE_URL $(admin_cacert)" || fail "could not sign in as the throwaway admin"
}

admin_cacert() {
  case "${E2E_DASHBOARD_MODE:-cert}" in own-ca) echo /work/birdcage-ca.pem ;; *) echo /tls/dashboard-ca.pem ;; esac
}

# channel_state <ntfy|apprise> <field> prints one field of what birdcage
# says about a channel, from GET /api/settings/phone-alerts.
channel_state() {
  helper "curl -sS --max-time 10 --cacert $(admin_cacert) -H @/work/alerts-cookie.h $BIRDCAGE_URL/api/settings/phone-alerts" \
    | jq -r --arg c "$1" --arg f "$2" '.[$c][$f] // "null"'
}

# --- the real servers' own account ---------------------------------------
ntfy_titles() { alerts_stack ntfy-messages | jq -r '.title // empty'; }
received_titles() { alerts_stack received | jq -r 'select(. != null) | .title // empty'; }
count_of() { grep -cFx -- "$1" || true; }

reuse_on_ntfy() { [ "$(ntfy_titles | count_of "$TITLE_REUSE")" = 1 ]; }
reuse_on_apprise() { [ "$(received_titles | count_of "$TITLE_REUSE")" = 1 ]; }
ntfy_failing() {
  # The reason of the last failure stays after a later success; only
  # failing_since says the latest send failed.
  [ "$(channel_state ntfy failing_since)" != null ] || return 1
  case "$(channel_state ntfy reason)" in cannot-connect|name-not-found) return 0 ;; *) return 1 ;; esac
}

audit_count() { "$E2E_STACK" query "select count(*) from audit_log where action = '$1'"; }

# replay_token <file> burns nothing new: it presents the deploy token in
# the file to /enrol/hello and prints "http=<status> time=<seconds>".
replay_token() {
  helper "
set -eu
token=\$(sed -n 's/^.*MOCKINGBIRD_DEPLOY_TOKEN=\\([0-9a-f]*\\).*\$/\\1/p' /work/$1)
test -n \"\$token\" || { echo 'no deploy token in $1'; exit 1; }
curl -sS -o /dev/null -w 'http=%{http_code} time=%{time_total}' --cacert /work/birdcage-ca.pem \
  -X POST '$BIRDCAGE_ENROL_URL/enrol/hello' -d \"{\\\"token\\\":\\\"\$token\\\"}\"
"
}

# =====================================================================
step "birdcage alerts test reaches both servers, and the same command straight after sends nothing"
tests_before="$(audit_count phone_alerts.test)"
# The second call must come straight after the first, before any other
# container starts, so it lands well inside the 10 seconds; the evidence is
# read afterwards.
out="$(docker exec "$E2E_BIRDCAGE" /birdcage alerts test 2>&1)" || { collect "$out"; fail "birdcage alerts test failed: $out"; }
LAST_TEST="$(date +%s)"
set +e
out2="$(docker exec "$E2E_BIRDCAGE" /birdcage alerts test 2>&1)"
status=$?
set -e
collect "$out"
collect "$out2"
case "$out" in *"ntfy: Accepted by the server"*"apprise: Accepted by the server"*) ok "$(printf '%s' "$out" | tail -n 2 | tr '\n' ' ')" ;; *) fail "unexpected output: $out" ;; esac
case "$out" in *"warning: BIRDCAGE_ALERTS_ALLOW_HTTP is true"*) ok "the http warning was printed" ;; *) fail "no http warning in: $out" ;; esac
[ "$status" -ne 0 ] || fail "a second test straight after the first exited 0: $out2"
case "$out2" in *"wait a few seconds"*) ok "refused: $(printf '%s' "$out2" | tail -n 1)" ;; *) fail "the refusal did not say to wait: $out2" ;; esac
[ "$(ntfy_titles | count_of 'Birdcage: test alert')" = 1 ] || fail "ntfy does not hold exactly one test alert (the refused one must send nothing)" "$ALERTS_NTFY"
[ "$(received_titles | count_of 'Birdcage: test alert')" = 1 ] || fail "the listener did not get exactly one test alert" "$ALERTS_LISTENER" "$ALERTS_APPRISE"
alerts_stack ntfy-messages | jq -e --arg t 'Birdcage: test alert' 'select(.title == $t and .priority == 3 and .tags == ["white_check_mark"] and .topic == "'"$ALERTS_TOPIC"'")' >/dev/null \
  || fail "ntfy does not hold the test alert (priority 3, white_check_mark)" "$ALERTS_NTFY"
alerts_stack received | jq -e 'select(.title == "Birdcage: test alert" and .type == "info")' >/dev/null \
  || fail "the Apprise listener did not get the test alert" "$ALERTS_LISTENER" "$ALERTS_APPRISE"
[ "$(audit_count phone_alerts.test)" = $((tests_before + 1)) ] || fail "audit_log does not hold exactly one more phone_alerts.test (a refused test writes none)"
ok "exactly one message on ntfy (read with the phone user's token) and one on the listener; the refused call wrote no audit row"

step "signing in as the admin to read birdcage's own account"
login_admin
[ "$(channel_state ntfy configured)" = true ] && [ "$(channel_state apprise configured)" = true ] \
  || fail "GET /api/settings/phone-alerts does not show both channels configured"
[ "$(channel_state ntfy failing_since)" = null ] || fail "ntfy shows failing_since after an accepted test"
ok "both channels configured, last_success_at ntfy=$(channel_state ntfy last_success_at)"

# =====================================================================
step "a replayed deploy token is refused and raises the alert on both channels"
before="$(audit_count enrolment.deploy_token_reuse)"
res="$(replay_token enrol-output.txt)" || fail "the replay could not be sent: $res"
case "$res" in http=401*) ok "401: $res" ;; *) fail "the replayed token was not refused with 401: $res" ;; esac
poll 30 reuse_on_ntfy \
  || fail "ntfy never held the reuse alert" "$E2E_BIRDCAGE" "$ALERTS_NTFY"
alerts_stack ntfy-messages | jq -e --arg t "$TITLE_REUSE" \
  'select(.title == $t and .priority == 5 and .tags == ["rotating_light"] and .click == "'"$BIRDCAGE_URL"'/" and (.message | test("deploy token was presented a second time")))' >/dev/null \
  || fail "the ntfy alert is not priority 5, rotating_light, with the dashboard link and the fixed text" "$ALERTS_NTFY"
poll 30 reuse_on_apprise \
  || fail "the Apprise listener never got the reuse alert" "$E2E_BIRDCAGE" "$ALERTS_APPRISE" "$ALERTS_LISTENER"
alerts_stack received | jq -e --arg t "$TITLE_REUSE" 'select(.title == $t and .type == "failure")' >/dev/null \
  || fail "the Apprise alert is not type failure"
[ "$(audit_count enrolment.deploy_token_reuse)" = $((before + 1)) ] || fail "audit_log does not hold the reuse row"
alert_all="$(alerts_stack ntfy-messages | jq -r --arg t "$TITLE_REUSE" 'select(.title == $t) | .title, .message')
$(alerts_stack received | jq -r --arg t "$TITLE_REUSE" 'select(.title == $t) | .title, .message')"
[ "$(printf '%s' "$alert_all" | grep -c .)" -ge 4 ] || fail "could not read the reuse alert back from both servers: $alert_all"
if printf '%s' "$alert_all" | grep -Eq '[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}'; then fail "the alert text holds an IPv4 address: $alert_all"; fi
case "$alert_all" in *"$E2E_CANARY_NAME"*) fail "the alert text names a canary: $alert_all" ;; esac
ok "alert on ntfy (priority 5, rotating_light, link $BIRDCAGE_URL/) and on Apprise (failure), audit row written"

# =====================================================================
step "with ntfy stopped, the refusal is as quick and birdcage reports the channel failing"
"$E2E_STACK" birdcage canary enrol --address 192.0.2.21 --name "$E2E_CANARY_NAME-alerts" --lane "$E2E_CANARY_LANE" \
  | "$E2E_STACK" write-work alerts-enrol.txt || fail "minting a second enrolment session failed"
res="$(replay_token alerts-enrol.txt)" || fail "burning the second token failed: $res"
case "$res" in http=200*) ok "first presentation accepted: $res" ;; *) fail "the second session's first presentation was not accepted: $res" ;; esac
docker stop "$ALERTS_NTFY" >/dev/null || fail "stopping ntfy failed"
res="$(replay_token alerts-enrol.txt)" || fail "the replay could not be sent: $res"
case "$res" in http=401*) ;; *) fail "the replay with ntfy down was not refused with 401: $res" ;; esac
secs="${res##*time=}"
awk -v t="$secs" 'BEGIN { exit !(t < 2) }' || fail "the refusal took $secs seconds with ntfy down, want under 2"
ok "401 in ${secs}s with ntfy down"
poll 120 ntfy_failing \
  || fail "birdcage never showed ntfy failing with cannot-connect or name-not-found (reason: $(channel_state ntfy reason))" "$E2E_BIRDCAGE"
[ "$(channel_state apprise failing_since)" = null ] || fail "Apprise shows a failure after ntfy alone stopped"
ntfy_reason="$(channel_state ntfy reason)"
code="$(helper "curl -sS -o /dev/null -w '%{http_code}' --max-time 10 --cacert $(admin_cacert) $BIRDCAGE_URL/api/auth/session")" || fail "the dashboard did not answer"
[ "$code" = 200 ] || fail "the dashboard answered $code while ntfy was down"
[ "$(docker inspect --format '{{.State.Running}}' "$E2E_BIRDCAGE")" = true ] || fail "birdcage stopped"
ok "ntfy channel failing: $ntfy_reason since $(channel_state ntfy failing_since); dashboard answers 200, birdcage running"
docker start "$ALERTS_NTFY" >/dev/null || fail "starting ntfy again failed"
stack_tools "for i in \$(seq 1 40); do curl -sS --max-time 3 --cacert /tls/ca.pem https://$ALERTS_NTFY/v1/health | grep -q '\"healthy\": *true' && exit 0; sleep 1; done; exit 1" \
  || fail "ntfy did not come back" "$ALERTS_NTFY"

# =====================================================================
step "a good command-line test clears the failure on the same route, with no restart"
[ "$(channel_state ntfy failing_since)" != null ] || fail "ntfy no longer shows failing_since before the command ran"
started_at="$(docker inspect --format '{{.State.StartedAt}}' "$E2E_BIRDCAGE")"
wait=$((LAST_TEST + 11 - $(date +%s)))
[ "$wait" -le 0 ] || sleep "$wait"
out="$(docker exec "$E2E_BIRDCAGE" /birdcage alerts test 2>&1)" || { collect "$out"; fail "birdcage alerts test failed with ntfy back: $out"; }
collect "$out"
LAST_TEST="$(date +%s)"
[ "$(channel_state ntfy failing_since)" = null ] \
  || fail "GET /api/settings/phone-alerts still shows ntfy failing_since=$(channel_state ntfy failing_since) after a good command-line test" "$E2E_BIRDCAGE"
[ "$(docker inspect --format '{{.State.StartedAt}}' "$E2E_BIRDCAGE")" = "$started_at" ] || fail "birdcage was restarted"
ok "failing_since is empty on the route after the command-line test; birdcage not restarted"

# =====================================================================
# The try-out table. One `alerts test` makes one request per channel at
# the same time, so each call below tries one ntfy case and one Apprise
# case together. Inside 10 seconds of the last test the command refuses,
# so every call waits for that first.
#
# case_run <label> <docker exec --env flags...> runs the command and
# leaves its exit status in CASE_STATUS, its output in CASE_OUT.
CASE_STATUS=0
CASE_OUT=
BEFORE_ntfy=
BEFORE_apprise=
case_run() {
  local wait=$((LAST_TEST + 11 - $(date +%s)))
  [ "$wait" -le 0 ] || sleep "$wait"
  BEFORE_ntfy="$(db_row ntfy)"
  BEFORE_apprise="$(db_row apprise)"
  set +e
  # shellcheck disable=SC2294  # the flags are words
  CASE_OUT="$(docker exec "$@" "$E2E_BIRDCAGE" /birdcage alerts test 2>&1)"
  CASE_STATUS=$?
  set -e
  LAST_TEST="$(date +%s)"
  collect "$CASE_OUT"
}

# ntfy_direct <token-file> <topic> <url> prints the status the server
# gives to the very request birdcage makes (docs: section 2 of the page).
ntfy_direct() {
  stack_tools "
printf 'header = \"Authorization: Bearer %s\"\n' \"\$(cat /client/$1)\" \
  | curl -sS -K - --max-time 10 --cacert /tls/ca.pem -o /dev/null -w '%{http_code}' \
    -H 'Content-Type: application/json' \
    -d '{\"topic\":\"$2\",\"title\":\"e2e direct\",\"message\":\"e2e direct\",\"priority\":3}' $3/ 2>/dev/null || true"
}

# apprise_direct <user> <password-file-or-admin> <key> <tag-or-empty>
apprise_direct() {
  local cred body
  if [ "$2" = admin ]; then
    cred="cat /ops/apprise-admin.curl"
  else
    cred="printf 'user = \"%s:%s\"\\n' '$1' \"\$(cat /client/$2)\""
  fi
  if [ -n "$4" ]; then body="{\"title\":\"e2e direct\",\"body\":\"e2e direct\",\"tag\":\"$4\"}"; else body='{"title":"e2e direct","body":"e2e direct"}'; fi
  stack_tools "
$cred | curl -sS -K - --max-time 10 -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' -d '$body' $APPRISE_URL/notify/$3 2>/dev/null || true"
}

ROWS=0
# row <server> <case> <the page says> <server status> <exit> <reason> <status> <line>
# prints one table row and fails if birdcage and the server disagree in a
# way the case did not expect (checked by the caller before this).
row() {
  ROWS=$((ROWS + 1))
  echo "ROW | $1 | $2 | $3 | $4 | $5 | $6 | $7"
}

# db_row <channel> prints what birdcage says about a channel after the
# command ran, from GET /api/settings/phone-alerts (the server re-reads the
# stored state on every GET, so the command's write shows without a restart):
# last success, last failure, its reason code and status. Everything the
# table needs is on the route, so no stored row is read.
db_row() {
  helper "curl -sS --max-time 10 --cacert $(admin_cacert) -H @/work/alerts-cookie.h $BIRDCAGE_URL/api/settings/phone-alerts" \
    | jq -r --arg c "$1" '.[$c] | [(.last_success_at // ""), (.last_failure_at // ""), (.reason // ""), (.status // "" | tostring)] | join("|")'
}

# check_channel <server> <case> <page says> <channel> <server status> <expected server status> <expected reason> <expected status>
# Works out from the route's state whether the command's last test on the
# channel was accepted or failed (whichever time moved), compares it with
# the server's own answer to the same request sent by hand, and prints one
# table row.
check_channel() {
  local server="$1" case_name="$2" page="$3" chan="$4" srv="$5" want_srv="$6" want_reason="$7" want_status="$8"
  local before after s0 f0 s1 f1 reason status line
  if [ "$chan" = ntfy ]; then before="$BEFORE_ntfy"; else before="$BEFORE_apprise"; fi
  after="$(db_row "$chan")"
  IFS='|' read -r s0 f0 _ _ <<EOF1
$before
EOF1
  IFS='|' read -r s1 f1 reason status <<EOF2
$after
EOF2
  if [ "$f1" != "$f0" ]; then
    [ -n "$status" ] || status=none
  elif [ "$s1" != "$s0" ]; then
    reason=accepted status=-
  else
    fail "$server / $case_name: the command stored no result for the channel (row: $after)"
  fi
  [ "$srv" = "$want_srv" ] || fail "$server / $case_name: the server answered $srv by hand, expected $want_srv" "$ALERTS_NTFY" "$ALERTS_APPRISE"
  [ "$reason" = "$want_reason" ] || fail "$server / $case_name: birdcage stored reason $reason, expected $want_reason"
  [ "$status" = "$want_status" ] || fail "$server / $case_name: birdcage stored status $status, expected $want_status"
  if [ "$chan" = ntfy ]; then line="$(printf '%s\n' "$CASE_OUT" | sed -n 's/^ntfy: //p')"; else line="$(printf '%s\n' "$CASE_OUT" | sed -n 's/^apprise: //p')"; fi
  row "$server" "$case_name" "$page" "server $srv" "birdcage: $reason (status $status)" "exit $CASE_STATUS" "\"$line\""
}

# The ntfy cases are tried with Apprise good, and the Apprise cases with
# ntfy good, so each call's exit status and lines are about one fault.
step "try-out 1 of 9: good token, good key and tag"
case_run
[ "$CASE_STATUS" = 0 ] || fail "the good case exited $CASE_STATUS: $CASE_OUT"
check_channel ntfy "good token" "200" ntfy "$(ntfy_direct ntfy-token "$ALERTS_TOPIC" "$NTFY_URL")" 200 accepted -
check_channel Apprise "good key and tag (locked login)" "200" apprise "$(apprise_direct "$ALERTS_APPRISE_LOGIN" apprise-password "$ALERTS_APPRISE_KEY" "$ALERTS_APPRISE_TAG")" 200 accepted -

step "try-out 2 of 9: a token that does not exist | an unknown key"
case_run --env BIRDCAGE_ALERTS_NTFY_TOKEN_FILE=/alerts/ntfy-token-unknown --env BIRDCAGE_ALERTS_APPRISE_KEY=nosuchkey
[ "$CASE_STATUS" = 1 ] || fail "exit $CASE_STATUS, want 1: $CASE_OUT"
check_channel ntfy "a token that does not exist" "401 (from its source, not its docs)" ntfy "$(ntfy_direct ntfy-token-unknown "$ALERTS_TOPIC" "$NTFY_URL")" 401 token-refused 401
check_channel Apprise "unknown key (locked login)" "not stated" apprise "$(apprise_direct "$ALERTS_APPRISE_LOGIN" apprise-password nosuchkey "$ALERTS_APPRISE_TAG")" 401 token-refused 401

step "try-out 3 of 9: the reader's token | a wrong password"
case_run --env BIRDCAGE_ALERTS_NTFY_TOKEN_FILE=/alerts/ntfy-reader-token --env BIRDCAGE_ALERTS_APPRISE_PASSWORD_FILE=/alerts/apprise-wrong-password
[ "$CASE_STATUS" = 1 ] || fail "exit $CASE_STATUS, want 1: $CASE_OUT"
check_channel ntfy "the reader's token (may not write)" "403 (from its source, not its docs)" ntfy "$(ntfy_direct ntfy-reader-token "$ALERTS_TOPIC" "$NTFY_URL")" 403 token-refused 403
check_channel Apprise "wrong password (locked login)" "not stated" apprise "$(apprise_direct "$ALERTS_APPRISE_LOGIN" apprise-wrong-password "$ALERTS_APPRISE_KEY" "$ALERTS_APPRISE_TAG")" 401 token-refused 401

step "try-out 4 of 9: a topic the sender has no access to | a tag no service has"
case_run --env BIRDCAGE_ALERTS_NTFY_TOPIC=birdcage-other --env BIRDCAGE_ALERTS_APPRISE_TAG=nosuchtag
[ "$CASE_STATUS" = 1 ] || fail "exit $CASE_STATUS, want 1: $CASE_OUT"
check_channel ntfy "a topic the sender has no access to" "403 (from its source, not its docs)" ntfy "$(ntfy_direct ntfy-token birdcage-other "$NTFY_URL")" 403 token-refused 403
check_channel Apprise "a tag no service has (locked login)" "424" apprise "$(apprise_direct "$ALERTS_APPRISE_LOGIN" apprise-password "$ALERTS_APPRISE_KEY" nosuchtag)" 424 service-failed 424

step "try-out 5 of 9: an http address against the HTTPS port | a locked login with no tag"
case_run --env "BIRDCAGE_ALERTS_NTFY_URL=http://$ALERTS_NTFY:443" --env BIRDCAGE_ALERTS_APPRISE_TAG=
[ "$CASE_STATUS" = 1 ] || fail "exit $CASE_STATUS, want 1: $CASE_OUT"
ntfy_http="$(stack_tools "printf 'header = \"Authorization: Bearer %s\"\n' \"\$(cat /client/ntfy-token)\" | curl -sS -K - --max-time 10 -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' -d '{\"topic\":\"$ALERTS_TOPIC\",\"title\":\"e2e direct\",\"message\":\"e2e direct\"}' http://$ALERTS_NTFY:443/ 2>/dev/null || true")"
check_channel ntfy "http address against the HTTPS port" "not stated" ntfy "$ntfy_http" 400 refused-status 400
check_channel Apprise "a locked login with no tag" "400 (a locked login must name a tag)" apprise "$(apprise_direct "$ALERTS_APPRISE_LOGIN" apprise-password "$ALERTS_APPRISE_KEY" "")" 400 refused-status 400

step "try-out 6 of 9: a certificate from an authority birdcage does not trust | the administrator's login, no tag, only tagged services"
listener_before="$(alerts_stack received | grep -c . || true)"
case_run --env BIRDCAGE_ALERTS_CA_FILE=/alerts/untrusted-ca.pem --env BIRDCAGE_ALERTS_APPRISE_USER=admin --env BIRDCAGE_ALERTS_APPRISE_PASSWORD_FILE=/alerts/apprise-admin-password --env BIRDCAGE_ALERTS_APPRISE_TAG=
[ "$CASE_STATUS" = 1 ] || fail "exit $CASE_STATUS, want 1: $CASE_OUT"
check_channel ntfy "a certificate from an unknown authority" "certificate refused" ntfy "n/a" n/a certificate-not-trusted none
[ "$(alerts_stack received | grep -c . || true)" = "$listener_before" ] || fail "the no-tag call reached the listener, which must hold nothing new"
check_channel Apprise "no tag, only tagged services (administrator login)" "200, nothing sent" apprise "$(apprise_direct admin admin "$ALERTS_APPRISE_KEY" "")" 424 service-failed 424

step "try-out 7 of 9: a name that does not exist | the administrator's login with the tag"
case_run --env "BIRDCAGE_ALERTS_NTFY_URL=https://$ALERTS_NTFY-nosuchname" --env BIRDCAGE_ALERTS_APPRISE_USER=admin --env BIRDCAGE_ALERTS_APPRISE_PASSWORD_FILE=/alerts/apprise-admin-password
[ "$CASE_STATUS" = 1 ] || fail "exit $CASE_STATUS, want 1: $CASE_OUT"
check_channel ntfy "a server name that does not exist" "not stated" ntfy "n/a" n/a name-not-found none
check_channel Apprise "good key and tag (administrator login)" "200" apprise "$(apprise_direct admin admin "$ALERTS_APPRISE_KEY" "$ALERTS_APPRISE_TAG")" 200 accepted -

step "try-out 8 of 9: good ntfy | an unknown key with the administrator's login"
case_run --env BIRDCAGE_ALERTS_APPRISE_USER=admin --env BIRDCAGE_ALERTS_APPRISE_PASSWORD_FILE=/alerts/apprise-admin-password --env BIRDCAGE_ALERTS_APPRISE_KEY=nosuchkey
[ "$CASE_STATUS" = 1 ] || fail "exit $CASE_STATUS, want 1: $CASE_OUT"
check_channel ntfy "good token (control)" "200" ntfy "$(ntfy_direct ntfy-token "$ALERTS_TOPIC" "$NTFY_URL")" 200 accepted -
check_channel Apprise "unknown key (administrator login)" "not stated" apprise "$(apprise_direct admin admin nosuchkey "$ALERTS_APPRISE_TAG")" 404 not-found 404

step "try-out 9 of 9: good ntfy | a service that fails (listener stopped)"
docker stop "$ALERTS_LISTENER" >/dev/null || fail "stopping the listener failed"
case_run
[ "$CASE_STATUS" = 1 ] || fail "exit $CASE_STATUS, want 1: $CASE_OUT"
check_channel ntfy "good token (control)" "200" ntfy "$(ntfy_direct ntfy-token "$ALERTS_TOPIC" "$NTFY_URL")" 200 accepted -
check_channel Apprise "a service that fails (listener stopped)" "424" apprise "$(apprise_direct "$ALERTS_APPRISE_LOGIN" apprise-password "$ALERTS_APPRISE_KEY" "$ALERTS_APPRISE_TAG")" 424 service-failed 424
docker start "$ALERTS_LISTENER" >/dev/null || fail "starting the listener again failed"

step "birdcage's third-party neighbours cannot reach the Docker host or the outside"
# The ntfy, Apprise and listener containers sit on a network made with
# --internal and bridge gateway mode "isolated" (alerts-stack.sh). In CI the
# job's Docker daemon listens on tcp 2375 without TLS; a container that could
# reach it could do anything. Probed from a container on that network.
# probe <host> <port> prints REACHED or CLOSED, the answer of a TCP connect
# made from a container on the alerts network. Anything else (the helper
# itself failing) is not an answer and fails the journey.
probe() {
  local r
  r="$(stack_tools "if nc -w 3 $1 $2 </dev/null >/dev/null 2>&1; then echo REACHED; else echo CLOSED; fi")" || fail "the probe container for $1:$2 did not run"
  case "$r" in REACHED|CLOSED) printf '%s' "$r" ;; *) fail "the probe for $1:$2 gave no answer: $r" ;; esac
}
# The probe can fail: the listener's port answers, so it must say REACHED.
[ "$(probe "$ALERTS_LISTENER" 9000)" = REACHED ] || fail "the probe does not see the listener, so it cannot be trusted"
routes="$(stack_tools "ip -4 route")" || fail "could not read the helper's routes"
case "$routes" in *default*) fail "a container on the alerts network has a default route: $routes" ;; esac
subnet_net="$(printf '%s' "$routes" | awk '/scope link/ {print $1; exit}')"
[ -n "$subnet_net" ] || fail "no subnet in the helper's routes: $routes"
gateway_guess="${subnet_net%.*}.1"
for target in "$gateway_guess" 192.0.2.1 198.51.100.1; do
  [ "$(probe "$target" 2375)" = CLOSED ] || fail "something answers on $target:2375 from the alerts network"
done
[ "$(probe 192.0.2.1 443)" = CLOSED ] || fail "an outside address (192.0.2.1:443) answered from the alerts network"
[ "$(docker network inspect --format '{{index .Options "com.docker.network.bridge.gateway_mode_ipv4"}}' "$ALERTS_NET")" = isolated ] || fail "the alerts network is not in gateway mode isolated"
ok "no default route; nothing answers on 2375 at the bridge address or an outside example address; the listener's own port does answer, so the probe can fail"

step "no secret appears in birdcage's log, in any audit row, or in any command's output"
# The patterns go to grep from a file made here, never on a command line.
secrets_file="$(mktemp)"
trap 'rm -f "$secrets_file"' EXIT
chmod 600 "$secrets_file"
for f in ntfy-token ntfy-reader-token ntfy-token-unknown apprise-password apprise-wrong-password apprise-admin-password; do
  secret="$(stack_tools "cat /client/$f")" || fail "could not read the secret $f"
  [ "${#secret}" -ge 32 ] || fail "the secret $f is shorter than expected"
  printf '%s\n' "$secret" >> "$secrets_file"
done
# The Apprise key is not secret on its own, but the path it makes is.
printf '/notify/%s\n' "$ALERTS_APPRISE_KEY" >> "$secrets_file"
[ "$(grep -c . "$secrets_file")" = 7 ] && [ "$(grep -c '^$' "$secrets_file" || true)" = 0 ] || fail "the pattern file does not hold exactly seven non-empty patterns"
[ -n "$ALL_OUT" ] || fail "no command output was collected"
log_text="$(docker logs "$E2E_BIRDCAGE" 2>&1)" || fail "could not read birdcage's log"
[ -n "$log_text" ] || fail "birdcage's log is empty"
audit_text="$("$E2E_STACK" query "select * from audit_log")" || fail "reading the audit rows failed"
[ -n "$audit_text" ] || fail "the audit log is empty"
leaks=0
for where in log audit output; do
  case "$where" in log) text="$log_text" ;; audit) text="$audit_text" ;; output) text="$ALL_OUT" ;; esac
  if printf '%s' "$text" | grep -F -f "$secrets_file" -q; then
    leaks=$((leaks + 1)); echo "  leak: a secret or the Apprise key path is in the $where" >&2
  fi
done
[ "$leaks" = 0 ] || fail "$leaks place(s) hold a secret or the Apprise key path"
ok "no token, password or Apprise key path in the log, the audit rows or the output of any alerts test call"

echo "ROWS: $ROWS"
finish

#!/usr/bin/env bash
# lifecycle.sh -- issue #78 journey A: the canary's life after enrolment --
# heartbeat, silence, restart, revocation, rotation -- proved against the
# real stack rather than against internal/store's unit tests.
#
# Runs after enrol-and-hit.sh, refusals.sh and upgrade.sh (#54) in the
# same job, on the canary those scripts already enrolled and hit: this
# file never enrols its own. It leaves that canary's live credential working when it
# finishes, because surface.sh (issue #78 journey B) runs after this file
# in the same job and needs to cause a hit on the same canary for its SSE
# check -- see the revocation step below, which enrols and revokes its
# own throwaway second canary rather than $E2E_CANARY_ID: #130 made
# `birdcage canary revoke` take a canary id and end every token *and*
# certificate that canary holds in one action (there is no more
# per-token revoke), so revoking $E2E_CANARY_ID here would kill the
# real agent's live certificate along with it.
#
#   eval "$(scripts/e2e/stack.sh up)"
#   scripts/e2e/enrol-and-hit.sh
#   scripts/e2e/refusals.sh
#   scripts/e2e/upgrade.sh
#   scripts/e2e/lifecycle.sh
set -eu

. "$(dirname "$0")/journey.sh"

step "GET /api/canaries shows the canary ok with a recent heartbeat, once its first self-test has passed"
# Issue #47 steps 7-9: a freshly enrolled honeypot is "pending" until the
# self-test birdcage mints on its first authenticated request has passed
# -- every target answered, the portscan one included (#46 slice 3's
# attributed claim, over loopback: #46 note 22641, #78 note 22643). The
# agent polls for that command every 60 s give or take 10
# (cmd/mockingbird/command.go), then runs the probes and ships the
# events, so "ok" is a minute or two away from enrol-and-hit's hit, not
# instant: pipeline 1521 read "pending" 29 s after the mint. Three
# minutes is the bound; a canary still pending after that has a
# self-test target that never matched, and the failure prints which.
poll 180 helper "curl -sS --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH '$BIRDCAGE_URL/api/canaries' | jq -e --arg id '$E2E_CANARY_ID' '.canaries[] | select(.id == \$id) | .status == \"ok\"'" \
  || fail "canary $E2E_CANARY_ID never became ok within 180 s of its first self-test (self_test names the target that did not answer): $(helper "curl -sS --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH '$BIRDCAGE_URL/api/canaries' | jq -c --arg id '$E2E_CANARY_ID' '.canaries[] | select(.id == \$id)'")" "$E2E_BIRDCAGE"
canary_json="$(helper "curl -sS --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH '$BIRDCAGE_URL/api/canaries' | jq -c --arg id '$E2E_CANARY_ID' '.canaries[] | select(.id == \$id)'")" \
  || fail "GET /api/canaries did not run" "$E2E_BIRDCAGE"
case "$canary_json" in
  *'"status":"ok"'*) ;;
  *) fail "canary $E2E_CANARY_ID is not ok: $canary_json" "$E2E_BIRDCAGE" ;;
esac
recent="$(helper "curl -sS --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH '$BIRDCAGE_URL/api/canaries' | jq -r --arg id '$E2E_CANARY_ID' '(.canaries[] | select(.id == \$id) | .last_heartbeat_at) as \$hb | if \$hb == null then \"absent\" elif (\$hb | test(\"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}\")) then \"present\" else \"malformed\" end'")" \
  || fail "could not read last_heartbeat_at" "$E2E_BIRDCAGE"
case "$recent" in
  present) ;;
  absent) fail "last_heartbeat_at is null: $canary_json" "$E2E_BIRDCAGE" ;;
  *) fail "last_heartbeat_at did not look like a timestamp: $canary_json" "$E2E_BIRDCAGE" ;;
esac
# "recent" follows from status == "ok" (already checked above) rather
# than a second, independent age computation here: applyStatus
# (internal/store/canary.go) derives ok/silent purely by comparing now to
# this same last_heartbeat_at against silenceThresholdMultiple x
# heartbeat_interval_s, so a stale beat would already have read silent.
ok "canary $E2E_CANARY_ID: $canary_json (status ok with a real, non-null last_heartbeat_at)"

step "the self-test that just passed exercised rdp, tftp, sip, redis and mssql, and each stored alert carries the field triedFor reads (issue #142)"
# The self-test that just made the canary "ok" already probed every
# service build/opencanary/opencanary.conf enables for it, rdp/tftp/sip/
# redis/mssql included (internal/agent/probe/carrier.go's carriers table,
# unchanged by #142 -- only what the dashboard *displayed* from the
# result was missing). This can't assert through GET /api/visitors: that
# endpoint deliberately excludes synthetic alerts (store.alertsInRange's
# own "a self-test's own traffic must never appear there"), so a
# self-test hit is invisible there by design, permanently. Instead this
# reads the stored raw event straight from the table -- the same one
# triedFor (internal/store/visitor.go) parses -- and checks for the exact
# field each carrier plants, proving the real OpenCanary module, the real
# probe and the real ingest path agree on that field's shape. triedFor's
# own formatting of it is covered by the unit tests added for #142
# (internal/store/visitor_test.go), against fixtures verified the same
# way, against the pinned opencanary==0.9.10 wheel.
latest_alert_raw() {
  "$E2E_STACK" query "select raw from alerts where instance_id = '$E2E_CANARY_ID' and service = '$1' order by id desc limit 1"
}
require_field() {
  # $1 = raw, $2 = the "KEY": "value pattern (up to and including the
  # opening quote of the value), $3 = service, $4 = what this names, for
  # the failure message.
  case "$1" in
    *"$2"'"'*) fail "$3 alert's $4 is empty: $1" ;;
    *"$2"*) ;;
    *) fail "$3 alert has no $4: $1" ;;
  esac
}

rdp_raw="$(latest_alert_raw rdp)" || fail "could not query the rdp self-test alert"
[ -n "$rdp_raw" ] || fail "no rdp alert stored despite the self-test passing"
require_field "$rdp_raw" '"USERNAME": "' rdp "a non-empty USERNAME (rdp.py's mstshash cookie, probeRDP.go)"
ok "rdp: $rdp_raw"

tftp_raw="$(latest_alert_raw tftp)" || fail "could not query the tftp self-test alert"
[ -n "$tftp_raw" ] || fail "no tftp alert stored despite the self-test passing"
require_field "$tftp_raw" '"FILENAME": "' tftp "a non-empty FILENAME (probeTFTP plants the marker there)"
case "$tftp_raw" in
  *'"OPCODE": "READ"'*) ;;
  *) fail "tftp alert's OPCODE is not READ (probeTFTP always sends an RRQ): $tftp_raw" ;;
esac
case "$tftp_raw" in
  *'"MODE": "octet"'*) ;;
  *) fail "tftp alert's MODE is not octet (probeTFTP's own fixed transfer mode): $tftp_raw" ;;
esac
ok "tftp: $tftp_raw"

sip_raw="$(latest_alert_raw sip)" || fail "could not query the sip self-test alert"
[ -n "$sip_raw" ] || fail "no sip alert stored despite the self-test passing"
case "$sip_raw" in
  *'"from": ["<sip:'*) ;;
  *) fail "sip alert's HEADERS has no from header carrying a sip: URI (probeSIP plants the marker in it): $sip_raw" ;;
esac
ok "sip: $sip_raw"

redis_raw="$(latest_alert_raw redis)" || fail "could not query the redis self-test alert"
[ -n "$redis_raw" ] || fail "no redis alert stored despite the self-test passing"
case "$redis_raw" in
  *'"CMD": "AUTH"'*) ;;
  *) fail "redis alert's CMD is not AUTH (probeRedis always sends AUTH): $redis_raw" ;;
esac
require_field "$redis_raw" '"ARGS": "' redis "a non-empty ARGS (probeRedis plants the marker as the AUTH password)"
ok "redis: $redis_raw"

mssql_raw="$(latest_alert_raw mssql)" || fail "could not query the mssql self-test alert"
[ -n "$mssql_raw" ] || fail "no mssql alert stored despite the self-test passing"
case "$mssql_raw" in
  *'"AppName": "birdcage-selftest"'*) ;;
  *) fail "mssql alert's AppName is not birdcage-selftest (buildLogin7's own fixed value): $mssql_raw" ;;
esac
require_field "$mssql_raw" '"UserName": "' mssql "a non-empty UserName (probeMSSQL plants the marker there, mixed case)"
ok "mssql: $mssql_raw"

step "POST /api/heartbeat no longer exists on the dashboard listener (issue #135)"
# That route used to let anyone who could reach the dashboard mark any
# known canary alive with no credential at all (internal/api/api.go's
# package doc). It is gone now -- a real agent's heartbeat travels only
# over the ingest listener's own POST /ingest/heartbeat (mTLS + token),
# which is exactly what the step above already proved is landing for
# $E2E_CANARY_ID.
removed="$(helper "curl -sS -o /dev/null -w 'http=%{http_code}' --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH -X POST '$BIRDCAGE_URL/api/heartbeat' -d '{\"canary\":\"$E2E_CANARY_ID\"}'")" \
  || fail "POST /api/heartbeat did not run" "$E2E_BIRDCAGE"
case "$removed" in
  http=404|http=405) ;;
  *) fail "POST /api/heartbeat = $removed, want http=404 or http=405 (the route must not exist)" "$E2E_BIRDCAGE" ;;
esac
still_recent="$(helper "curl -sS --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH '$BIRDCAGE_URL/api/canaries' | jq -r --arg id '$E2E_CANARY_ID' '(.canaries[] | select(.id == \$id) | .last_heartbeat_at) as \$hb | if \$hb == null then \"absent\" elif (\$hb | test(\"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}\")) then \"present\" else \"malformed\" end'")" \
  || fail "could not read last_heartbeat_at" "$E2E_BIRDCAGE"
[ "$still_recent" = "present" ] \
  || fail "last_heartbeat_at is $still_recent after the dashboard route was probed -- the real agent's heartbeat must keep landing over /ingest/heartbeat" "$E2E_BIRDCAGE"
ok "POST /api/heartbeat: $removed (route removed), and $E2E_CANARY_ID's last_heartbeat_at is still present via the ingest listener"

# Baseline, captured before anything below restarts either container, so
# the next steps can prove nothing new was created and nothing on-disk
# changed by comparing against these.
sessions_before="$("$E2E_STACK" birdcage canary enrol --status | grep -Fc "$(printf '\tname=%s\tlane=' "$E2E_CANARY_NAME")")" \
  || fail "could not count enrolment sessions named $E2E_CANARY_NAME"
canaries_before="$(helper "curl -sS --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH '$BIRDCAGE_URL/api/canaries' | jq '.canaries | length'")" \
  || fail "could not count canaries"
serial_before="$(helper 'openssl x509 -in /state/client.pem -noout -serial')" \
  || fail "could not read the client certificate serial" "$E2E_CANARY"
old_token="$(helper 'cat /state/token')" \
  || fail "could not read the canary's current bearer token" "$E2E_CANARY"

step "silent once the heartbeat interval elapses, and ok again once the agent is back"
# There is no enrolment flag, environment variable or agent setting that
# shortens the heartbeat cadence (cmd/mockingbird/heartbeat.go's interval
# is a hard-coded 60s const -- "no channel delivers it to the agent
# today") or the enrolment session's own interval (cmd/birdcage/canary.go
# always mints with store.DefaultHeartbeatIntervalS). What applyStatus
# (internal/store/canary.go) actually reads is the canaries row's own
# heartbeat_interval_s column, so the smallest allowed way to make this
# wait seconds rather than minutes is to set that column directly, the
# same value a future short-interval enrolment flag would eventually
# write to it -- not a fake status, a real one computed by the product's
# own applyStatus against a real elapsed silence.
#
# `stack.sh query` cannot be reused for this write on SQLite: its own
# comment says why it copies the file first ("the database is open in
# the birdcage container and sqlite3 would otherwise take a lock on a
# live file") -- which also means a write through it lands on the copy
# and never reaches the live database at all (confirmed by trying it: the
# column read back unchanged). On Postgres, by contrast, `query` already
# runs directly against the live server, so this only needs a
# SQLite-specific path -- a one-off container with the same data volume
# mounted read-write instead of stack.sh helper()'s hard-coded :ro.
# SQLite's own file locking makes one short UPDATE safe to run alongside
# birdcage's own open connection.
set_heartbeat_interval() {
  if [ "$E2E_BACKEND" = postgres ] || [ -n "${E2E_DATABASE_URL:-}" ]; then
    "$E2E_STACK" query "update agents set heartbeat_interval_s = $1 where id = '$E2E_CANARY_ID'" >/dev/null
  else
    docker run --rm --volume "$E2E_PREFIX-data:/data" "$E2E_PREFIX-helper" \
      sh -c "sqlite3 /data/birdcage.db \"update agents set heartbeat_interval_s = $1 where id = '$E2E_CANARY_ID'\"" >/dev/null
  fi
}
set_heartbeat_interval 1 || fail "could not shorten the canary's heartbeat interval"

docker stop "$E2E_CANARY" >/dev/null || fail "could not stop $E2E_CANARY" "$E2E_CANARY"
poll 30 helper "curl -sS --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH '$BIRDCAGE_URL/api/canaries' | jq -e --arg id '$E2E_CANARY_ID' '.canaries[] | select(.id == \$id) | .status == \"silent\"'" \
  || fail "the canary never read silent after $((3 * 1))s of silence (30 attempts)" "$E2E_BIRDCAGE"

docker start "$E2E_CANARY" >/dev/null || fail "could not start $E2E_CANARY again" "$E2E_CANARY"
poll 60 helper "curl -sS --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH '$BIRDCAGE_URL/api/canaries' | jq -e --arg id '$E2E_CANARY_ID' '.canaries[] | select(.id == \$id) | .status == \"ok\"'" \
  || fail "the canary never returned to ok after restarting" "$E2E_BIRDCAGE" "$E2E_CANARY"
ok "silent while stopped, ok again once restarted"

# Restore the real default now that the transition above is proved --
# otherwise the shortened 3s threshold would read every gap between the
# agent's real 60s heartbeats as silent for the rest of this job,
# including surface.sh's later checks.
set_heartbeat_interval 60 || fail "could not restore the canary's heartbeat interval"

step "the restart came back on stored credentials, not a re-enrolment"
serial_after="$(helper 'openssl x509 -in /state/client.pem -noout -serial')" \
  || fail "could not read the client certificate serial after restart" "$E2E_CANARY"
[ "$serial_after" = "$serial_before" ] \
  || fail "the client certificate serial changed across the restart ($serial_before -> $serial_after), so this was a re-enrolment, not a resume" "$E2E_CANARY"
sessions_after="$("$E2E_STACK" birdcage canary enrol --status | grep -Fc "$(printf '\tname=%s\tlane=' "$E2E_CANARY_NAME")")" \
  || fail "could not count enrolment sessions named $E2E_CANARY_NAME after restart"
[ "$sessions_after" = "$sessions_before" ] \
  || fail "the number of enrolment sessions named $E2E_CANARY_NAME changed ($sessions_before -> $sessions_after): a new session was minted" "$E2E_BIRDCAGE"
canaries_after="$(helper "curl -sS --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH '$BIRDCAGE_URL/api/canaries' | jq '.canaries | length'")" \
  || fail "could not count canaries after restart" "$E2E_BIRDCAGE"
[ "$canaries_after" = "$canaries_before" ] \
  || fail "the number of canaries changed ($canaries_before -> $canaries_after): a new canary was registered" "$E2E_BIRDCAGE"
ok "same client certificate (serial $serial_after), no new enrolment session, no new canary"

step "a hit while birdcage was down is queued and arrives once it is back"
ftp_before="$("$E2E_STACK" query "select count(*) from alerts where instance_id = '$E2E_CANARY_ID' and service = 'ftp'")" \
  || fail "could not count existing ftp alerts"
docker stop "$E2E_BIRDCAGE" >/dev/null || fail "could not stop $E2E_BIRDCAGE" "$E2E_BIRDCAGE"
# OpenCanary and the agent's local queue (internal/agent/queue) are both
# local to the canary container and keep running with birdcage down.
# cmd/mockingbird/sender.go retries a failed push once a minute
# (senderRetryInterval, "#48: retries once a minute until birdcage
# acknowledges") -- not the 250ms senderIdleInterval, which only governs
# how often an *empty* queue is checked -- so the wait below is bounded
# generously past that minute rather than at it.
helper "{ printf 'USER x\\r\\nPASS y\\r\\nQUIT\\r\\n'; sleep 2; } | nc -w 5 $E2E_CANARY 21" >/dev/null \
  || fail "the FTP login attempt could not be sent to $E2E_CANARY:21 while birdcage was down" "$E2E_CANARY"
docker start "$E2E_BIRDCAGE" >/dev/null || fail "could not start $E2E_BIRDCAGE again" "$E2E_BIRDCAGE"
# "Back" means 200: a bare curl exits 0 for a 401 or a 503 too, which
# would count a birdcage that answers but refuses this session as back.
poll 60 helper "curl -sS -o /dev/null -w '%{http_code}' --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH '$BIRDCAGE_URL/api/alerts?service=ftp' | grep -qx 200" \
  || fail "the dashboard never answered GET /api/alerts with 200 again after restarting birdcage" "$E2E_BIRDCAGE"
# A plain poll (journey.sh) only checks exit status, and `stack.sh query`
# exits 0 for any successful SELECT regardless of the count it returns --
# this needs the count itself, so it polls by hand instead.
ftp_after=""
attempt=0
while [ "$attempt" -lt 90 ]; do
  attempt=$((attempt + 1))
  ftp_after="$("$E2E_STACK" query "select count(*) from alerts where instance_id = '$E2E_CANARY_ID' and service = 'ftp'")" \
    || fail "could not count ftp alerts after restarting birdcage"
  [ "$ftp_after" -gt "$ftp_before" ] && break
  sleep 1
done
[ -n "$ftp_after" ] && [ "$ftp_after" -gt "$ftp_before" ] \
  || fail "the queued hit never arrived after 90 attempts ($ftp_before -> ${ftp_after:-$ftp_before} ftp alerts)" "$E2E_CANARY" "$E2E_BIRDCAGE"
ok "the queued hit was delivered once birdcage came back ($ftp_before -> $ftp_after ftp alerts)"

step "rotation: the restart's automatic rotation mints a new token, and the old one stops working"
# cmd/mockingbird/rotate.go rotates once immediately on every process
# start ("rotate immediately on start"), then every 24h -- so the
# container restart above already triggered one; this proves it rather
# than triggering a second. Revocation of the old token only completes
# on the new token's first use (internal/ingest/auth.go's
# completeRotation), audited as ingest.token_rotated -- poll for that
# rather than for the token file changing, so this only asserts once the
# server side has actually finished the swap.
# A plain poll (journey.sh) only checks exit status, and `stack.sh query`
# exits 0 for any successful SELECT regardless of the count it returns --
# this needs the count itself, so it polls by hand instead.
rotated=0
attempt=0
while [ "$attempt" -lt 90 ]; do
  attempt=$((attempt + 1))
  rotated="$("$E2E_STACK" query "select count(*) from audit_log where action = 'ingest.token_rotated' and target = '$E2E_CANARY_ID'")" \
    || fail "could not read the audit log for ingest.token_rotated"
  [ "$rotated" -gt 0 ] && break
  sleep 1
done
[ "$rotated" -gt 0 ] \
  || fail "no ingest.token_rotated audit entry appeared after 90 attempts -- the restart's automatic rotation never completed" "$E2E_CANARY" "$E2E_BIRDCAGE"
new_token="$(helper 'cat /state/token')" || fail "could not read the canary's token after rotation" "$E2E_CANARY"
[ "$new_token" != "$old_token" ] || fail "the token on disk did not change across the restart -- rotation did not run"

old_attempt="$(helper "curl -sS -w '\nhttp=%{http_code}' --cacert /work/birdcage-ca.pem \
  --cert /state/client.pem --key /state/client-key.pem \
  -H \"Authorization: Bearer $old_token\" \
  -X POST '$BIRDCAGE_INGEST_URL/ingest/events' -d '{\"events\":[]}'")" \
  || fail "the old-token request could not be sent"
case "$old_attempt" in
  *http=401*'"error":"unauthorized"'*|*'"error":"unauthorized"'*http=401*) ;;
  *) fail "the pre-rotation token was not refused with 401 unauthorized: $old_attempt" "$E2E_BIRDCAGE" ;;
esac
new_attempt="$(helper "curl -sS -w '\nhttp=%{http_code}' --cacert /work/birdcage-ca.pem \
  --cert /state/client.pem --key /state/client-key.pem \
  -H \"Authorization: Bearer $new_token\" \
  -X POST '$BIRDCAGE_INGEST_URL/ingest/events' -d '{\"events\":[]}'")" \
  || fail "the new-token request could not be sent"
case "$new_attempt" in
  *http=400*'at least one event'*|*'at least one event'*http=400*) ;;
  *) fail "the rotated token did not authenticate (expected 400 from the batch handler): $new_attempt" "$E2E_BIRDCAGE" ;;
esac
ok "the pre-rotation token is refused (401 unauthorized); the rotated token authenticates"

step "revocation: birdcage canary revoke refuses the token's next request, and is audited"
# A throwaway second canary, enrolled and revoked here, rather than
# $E2E_CANARY_ID: #130's `birdcage canary revoke <canary_id>` ends every
# token *and* certificate that canary holds in one action, so revoking
# $E2E_CANARY_ID would take the real agent's live certificate down with
# it, and surface.sh (after this journey, same job) needs that
# certificate still working for its SSE check.
#
# Enrolled through the real endpoints, the same way refusals.sh's
# "other" canary is: POST /enrol/hello, then a CSR this step generates
# itself (ADR-0012 B1 -- the agent makes its own key, so provisioning it
# by hand means acting like one), then POST /enrol/provision, which now
# hands back the token and certificate together in one response.
"$E2E_STACK" birdcage canary enrol --address 192.0.2.20 --name "$E2E_CANARY_NAME-revoke" --lane "$E2E_CANARY_LANE" \
  | "$E2E_STACK" write-work revoke-enrol.txt \
  || fail "minting a throwaway enrolment session for the revocation step failed"

revoke_canary_id="$(helper '
set -eu
cd /tmp
token=$(sed -n "s/^.*MOCKINGBIRD_DEPLOY_TOKEN=\([0-9a-f]*\).*$/\1/p" /work/revoke-enrol.txt)
test -n "$token" || { echo "no deploy token for the throwaway canary"; exit 1; }
secret=$(curl -sS --cacert /work/birdcage-ca.pem -X POST "'"$BIRDCAGE_ENROL_URL"'/enrol/hello" \
  -d "{\"token\":\"$token\"}" | jq -er .enrolment_secret)
openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
  -subj "/CN=e2e-revoke-throwaway" -keyout /work/revoke-key.pem -out /tmp/revoke-csr.pem 2>/dev/null
body=$(jq -n --arg secret "$secret" --rawfile csr /tmp/revoke-csr.pem \
  "{enrolment_secret:\$secret, csr_pem:\$csr}")
provision=$(curl -sS --cacert /work/birdcage-ca.pem -X POST "'"$BIRDCAGE_ENROL_URL"'/enrol/provision" -d "$body")
printf "%s" "$provision" | jq -er .client_cert_pem > /work/revoke-cert.pem
printf "%s" "$provision" | jq -er .canary_token > /work/revoke-token.txt
printf "%s" "$provision" | jq -er .canary_id
')" || fail "the throwaway revocation canary could not be provisioned: $revoke_canary_id"
[ -n "$revoke_canary_id" ] || fail "the throwaway revocation canary was provisioned without a canary id"
mint_raw="$(helper "cat /work/revoke-token.txt")" \
  || fail "could not read the throwaway canary's bearer token back"
ok "throwaway canary $revoke_canary_id holds its own token and certificate"

# Provisioned seconds ago with nothing else ever minted or renewed for
# it, so the counts are exact: one live token, one live certificate.
revoke_output="$("$E2E_STACK" birdcage canary revoke "$revoke_canary_id")" \
  || fail "birdcage canary revoke $revoke_canary_id did not run"
case "$revoke_output" in
  *"revoked agent $revoke_canary_id: 1 token(s), 1 certificate(s)"*) ;;
  *) fail "revoke did not confirm the expected canary/counts: $revoke_output" ;;
esac

# "Nothing was stored despite the 401" used to be proved by a global
# alerts count taken before and after the refused request -- but
# $E2E_CANARY_ID is live for the whole journey (restarted in step 2,
# still delivering in step 4), so any of its own real hits landing in
# the gap between the two counts failed this step on a false positive
# (issue #119: seen 51 -> 52 in CI on an otherwise-passing retry).
#
# Proving the negative directly instead: the batch below carries one
# event shaped exactly like what internal/ingest/batch.go's
# validateEvent would accept and store (a well-formed event_id,
# source_ip, dest_port and service -- see the unit tests in
# internal/ingest/batch_test.go for the same shape), with a marker
# unique to this run riding in `raw`. If the revoked token had let this
# batch through, that marker would be sitting in the alerts table's
# `raw` column; querying for it rather than for a count is immune to
# whatever else the live canary is doing at the same time.
event_id="$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')"
marker="e2e-revoke-$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')"

revoked_attempt="$(helper "curl -sS -w '\nhttp=%{http_code}' --cacert /work/birdcage-ca.pem \
  --cert /work/revoke-cert.pem --key /work/revoke-key.pem \
  -H \"Authorization: Bearer $mint_raw\" \
  -X POST '$BIRDCAGE_INGEST_URL/ingest/events' \
  -d '{\"events\":[{\"event_id\":\"$event_id\",\"source_ip\":\"203.0.113.9\",\"dest_port\":22,\"service\":\"ssh\",\"raw\":\"marker $marker\"}]}'")" \
  || fail "the revoked-token request could not be sent"
case "$revoked_attempt" in
  *http=401*'"error":"unauthorized"'*|*'"error":"unauthorized"'*http=401*) ;;
  *) fail "the revoked token was not refused with 401 unauthorized: $revoked_attempt" "$E2E_BIRDCAGE" ;;
esac

stored_with_marker="$("$E2E_STACK" query "select count(*) from alerts where raw like '%$marker%'")" \
  || fail "could not query alerts for marker $marker"
[ "$stored_with_marker" -eq 0 ] \
  || fail "an alert carrying marker $marker is stored ($stored_with_marker rows) despite the 401: the revoked token's batch was accepted" "$E2E_BIRDCAGE"

audit="$("$E2E_STACK" query "select reason from audit_log where action = 'canary.revoked' and target = '$revoke_canary_id' order by id desc limit 1")" \
  || fail "could not read the audit log for the revocation"
case "$audit" in
  *"revoked via CLI"*) ok "revoked, refused with 401, marker $marker never stored, audited: $audit" ;;
  *) fail "no canary.revoked entry naming $revoke_canary_id; got: ${audit:-<nothing>}" ;;
esac

finish

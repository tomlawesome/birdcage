#!/usr/bin/env bash
# persona.sh -- issue #141 slices 3 and 4 (ADR-0019): the lure personas
# and the lures switched off, proved against the real OpenCanary image.
#
#   1. The stack's own canary runs the baked conf (the nas persona): it
#      answers on 21, 22 and 80 and has no listener on 23, 1433, 3306 or
#      3389, and the agent's readiness check logs no module that failed to
#      answer (the reduced port set passes readiness).
#   2. The same image started with the rendered `server` persona conf
#      says `220 (vsFTPd 3.0.5)` on 21 and `SSH-2.0-OpenSSH_9.6p1
#      Ubuntu-3ubuntu13.20` on 22, answers on 6379, and has no listener
#      on 23 or 3306.
#
#   3. (#141, owner decision 92b) The nas canary serves OpenMediaVault 8's own
#      login page: GET / and GET /index.html answer 200 with the title
#      "openmediavault Workbench" and OMV's nginx headers, the two files OMV
#      generates at install answer 200, a headless browser logs in and the
#      attempt becomes an http login alert carrying the typed username while
#      the page shows "Incorrect username or password.", and the licence
#      texts are in the image. The server persona's GET / answers 200 with
#      its Apache page (no redirect).
#
# Everything talks inside the compose network (E2E_NET) between this
# stack's own containers, never a real host. The server conf is rendered
# by the stack's birdcage container, `birdcage persona render --persona
# <name> --hostname <h> --address <a>` (a subcommand over
# internal/persona.Render that prints the conf on stdout; the builder adds
# it, with the persona files embedded in the binary), and copied into a
# created container with `docker cp`, which works against a remote Docker
# socket where a bind mount of a runner path would not.
#
#   eval "$(scripts/e2e/stack.sh up)"
#   scripts/e2e/persona.sh
#   scripts/e2e/stack.sh down
set -eu

. "$(dirname "$0")/journey.sh"

SERVER="$E2E_PREFIX-persona-server"
SINK="$E2E_PREFIX-persona-sink"
cleanup() { docker rm --force "$SERVER" "$SINK" >/dev/null 2>&1 || true; }
trap cleanup EXIT

closed() { # closed <host> <port>: nothing accepts a connection there
  ! helper "nc -z -w 2 $1 $2" >/dev/null 2>&1
}

poll_out() { # poll_out <tries> cmd...: the command's output, retried while it fails
  local tries="$1" out; shift
  for _ in $(seq 1 "$tries"); do
    if out="$("$@" 2>/dev/null)" && [ -n "$out" ]; then echo "$out"; return 0; fi
    sleep 2
  done
  return 1
}
# Alerts reach the API asynchronously, so a baseline read right after the
# previous request can miss a late alert and make the next step count it.
# settled_base prints the highest http alert id once it has stopped moving
# (two reads 2 s apart agree); settled_events does the same for each source's
# event count (rows plus repeats, since alerts fold).
settled_base() {
  local a b
  a="$(poll_out 6 helper "curl -sS --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH '$BIRDCAGE_URL/api/alerts?service=http' | jq -r '[.alerts[].id] | max // 0'")" || return 1
  for _ in $(seq 1 15); do
    sleep 2
    b="$(poll_out 6 helper "curl -sS --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH '$BIRDCAGE_URL/api/alerts?service=http' | jq -r '[.alerts[].id] | max // 0'")" || return 1
    [ "$a" = "$b" ] && { echo "$b"; return 0; }
    a="$b"
  done
  echo "$a"
}

# Events, not rows (#49 slice 2): ingest stores the first 5 hits a minute from
# one source on one service and port whole and counts the rest into the 5th
# row's `repeats`, so a request this script sends may add no row. helper is a
# fresh container per call, so a request's source address is known only
# after it is sent. settled_events prints "<source_ip> <events>" per source
# of non-synthetic port-80 http alerts (plus a "- 0" line, never empty) once
# two reads 2 s apart agree; events_of <src> <snapshot> reads one source's
# count from it; src_events_cmd <src> is the helper command printing that
# source's count now.
events_query() {
  printf '%s' "curl -sS --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH '$BIRDCAGE_URL/api/alerts?service=http&limit=1000' | jq -r '$1'"
}
settled_events() {
  local q a b
  q="$(events_query '"- 0", ([.alerts[] | select(.dest_port == 80 and .synthetic == false)] | group_by(.source_ip) | .[] | "\(.[0].source_ip) \(map(.repeats) | add)")')"
  a="$(poll_out 6 helper "$q")" || return 1
  for _ in $(seq 1 15); do
    sleep 2
    b="$(poll_out 6 helper "$q")" || return 1
    [ "$a" = "$b" ] && { echo "$b"; return 0; }
    a="$b"
  done
  echo "$a"
}
events_of() { printf '%s\n' "$2" | awk -v s="$1" '$1 == s { n = $2 } END { print n + 0 }'; }
src_events_cmd() {
  events_query "[.alerts[] | select(.dest_port == 80 and .synthetic == false and .source_ip == \"$1\") | .repeats] | add // 0"
}
# events_above <src> <n>: that source's events are now above n.
events_above() { local now; now="$(helper "$(src_events_cmd "$1")")" && [ "$now" -gt "$2" ]; }
# events_exactly <src> <n>: that source's events are now exactly n.
events_exactly() { local now; now="$(helper "$(src_events_cmd "$1")")" && [ "$now" -eq "$2" ]; }

helper_logs_ready() { docker logs "$E2E_CANARY" 2>&1 | grep -q 'readiness: every enabled module answered'; }

banner() { # banner <host> <port> <send>: the first line the service sends
  helper "{ printf '$3'; sleep 2; } | nc -w 5 $1 $2 | head -n 1 | tr -d '\\r'"
}

step "the stack's canary (baked nas conf) serves 21, 22 and 80"
for port in 21 22 80; do
  poll 30 helper "nc -z -w 2 $E2E_CANARY $port" \
    || fail "nothing answered on $E2E_CANARY:$port after 30 attempts" "$E2E_OPENCANARY" "$E2E_CANARY"
done
ok "21, 22 and 80 answer"

step "the switched-off lures have no listener on the nas canary"
for port in 23 1433 3306 3389; do
  closed "$E2E_CANARY" "$port" || fail "$E2E_CANARY:$port answers, but that lure is off in every persona" "$E2E_OPENCANARY"
done
ok "23, 1433, 3306 and 3389 are closed"

step "the agent's readiness check passes with the reduced port set"
# Wait for the agent to say readiness finished -- cmd/mockingbird/readiness.go
# logs "readiness: every enabled module answered within <window> -- agent
# believes it is ready" -- rather than passing because no warning has been
# written yet. The window is 60s or so, hence the long poll.
poll 90 helper_logs_ready \
  || fail "the agent never logged that every enabled module answered (readiness did not finish, or a module did not answer)" "$E2E_CANARY" "$E2E_OPENCANARY"
ok "readiness finished: every enabled module answered"
if docker logs "$E2E_CANARY" 2>&1 | grep -q 'readiness: module'; then
  fail "the agent's readiness check named a module that did not answer" "$E2E_CANARY" "$E2E_OPENCANARY"
fi
ok "no readiness warning"

# visit_reported <host> <path> <container>: a GET of <path> is an http alert.
# #141: `/` used to answer with a redirect that OpenCanary logged (3003); now
# it answers 200 with the page, so a scanner that only fetches `/` must still
# leave a trace. The baseline is the highest http alert id held before the
# request, and the alert must be non-synthetic, newer, and from the helper's
# own address (read in the same run as the request, as enrol-and-hit.sh does).
# Counted as events, not rows (settled_events): an earlier step's visits may
# already fill the fold window, so this one can land in a row's repeats.
# Only the nas canary reports to this stack's birdcage, so the server lure
# (which posts to a sink) is checked on its own log instead.
visit_reported() {
  local host="$1" path="$2" before src
  before="$(settled_events)" \
    || fail "could not read the http alerts before GET $path" "$E2E_BIRDCAGE"
  src="$(helper "hostname -i | cut -d' ' -f1; curl -sS -o /dev/null --max-time 10 'http://$host$path'")" \
    || fail "GET $path could not be sent to $host" "$E2E_OPENCANARY"
  poll 30 events_above "$src" "$(events_of "$src" "$before")" \
    || fail "a GET of $path on $host left no http alert from $src (a scanner fetching only that path would leave no trace)" "$E2E_OPENCANARY" "$E2E_CANARY" "$E2E_BIRDCAGE"
  ok "GET $path on $host is an http alert from $src"
}

# --- the nas persona's OpenMediaVault login page (#141, 92b) ---------------
# Header values are OMV's own nginx config, site-webgui.j2 and
# headers.conf.j2 (openmediavault repo, deb/openmediavault/srv/salt/omv/
# deploy/nginx/files/): server_tokens off, and on /index.html and *.json
# (which GET / reaches by try_files) the no-cache pair and the security set.
hdr() { # hdr <url> <header>: that response header's value, CR stripped
  helper "curl -sS -D - -o /dev/null --max-time 10 '$1'" | tr -d '\r' \
    | sed -n "s/^$2: *//Ip" | head -n 1
}
want_hdr() { # want_hdr <url> <header> <value>
  local got
  got="$(hdr "$1" "$2")"
  [ "$got" = "$3" ] || fail "$1: $2 was [$got], want [$3]" "$E2E_OPENCANARY"
}

step "GET / and GET /index.html serve OMV's login page with OMV's nginx headers"
for path in / /index.html; do
  url="http://$E2E_CANARY$path"
  code="$(helper "curl -sS -o /dev/null -w '%{http_code}' --max-time 10 '$url'")" || fail "could not fetch $url" "$E2E_OPENCANARY"
  [ "$code" = 200 ] || fail "GET $path answered $code, want 200 (OMV's nginx serves the page, no redirect)" "$E2E_OPENCANARY"
  helper "curl -sS --max-time 10 '$url'" | grep -q '<title>openmediavault Workbench</title>' \
    || fail "GET $path has no <title>openmediavault Workbench</title>" "$E2E_OPENCANARY"
  want_hdr "$url" server "nginx"
  want_hdr "$url" cache-control "no-cache, must-revalidate"
  want_hdr "$url" pragma "no-cache"
  want_hdr "$url" content-security-policy "default-src 'self'; script-src 'self' 'unsafe-eval' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:;"
  want_hdr "$url" x-frame-options "SAMEORIGIN"
  want_hdr "$url" x-content-type-options "nosniff"
  want_hdr "$url" x-xss-protection "1; mode=block"
  want_hdr "$url" permissions-policy "microphone=(), camera=(), geolocation=(), payment=()"
  ok "GET $path: 200, OMV title and headers"
done

step "a visit to / and to /index.html on the nas persona is still reported (#141)"
visit_reported "$E2E_CANARY" /
visit_reported "$E2E_CANARY" /index.html

step "the two files OMV generates at install answer 200"
for path in /assets/route-config.json /assets/i18n/en_GB.json; do
  code="$(helper "curl -sS -o /dev/null -w '%{http_code}' --max-time 10 'http://$E2E_CANARY$path'")" || fail "could not fetch $path" "$E2E_OPENCANARY"
  [ "$code" = 200 ] || fail "GET $path answered $code, want 200" "$E2E_OPENCANARY"
  want_hdr "http://$E2E_CANARY$path" cache-control "no-cache, must-revalidate"
done
ok "route-config.json and en_GB.json answer 200 with the .json headers"

step "a login through the page is an http login alert with the typed username, and the page says it failed"
# The page is OMV's Angular app, so this needs a real browser: Playwright's
# image on the compose network. pw-run.sh copies the script and the
# playwright npm modules into the container with docker cp rather than
# bind-mounting runner paths, which a remote dind daemon does not have.
PW_IMAGE="${E2E_PW_IMAGE:-mcr.microsoft.com/playwright:v1.65.1-noble@sha256:1507cbfc550a63a6b7396791ca4f00df17beb56342d2447b3f106c306f525579}"
omv_user="omv-e2e-$$"
E2E_PW_IMAGE="$PW_IMAGE" "$(dirname "$0")/pw-run.sh" "$E2E_PREFIX-persona-browser" "$(dirname "$0")/persona-omv-login.cjs" "http://$E2E_CANARY" "$omv_user" 'hunter2-e2e' \
  || fail "the browser journey on the nas login page failed" "$E2E_OPENCANARY"
ok "the page showed the failed-login message with no failing request"
poll 30 helper "curl -sS --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH '$BIRDCAGE_URL/api/alerts?service=http' | jq -e '[.alerts[] | select(.synthetic == false and (tojson | contains(\"$omv_user\")) and (tojson | contains(\"hunter2-e2e\")))] | length > 0'" \
  || fail "/api/alerts never held a non-synthetic http alert carrying the typed username and password" "$E2E_OPENCANARY" "$E2E_CANARY" "$E2E_BIRDCAGE"
ok "the login attempt is an http alert naming $omv_user"

# Round 3 (#141): the browser login is ONE alert. The page used to pass the
# attempt on through a shim (a second request OpenCanary also logged).
step "a browser login through the page is exactly one http login alert, not two"
n="$(helper "curl -sS --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH '$BIRDCAGE_URL/api/alerts?service=http' | jq '[.alerts[] | select(.synthetic == false and (tojson | contains(\"$omv_user\")))] | length'")" \
  || fail "could not count the alerts for $omv_user" "$E2E_BIRDCAGE"
[ "$n" = 1 ] || fail "the browser login left $n http alerts naming $omv_user, want exactly 1" "$E2E_OPENCANARY" "$E2E_CANARY" "$E2E_BIRDCAGE"
ok "one browser login, one alert"

step "a direct JSON login POST to /rpc.php is one http login alert with the username and password, and still answers OMV's 400"
rpc_user="omv-rpc-$$"
rpc_body="{\"service\":\"Session\",\"method\":\"login\",\"params\":{\"username\":\"$rpc_user\",\"password\":\"rpc-pw-e2e\"}}"
rpc_out="$(helper "curl -sS -w '\n%{http_code}' --max-time 10 -X POST -H 'Content-Type: application/json' -d '$rpc_body' 'http://$E2E_CANARY/rpc.php'")" \
  || fail "could not POST the login to /rpc.php" "$E2E_OPENCANARY"
[ "$(printf '%s' "$rpc_out" | tail -n 1)" = 400 ] || fail "POST /rpc.php login answered $(printf '%s' "$rpc_out" | tail -n 1), want 400" "$E2E_OPENCANARY"
printf '%s' "$rpc_out" | grep -q 'Incorrect username or password.' || fail "POST /rpc.php login body lacks OMV's failure text: $rpc_out" "$E2E_OPENCANARY"
poll 30 helper "curl -sS --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH '$BIRDCAGE_URL/api/alerts?service=http' | jq -e '[.alerts[] | select(.synthetic == false and (tojson | contains(\"$rpc_user\")) and (tojson | contains(\"rpc-pw-e2e\")))] | length == 1'" \
  || fail "a direct JSON login to /rpc.php did not leave exactly one http alert carrying $rpc_user and its password (OpenCanary only logs a login it sees as a form POST to /index.html)" "$E2E_OPENCANARY" "$E2E_CANARY" "$E2E_BIRDCAGE"
ok "the JSON login is one alert with the username and password, answer still 400"

step "any other request to /rpc.php is an http visit alert"
for how in "GET" "POST"; do
  before="$(settled_events)" \
    || fail "could not read the http alerts before $how /rpc.php" "$E2E_BIRDCAGE"
  src="$(helper "hostname -i | cut -d' ' -f1; curl -sS -o /dev/null --max-time 10 -X $how -H 'Content-Type: application/json' -d '{\"service\":\"Config\",\"method\":\"getList\",\"params\":{}}' 'http://$E2E_CANARY/rpc.php'")" \
    || fail "$how /rpc.php could not be sent" "$E2E_OPENCANARY"
  poll 30 events_above "$src" "$(events_of "$src" "$before")" \
    || fail "$how /rpc.php (not a login) left no http alert from $src" "$E2E_OPENCANARY" "$E2E_CANARY" "$E2E_BIRDCAGE"
  ok "$how /rpc.php is an http alert from $src"
done

# Round 4 (#141): whatever the body, /rpc.php answers OMV's 400 (never a 500)
# and raises exactly one http alert, with logged fields capped.
step "hostile /rpc.php bodies each give OMV's 400 and exactly one alert, with the logged password capped"
bigpw_user="omv-big-$$"
# name|generator of the body (runs inside the helper container)
while IFS='|' read -r label gen; do
  # The capped-password check needs the login's own row. Every helper has
  # the same address, and steps 7-11 make more than FoldWhole (5) logins from
  # it, so a login now would be folded into an earlier row's repeats
  # (docs/configuration.md, "Repeated alerts are folded"). A fold window is
  # fixed at 60 s from its first event: after 61 s this login opens a new one.
  if [ "$label" = "60000-character password" ]; then sleep 61; fi
  base="$(settled_base)" \
    || fail "could not read the http alerts before the $label body" "$E2E_BIRDCAGE"
  before="$(settled_events)" \
    || fail "could not count the http alerts before the $label body" "$E2E_BIRDCAGE"
  out="$(helper "hostname -i | cut -d' ' -f1; ( $gen ) | curl -sS -w '\n%{http_code}' --max-time 20 -X POST -H 'Content-Type: application/json' --data-binary @- 'http://$E2E_CANARY/rpc.php'")" \
    || fail "the $label body could not be sent" "$E2E_OPENCANARY"
  src="$(printf '%s\n' "$out" | head -n 1)"
  code="$(printf '%s\n' "$out" | tail -n 1)"
  [ "$code" = 400 ] || fail "the $label body to /rpc.php answered $code, want OMV's 400 (no 500)" "$E2E_OPENCANARY"
  printf '%s' "$out" | grep -q 'Incorrect username or password.' || fail "the $label body's answer lacks OMV's failure text" "$E2E_OPENCANARY"
  n0="$(events_of "$src" "$before")"
  poll 30 events_above "$src" "$n0" \
    || fail "the $label body to /rpc.php left no http alert from $src" "$E2E_OPENCANARY" "$E2E_CANARY" "$E2E_BIRDCAGE"
  sleep 3
  events_exactly "$src" "$((n0 + 1))" \
    || fail "the $label body to /rpc.php did not leave exactly one http alert from $src" "$E2E_OPENCANARY" "$E2E_CANARY" "$E2E_BIRDCAGE"
  if [ "$label" = "60000-character password" ]; then
    helper "curl -sS --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH '$BIRDCAGE_URL/api/alerts?service=http' | jq -e '[.alerts[] | select(.id > $base and (tojson | contains(\"$bigpw_user\"))) | (tojson | length)] | length == 1 and .[0] < 20000'" >/dev/null \
      || fail "the 60000-character password was not capped in the alert (or the alert did not name $bigpw_user)" "$E2E_OPENCANARY" "$E2E_CANARY" "$E2E_BIRDCAGE"
  fi
  ok "the $label body: 400, one alert"
done <<EOF
deeply nested JSON|head -c 200000 /dev/zero | tr '\\0' '['
non-UTF-8 bytes|printf '\\377\\376\\200\\300{"service":"Session"'
60000-character password|printf '{"service":"Session","method":"login","params":{"username":"$bigpw_user","password":"'; head -c 60000 /dev/zero | tr '\\0' A; printf '"}}'
EOF

# Round 5 (#141): /rpc.php reads at most 64 KiB of a body; a longer one is a
# plain visit answered with OMV's 400, and cannot take the canary down.
step "a 2 MiB body to /rpc.php is one alert, OMV's 400, and the canary stays up"
before="$(settled_events)" \
  || fail "could not read the http alerts before the 2 MiB body" "$E2E_BIRDCAGE"
out="$(helper "hostname -i | cut -d' ' -f1; head -c 2097152 /dev/zero | tr '\\0' 'A' | curl -sS -w '\n%{http_code}' --max-time 30 -X POST -H 'Content-Type: application/json' --data-binary @- 'http://$E2E_CANARY/rpc.php'")" \
  || fail "the 2 MiB body could not be sent (did the canary drop the connection?)" "$E2E_OPENCANARY"
src="$(printf '%s\n' "$out" | head -n 1)"
[ "$(printf '%s\n' "$out" | tail -n 1)" = 400 ] || fail "the 2 MiB body answered $(printf '%s\n' "$out" | tail -n 1), want OMV's 400" "$E2E_OPENCANARY"
printf '%s' "$out" | grep -q 'Incorrect username or password.' || fail "the 2 MiB body's answer lacks OMV's failure text" "$E2E_OPENCANARY"
n0="$(events_of "$src" "$before")"
poll 30 events_above "$src" "$n0" \
  || fail "the 2 MiB body left no http alert from $src" "$E2E_OPENCANARY" "$E2E_CANARY" "$E2E_BIRDCAGE"
sleep 3
events_exactly "$src" "$((n0 + 1))" \
  || fail "the 2 MiB body did not leave exactly one http alert from $src" "$E2E_OPENCANARY" "$E2E_CANARY" "$E2E_BIRDCAGE"
[ "$(docker inspect -f '{{.State.Running}}' "$E2E_OPENCANARY")" = true ] || fail "OpenCanary is no longer running after the 2 MiB body" "$E2E_OPENCANARY"
helper "curl -sS -o /dev/null -w '%{http_code}' --max-time 10 'http://$E2E_CANARY/'" | grep -q '^200$' \
  || fail "GET / no longer answers 200 after the 2 MiB body" "$E2E_OPENCANARY"
ok "2 MiB body: 400, one alert, canary still serving"

# Round 7 (#141): a large request body must not silence the canary, and the
# lure follows the modelled server's own limit: OMV 8's nginx has
# client_max_body_size 25M (site-webgui.j2), Apache 2.4.58's LimitRequestBody
# defaults to 1 GiB (the >1 GiB case is not run). big_body <label>
# <host> <container> <kind> <path> <how> <want> <mib>: POST <mib> MiB, <how> being
# "length" (Content-Length) or "chunked", to http://<host><path>. The reply's
# status must match the egrep <want>; the lure must log exactly one http
# event for it, and still be running and serving GET /.
#   kind nas:    alerts counted in birdcage's API (the canary reports there)
#   kind server: events counted in OpenCanary's own log (its webhook is a sink)
count_http_once() { # count_http_once <kind> <container>: http alerts so far
  if [ "$1" = nas ]; then
    helper "curl -sS --cacert /tls/dashboard-ca.pem $DASHBOARD_AUTH '$BIRDCAGE_URL/api/alerts?service=http' | jq '[.alerts[] | select(.synthetic == false)] | length'"
  else
    docker logs "$2" 2>&1 | grep -c -E '"logtype": 300[0-3]' || true
  fi
}
count_http() { # the count once it has stopped moving (late alerts landed)
  local a b
  a="$(poll_out 6 count_http_once "$1" "$2")" || return 1
  for _ in $(seq 1 15); do
    sleep 2
    b="$(poll_out 6 count_http_once "$1" "$2")" || return 1
    [ "$a" = "$b" ] && { echo "$b"; return 0; }
    a="$b"
  done
  echo "$a"
}
big_body() {
  local label="$1" host="$2" ctr="$3" kind="$4" path="$5" how="$6" want="$7" mib="${8:-16}" bytes before after code gen
  bytes=$((mib * 1048576))
  before="$(count_http "$kind" "$ctr")" || fail "could not count http events before $label" "$ctr"
  if [ "$how" = length ]; then
    gen="head -c $bytes /dev/zero | tr '\\0' A > /tmp/big16 && curl -sS -o /dev/null -w '%{http_code}' --max-time 60 -X POST -H 'Content-Type: application/json' --data-binary @/tmp/big16 'http://$host$path'; rm -f /tmp/big16"
  else
    gen="head -c $bytes /dev/zero | tr '\\0' A | curl -sS -o /dev/null -w '%{http_code}' --max-time 60 -X POST -H 'Transfer-Encoding: chunked' -H 'Content-Type: application/json' --data-binary @- 'http://$host$path'"
  fi
  code="$(helper "$gen" 2>/dev/null)" || true
  [ "$code" != 413 ] || [ "$want" = 413 ] || fail "$label: the $mib MiB $how POST to $path was refused with 413 although it is under the modelled server's limit" "$ctr"
  printf '%s' "$code" | grep -Eq "^($want)\$" \
    || fail "$label: the $mib MiB $how POST to $path answered [$code], want status matching $want (the modelled server's own refusal)" "$ctr"
  sleep 3
  after="$(count_http "$kind" "$ctr")" || fail "could not count http events after $label" "$ctr"
  [ "$((after - before))" = 1 ] || fail "$label: the $mib MiB $how POST to $path left $((after - before)) http events, want exactly 1" "$ctr"
  [ "$(docker inspect -f '{{.State.Running}}' "$ctr")" = true ] || fail "$label: the lure container stopped after the $mib MiB $how POST to $path" "$ctr"
  helper "curl -sS -o /dev/null -w '%{http_code}' --max-time 10 'http://$host/'" | grep -q '^200$' \
    || fail "$label: GET / no longer answers 200 after the $mib MiB $how POST to $path" "$ctr"
}

step "nas persona: a 32 MiB body (Content-Length and chunked) to /rpc.php and /index.html is nginx's 413, one alert each, canary up"
for path in /rpc.php /index.html; do
  for how in length chunked; do
    big_body "nas" "$E2E_CANARY" "$E2E_OPENCANARY" nas "$path" "$how" 413 32
  done
done
page413="$(helper "head -c 33554432 /dev/zero | tr '\\0' A > /tmp/b && curl -sS --max-time 60 -X POST --data-binary @/tmp/b 'http://$E2E_CANARY/index.html'; rm -f /tmp/b" 2>/dev/null || true)"
case "$page413" in *"413 Request Entity Too Large"*"nginx"*) ;; *) fail "the 413 body is not nginx's stock page: $page413" "$E2E_OPENCANARY" ;; esac
ok "4 oversized requests: 413 with nginx's stock page, one alert each, canary still serving"

step "nas persona: a 16 MiB body (under nginx's 25M limit) is taken like any other request: not 413, one alert each, canary up"
for path in /rpc.php /index.html; do
  for how in length chunked; do
    big_body "nas-16" "$E2E_CANARY" "$E2E_OPENCANARY" nas "$path" "$how" '[2-5][0-9][0-9]' 16
  done
done
ok "4 requests under the limit: answered, one alert each, canary still serving"

step "the login page loads no script OMV itself does not ship"
page="$(helper "curl -sS --max-time 10 'http://$E2E_CANARY/'")" || fail "could not fetch /" "$E2E_OPENCANARY"
case "$page" in *omv-login-shim*) fail "the page still loads omv-login-shim.js (a script OMV does not ship)" "$E2E_OPENCANARY" ;; esac
srcs="$(printf '%s' "$page" | grep -o '<script[^>]*' | grep -o 'src="[^"]*"' | sed 's/^src="//; s/"$//')"
[ -n "$srcs" ] || fail "the page has no <script src> at all"
bad_src="$(printf '%s\n' "$srcs" | grep -Ev '^(runtime|polyfills|main|scripts|vendor|styles)([.-][A-Za-z0-9]+)*\.js$' || true)"
[ -z "$bad_src" ] || fail "the page loads scripts that are not OMV's own bundles: $bad_src" "$E2E_OPENCANARY"
code="$(helper "curl -sS -o /dev/null -w '%{http_code}' --max-time 10 'http://$E2E_CANARY/omv-login-shim.js'")" || true
[ "$code" = 404 ] || fail "/omv-login-shim.js answers $code, want 404 (the shim is gone)" "$E2E_OPENCANARY"
ok "only OMV's own scripts; no shim"

step "the OMV licence texts and a NOTICE are in the image"
# Names for the builder: /usr/share/doc/omv-login-ui/{copyright,
# 3rdpartylicenses.txt,GPL-3.txt,OFL-1.1.txt,NOTICE}; NOTICE names the
# source package and the pinned sha256.
licences="$(docker run --rm --entrypoint /usr/bin/python3 "$E2E_OPENCANARY_IMAGE_REF" -c '
import os
d = "/usr/share/doc/omv-login-ui"
for n in ("copyright", "3rdpartylicenses.txt", "GPL-3.txt", "OFL-1.1.txt", "NOTICE"):
    p = os.path.join(d, n)
    print(n, os.path.getsize(p) if os.path.isfile(p) else "MISSING")
print(open(os.path.join(d, "NOTICE")).read() if os.path.isfile(os.path.join(d, "NOTICE")) else "")
')" || fail "could not read the licence directory from the image"
case "$licences" in *MISSING*) fail "licence files missing from the image: $(printf '%s' "$licences" | grep MISSING | tr '\n' ' ')" ;; esac
case "$licences" in *"50b4c8dd88eedf1cd9048251d0ef9cf9868733a6e6104480d8b0e50de318d57d"*"openmediavault"*|*"openmediavault"*"50b4c8dd88eedf1cd9048251d0ef9cf9868733a6e6104480d8b0e50de318d57d"*) ;; *) fail "NOTICE does not name the openmediavault package and its pinned sha256" ;; esac
ok "licence files and NOTICE present"

step "the GPL source archive is in the image, under the name the NOTICE gives"
src_name="openmediavault-a627dac7ad3a6f0240403755f0f7ed9d3968af90.tar.gz"
case "$licences" in *"$src_name"*) ;; *) fail "the NOTICE in the image does not name $src_name" ;; esac
size="$(docker run --rm --entrypoint /usr/bin/python3 "$E2E_OPENCANARY_IMAGE_REF" -c '
import os, sys
p = "/usr/share/doc/omv-login-ui/" + sys.argv[1]
print(os.path.getsize(p) if os.path.isfile(p) else "MISSING")
' "$src_name")" || fail "could not inspect the image for $src_name"
case "$size" in ''|MISSING|0) fail "/usr/share/doc/omv-login-ui/$src_name is not in the image ($size)" ;; esac
ok "$src_name is in the image ($size bytes) and named by the NOTICE"

step "the server persona conf renders"
conf="$(mktemp)"
docker exec "$E2E_BIRDCAGE" /birdcage persona render --persona server \
  --hostname e2e-server --address 192.0.2.20 >"$conf" \
  || fail "could not render the server persona" "$E2E_BIRDCAGE"
grep -q 'Ubuntu-3ubuntu13.20' "$conf" || fail "the rendered server conf has no Ubuntu ssh.version" "$E2E_BIRDCAGE"

step "OpenCanary starts with the rendered server conf, inside the compose network"
# OpenCanary posts every event to its webhook and refuses to start when
# nothing answers it, so this lure gets a sink that answers 202 (the stack's
# real agent listens only on the holder's loopback). The image's own Python
# is the sink; no other image is needed.
docker run -d --name "$SINK" --network "$E2E_NET" --entrypoint /usr/bin/python3 "$E2E_OPENCANARY_IMAGE_REF" -c '
import http.server
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        self.rfile.read(int(self.headers.get("Content-Length", 0)))
        self.send_response(202); self.send_header("Content-Length", "0"); self.end_headers()
    def log_message(self, *a): pass
http.server.HTTPServer(("0.0.0.0", 9919), H).serve_forever()
' >/dev/null || fail "could not start the webhook sink" "$SINK"
docker create --name "$SERVER" --network "$E2E_NET" --init -e "MOCKINGBIRD_LISTEN=$SINK:9919" \
  --sysctl net.ipv4.ip_unprivileged_port_start=0 \
  --cap-drop ALL --security-opt no-new-privileges --pids-limit 32 --memory 128m \
  "$E2E_OPENCANARY_IMAGE_REF" >/dev/null || fail "could not create the server persona container"
chmod 644 "$conf"
docker cp "$conf" "$SERVER:/etc/opencanaryd/opencanary.conf" \
  || fail "could not copy the rendered conf into the container" "$SERVER"
rm -f "$conf"
docker start "$SERVER" >/dev/null || fail "the server persona container did not start" "$SERVER"

step "the server persona greets as vsFTPd on 21"
poll 30 helper "nc -z -w 2 $SERVER 21" \
  || fail "nothing answered on $SERVER:21 after 30 attempts" "$SERVER"
got="$(banner "$SERVER" 21 'QUIT\r\n')"
[ "$got" = "220 (vsFTPd 3.0.5)" ] || fail "FTP greeting was [$got], want [220 (vsFTPd 3.0.5)]" "$SERVER"
ok "$got"

step "the server persona sends the Ubuntu OpenSSH version line on 22"
got="$(banner "$SERVER" 22 '')"
[ "$got" = "SSH-2.0-OpenSSH_9.6p1 Ubuntu-3ubuntu13.20" ] \
  || fail "SSH version line was [$got], want [SSH-2.0-OpenSSH_9.6p1 Ubuntu-3ubuntu13.20]" "$SERVER"
ok "$got"

step "the server persona's GET / answers 200 with its own page, no redirect"
code="$(helper "curl -sS -o /dev/null -w '%{http_code}' --max-time 10 'http://$SERVER/'")" || fail "could not fetch http://$SERVER/" "$SERVER"
[ "$code" = 200 ] || fail "GET / on the server persona answered $code, want 200" "$SERVER"
helper "curl -sS --max-time 10 'http://$SERVER/'" | grep -q 'Apache2 Ubuntu Default Page' \
  || fail "GET / on the server persona does not carry the Apache2 Ubuntu default page" "$SERVER"
ok "GET / is 200 with the Apache default page"

step "a visit to / and to /index.html on the server persona is still reported (#141)"
# The server lure's events go to a sink here, not to birdcage, so read what
# OpenCanary itself logged: an http logtype 3000 line (the login page GET)
# or 3003 (a redirect) for each path, from the helper.
for path in / /index.html; do
  helper "curl -sS -o /dev/null --max-time 10 'http://$SERVER$path'" || fail "GET $path could not be sent to $SERVER" "$SERVER"
  poll 15 sh -c "docker logs '$SERVER' 2>&1 | grep -E '\"logtype\": 300[03]' | grep -F '\"PATH\": \"$path\"' | grep -q ." \
    || fail "OpenCanary logged no http event for GET $path on the server persona" "$SERVER"
done
ok "both visits were logged by the server persona"

step "server persona: a 32 MiB body (Content-Length and chunked) to /rpc.php and /index.html gets Apache's normal reply for that path, one event, canary up"
# Apache 2.4.58's LimitRequestBody defaults to 1 GiB, so 32 MiB is no
# refusal: the reply is what a small POST to the same path gets.
for path in /rpc.php /index.html; do
  small="$(helper "curl -sS -o /dev/null -w '%{http_code}' --max-time 10 -X POST -d x=1 'http://$SERVER$path'")" || fail "could not POST a small body to $SERVER$path" "$SERVER"
  for how in length chunked; do
    big_body "server" "$SERVER" "$SERVER" server "$path" "$how" "$small" 32
  done
done
ok "4 requests: the same reply as a small POST, one event each, lure still serving"

step "the server persona serves redis on 6379"
poll 30 helper "nc -z -w 2 $SERVER 6379" \
  || fail "nothing answered on $SERVER:6379 (redis is on in the server persona)" "$SERVER"
ok "6379 answers"

step "the server persona has no listener on 23 or 3306"
for port in 23 3306; do
  closed "$SERVER" "$port" || fail "$SERVER:$port answers, but that lure is off in the server persona" "$SERVER"
done
ok "23 and 3306 are closed"

finish

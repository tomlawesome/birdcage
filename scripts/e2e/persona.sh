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

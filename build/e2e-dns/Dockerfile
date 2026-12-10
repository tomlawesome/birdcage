# A CI-only stand-in for the administrator's mail provider, for issue
# #80's DKIM leg: a real DNS server (unbound) that publishes one DKIM key
# for e2e.invalid and nothing else, and cmd/e2e-dkim-sign, which made
# that key at run time and signs the approval replies with it. birdcage
# is started with this container as its DNS server (Docker's --dns) so
# approval.Verify's net.LookupTXT asks a real server for the key rather
# than a function in a test. It never ships and is never anywhere near
# build/birdcage or build/mockingbird. scripts/e2e/mail-stack.sh builds
# and runs it, on demand, for scripts/e2e/mail.sh.
#
#     docker build -f build/e2e-dns/Dockerfile -t e2e-dns .
#
# ---------------------------------------------------------------------
# Versions, and how they were chosen
#
# alpine:3.25 is the base build/e2e-mail and build/e2e-smbclient use (CI's
# ALPINE_IMAGE). unbound is pinned to the exact version in that release's
# `main` repository, read with `apk policy unbound` in alpine:3.25 on
# 2026-12-08 (#204), BSD-3-Clause: owner, 2026-09-25, on #80 -- "the test
# DNS server is unbound (Alpine main, BSD-3-Clause)". No other apk package
# is added.
#
# 1.26.2 is past upstream's 1.26.1, so it carries all nine of 1.26.1's
# fixes, including the seven that 3.24's 1.25.2-r2 left open (the
# advisory recheck is on #80). The pin fails this build loudly once
# 1.26.2-r0 leaves the repository, which forces the bump -- a deliberate,
# visible change.
#
# The signer is built from this repository's own source with the Go
# toolchain image and only github.com/emersion/go-msgauth (approved, #54)
# beyond the standard library; it is copied in as one static binary.
#
# BASE_IMAGE and GO_IMAGE default to the plain Docker Hub tags for a
# workstation build; scripts/e2e/mail-stack.sh passes CI's
# image pins (refs #128, .gitlab-ci.yml's ALPINE_IMAGE and
# GOLANG_IMAGE) as build args.
ARG BASE_IMAGE=alpine:3.25
ARG GO_IMAGE=golang:1.27.4@sha256:5e8afd493a7124a8586e134d9b532731161d4b9becf9dee5a5956b107426f93d
FROM ${GO_IMAGE} AS signer
WORKDIR /src
# GOPRIVATE keeps the owner's modules (github.com/tomlawesome/gauntlet)
# off proxy.golang.org and sum.golang.org, as in every Go build stage
# here (ADR-0016 decision 1; scripts/go-fetch-guard.py, lint:ci). The
# signer never links gauntlet, and only `go build` fetches, so only what
# it uses is fetched.
ENV GOPRIVATE=github.com/tomlawesome/*
COPY go.mod go.sum ./
COPY cmd/e2e-dkim-sign/ ./cmd/e2e-dkim-sign/
RUN CGO_ENABLED=0 go build -trimpath -o /out/e2e-dkim-sign ./cmd/e2e-dkim-sign

FROM ${BASE_IMAGE}

RUN apk add --no-cache unbound=1.26.3-r0

COPY build/e2e-dns/unbound.conf /etc/unbound/unbound.conf
COPY build/e2e-dns/entrypoint.sh /entrypoint.sh
COPY --from=signer /out/e2e-dkim-sign /usr/local/bin/e2e-dkim-sign
RUN chmod 755 /entrypoint.sh

# 53/udp and 53/tcp on the container's own address, nothing else.
# Starts as root to bind port 53; unbound then drops to its own user.
EXPOSE 53/udp 53/tcp
ENTRYPOINT ["/entrypoint.sh"]

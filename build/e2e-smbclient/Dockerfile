# A CI-only image holding one thing: a real smbclient, so scripts/e2e/
# smb-lure.sh can drive the shipped SMB lure the way an intruder would.
#
#     docker build -f build/e2e-smbclient/Dockerfile -t e2e-smbclient .
#
# It is separate from build/e2e-samba (which is a whole Debian Samba
# *server*, built to prove the front half of #78's journey) for two
# reasons: this journey needs a client and not a second server, and the
# lure it points at deliberately ships no client tools -- fewer binaries
# in the one container built to be attacked. A Debian server image is
# about ten times the size of this for the one binary actually wanted.
#
# Never anywhere near build/smb-lure or build/mockingbird (ADR-0008). It
# is a client this harness runs, not part of any product image.
# BASE_IMAGE defaults to the plain Docker Hub tag for a workstation
# build; scripts/e2e/smb-lure-stack.sh passes CI's image pin
# (refs #128, .gitlab-ci.yml's ALPINE_IMAGE) as a build arg.
ARG BASE_IMAGE=alpine:3.25
FROM ${BASE_IMAGE}

# Pinned to the same Samba version build/smb-lure/Dockerfile pins its
# server to, from the same Alpine release, so the client and server in
# this journey are never a version apart -- and so a bump to one is a
# visible prompt to bump the other. Both read 4.23.15-r0 from Alpine
# 3.25's `main` (`apk policy`, 2026-12-22; Alpine dropped 4.23.14-r0).
RUN apk add --no-cache samba-client=4.23.15-r0

ENTRYPOINT ["smbclient"]

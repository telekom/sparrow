# SPDX-FileCopyrightText: 2025 Deutsche Telekom IT GmbH
#
# SPDX-License-Identifier: Apache-2.0

# Built through GoReleaser, which supplies linux/<arch>/sparrow in the build context.
# The prep stage only produces platform-independent files, so it runs natively
# instead of under emulation for each target platform.
FROM --platform=$BUILDPLATFORM alpine:3.25 AS prep

RUN apk add --no-cache ca-certificates
RUN adduser \
    --disabled-password \
    --shell "/sbin/nologin" \
    --no-create-home \
    --uid 65532 \
    sparrow


FROM scratch
ARG TARGETPLATFORM
COPY --from=prep /etc/passwd /etc/passwd
COPY --from=prep /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY ${TARGETPLATFORM}/sparrow ./

USER sparrow

ENTRYPOINT ["/sparrow", "run"]

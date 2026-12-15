# The release image: GoReleaser puts each platform's static binary at $TARGETPLATFORM/recon
# in the build context. distroless/static has CA certificates and time zone data, which the
# drivers need for TLS, and runs as a non-root user. Pinned by digest, like the workflows'
# actions; Dependabot can update it.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
ARG TARGETPLATFORM
COPY $TARGETPLATFORM/recon /usr/bin/recon
ENTRYPOINT ["/usr/bin/recon"]

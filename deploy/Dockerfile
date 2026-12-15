# Runtime-only image. The Go binary is built in CI (CGO disabled, linux/amd64)
# and shipped in the release tarball; the server needs no other runtime files.
FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2

RUN apk --no-cache add ca-certificates tzdata \
 && addgroup -g 1001 -S app && adduser -u 1001 -S app -G app

WORKDIR /app
COPY secret-santa-api /app/secret-santa-api
RUN chmod 0755 /app/secret-santa-api

USER app
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD wget --quiet --tries=1 --spider http://127.0.0.1:8080/api/health || exit 1

ENTRYPOINT ["/app/secret-santa-api"]

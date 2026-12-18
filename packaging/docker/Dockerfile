FROM golang:1.24-alpine AS builder

WORKDIR /src
COPY go.mod go.sum* ./
COPY cmd ./cmd
COPY internal ./internal

ARG COMMIT=docker
ARG BUILD_DATE=unknown

RUN CGO_ENABLED=0 go build \
    -ldflags="-s -w -X github.com/alexolivan/ffmpeg-gui-quorator/internal/version.Commit=${COMMIT} -X github.com/alexolivan/ffmpeg-gui-quorator/internal/version.BuildDate=${BUILD_DATE}" \
    -o /out/ffmpeg-gui-quorator ./cmd/ffmpeg-gui-quorator

FROM alpine:3.21

RUN apk add --no-cache ca-certificates wget \
    && addgroup -S quorator \
    && adduser -S -G quorator -s /sbin/nologin quorator \
    && mkdir -p /etc/ffmpeg-gui-quorator /var/lib/ffmpeg-gui-quorator /run/ffmpeg-gui-quorator \
    && chown -R quorator:quorator /etc/ffmpeg-gui-quorator /var/lib/ffmpeg-gui-quorator /run/ffmpeg-gui-quorator

COPY --from=builder /out/ffmpeg-gui-quorator /usr/local/bin/ffmpeg-gui-quorator

USER quorator
VOLUME ["/etc/ffmpeg-gui-quorator", "/var/lib/ffmpeg-gui-quorator"]
EXPOSE 9443

HEALTHCHECK --interval=15s --timeout=3s --start-period=5s --retries=3 \
    CMD wget --no-check-certificate -qO- https://127.0.0.1:9443/healthz || wget -qO- http://127.0.0.1:9443/healthz || exit 1

ENTRYPOINT ["/usr/local/bin/ffmpeg-gui-quorator"]
CMD ["serve", "--data-dir", "/var/lib/ffmpeg-gui-quorator", "--control-socket", "/run/ffmpeg-gui-quorator/ctl.sock"]

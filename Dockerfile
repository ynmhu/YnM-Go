# ╔══════════════════════════════════════════════════════════
# ║                      YnM-Go IRC Bot
# ║        Modern, többhálózatos IRC-bot Go nyelven
# ╠══════════════════════════════════════════════════════════
# ║  Szerzői jog © 2025–2026 Márkus (markus@ynm.hu)
# ║
# ║  🌐 https://ynm.hu        – YnM főoldal
# ║  🤖 https://ynm-go.ynm.hu – Bot oldala és dokumentáció
# ║  🐳 https://bot.ynm.hu    – Docker verzió panelje
# ║  🧪 https://demo.ynm.hu   – Online demo
# ║  📊 https://uptime.ynm.hu – Bot uptime rangsor
# ║  💬 https://forum.ynm.hu  – Hivatalos fórum
# ║  🗂️ https://git.ynm.hu/markus/YnM-Go – Forráskód
# ║
# ║  Az YnM-Go rendszert Márkus építette és irányítja,
# ║  AI-asszisztens segítségével. Ember áll a rendszer mögött.
# ║
# ║  Minden jog fenntartva. A kód Márkus tulajdona;
# ║  terjesztése vagy módosítása csak a szerző írásos
# ║  engedélyével engedélyezett.
# ╚══════════════════════════════════════════════════════════

FROM golang:1.26-alpine AS builder
RUN apk add --no-cache git gcc musl-dev sqlite-dev
WORKDIR /app

COPY go.mod go.sum ./

# modul cache + letöltés cache
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .

# build cache + modul cache
RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg/mod \
    CGO_ENABLED=1 GOOS=linux go build -o YnM-Go -ldflags="-s -w" .

# -------------------------------------------------------------

FROM alpine:3.18
LABEL org.opencontainers.image.source=https://github.com/ynmhu/ynm-go
RUN apk add --no-cache git gcc  musl-dev ca-certificates tzdata sqlite su-exec gawk
WORKDIR /app

COPY --from=builder /app/YnM-Go /app/YnM-Go

RUN mkdir -p /app/data /app/logs && \
    chmod -R 755 /app /app/data /app/logs

# Config template-ek bemásolása
COPY YnMConfig/ /app/YnMConfig.dist/

# Példa fájlok átnevezése + EDIT jelző hozzáadása
RUN set -eux; \
    cd /app/YnMConfig.dist; \
    find . -maxdepth 1 -type f -name "*.yaml" ! -name "example-*.yaml" -delete; \
    for f in example-*.yaml; do \
      [ -e "$f" ] || continue; \
      mv "$f" "${f#example-}"; \
    done; \
    true

# -------------------------------------------------------------
# ENTRYPOINT SCRIPT (repo-ból bemásolva)
# -------------------------------------------------------------
COPY entrypoint.sh /app/entrypoint.sh
RUN chmod +x /app/entrypoint.sh

# -------------------------------------------------------------
EXPOSE 2525
VOLUME ["/app/YnMConfig", "/app/data", "/app/logs"]
ENTRYPOINT ["/app/entrypoint.sh"]

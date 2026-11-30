# Stage 1: Build binary
FROM golang:alpine AS builder

WORKDIR /app

# Install git and build dependencies
RUN apk add --no-cache git ca-certificates

# Cache dependencies
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build statically linked binary
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s" -o vvinamp-server main.go

# City lookup for visit stats: DB-IP City Lite (CC BY 4.0, https://db-ip.com), published monthly. Falls back to last
# month's file early in a month; if both downloads fail the server still runs, just without cities.
RUN mkdir -p /app/geo && cd /app/geo && \
    y=$(date +%Y) && m=$(date +%m) && \
    pm=$(expr $m - 1) && py=$y && if [ "$pm" -eq 0 ]; then pm=12; py=$(expr $y - 1); fi && pm=$(printf %02d $pm) && \
    (wget -qO db.gz "https://download.db-ip.com/free/dbip-city-lite-$y-$m.mmdb.gz" || \
     wget -qO db.gz "https://download.db-ip.com/free/dbip-city-lite-$py-$pm.mmdb.gz") && \
    gunzip -c db.gz > dbip-city-lite.mmdb && rm db.gz || echo "geo database download failed; cities will be empty"

# Stage 2: Runtime container
FROM alpine:latest

WORKDIR /app

# Install runtime dependencies (ffmpeg, yt-dlp, nodejs for challenge solving, ca-certificates, tzdata)
RUN apk add --no-cache ffmpeg yt-dlp nodejs ca-certificates tzdata

# Set default media storage paths
RUN mkdir -p /app/media/downloads /app/media/hls

# Copy compiled binary from builder
COPY --from=builder /app/vvinamp-server /app/vvinamp-server
COPY --from=builder /app/geo /app/geo

# Environment defaults
ENV PORT=8080 \
    GIN_MODE=release \
    FFMPEG_PATH=/usr/bin/ffmpeg \
    YT_DLP_PATH=/usr/bin/yt-dlp \
    STORAGE_PATH=/app/media/downloads

EXPOSE 8080

CMD ["/app/vvinamp-server"]

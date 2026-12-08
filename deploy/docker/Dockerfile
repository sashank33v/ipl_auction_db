# syntax=docker/dockerfile:1
# Match the project's go.mod; change only after a full dependency/security review.
FROM golang:1.26.11-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY backend/cmd ./backend/cmd
COPY backend/internal ./backend/internal
RUN CGO_ENABLED=0 go build -trimpath -o /out/core ./backend/cmd/server && \
    CGO_ENABLED=0 go build -trimpath -o /out/discord ./backend/cmd/discord6i && \
    CGO_ENABLED=0 go build -trimpath -o /out/ai ./backend/cmd/arenaai && \
    CGO_ENABLED=0 go build -trimpath -o /out/authmigrate ./backend/cmd/authmigrate

FROM alpine:3.23 AS backend
RUN apk upgrade --no-cache && apk add --no-cache ca-certificates tzdata && \
    addgroup -S -g 10001 arena && adduser -S -D -H -u 10001 -G arena arena && \
    mkdir -p /app /app/backend/assets/discord6i /app/backend/assets/players && \
    touch /app/.env && chown -R arena:arena /app
COPY --from=build /out/ /usr/local/bin/
WORKDIR /app
USER 10001:10001
ENV HOME=/app
CMD ["/usr/local/bin/core"]

FROM nginx:stable-alpine AS gateway
RUN apk upgrade --no-cache
RUN rm -rf /usr/share/nginx/html/* /etc/nginx/conf.d/default.conf
COPY frontend-arena/index.html frontend-arena/*.css /usr/share/nginx/html/
COPY frontend-arena/src/ /usr/share/nginx/html/src/
COPY frontend-arena/pages/ /usr/share/nginx/html/pages/
COPY frontend-arena/assets/ /usr/share/nginx/html/assets/
# Production-style same-origin API/WS URL, only inside the image.
# Fail if the known config contract changes instead of silently serving localhost URLs.
RUN grep -Fq "export const API_ORIGIN = 'http://localhost:8888';" /usr/share/nginx/html/src/config.js && \
    sed -i "s|export const API_ORIGIN = 'http://localhost:8888';|export const API_ORIGIN = window.location.origin;|" /usr/share/nginx/html/src/config.js
COPY deploy/docker/nginx.conf /etc/nginx/conf.d/arena.conf
EXPOSE 8080

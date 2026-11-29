FROM node:24-alpine AS web-builder
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY tsconfig.json vite.config.ts index.html ./
COPY public ./public
COPY src ./src
RUN npm run build

FROM golang:1.26-alpine AS server-builder
WORKDIR /app/server
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/hotel-booking .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates && adduser -S -D -H hotel
COPY --from=server-builder /out/hotel-booking /usr/local/bin/hotel-booking
COPY --from=web-builder /app/dist /srv/dist
USER hotel
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/hotel-booking"]
CMD ["-listen", "0.0.0.0:8080", "-allow-http", "-static", "/srv/dist"]

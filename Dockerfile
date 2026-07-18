# --- Build stage -------------------------------------------------------
# Multi-stage build: compile in a full Go image, ship a tiny runtime image.
FROM golang:1.26-alpine AS build

WORKDIR /src

# Download dependencies first so this layer is cached until go.mod changes.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# CGO off → static binary that runs in a minimal image. Migrations are
# embedded in the binary (go:embed), so nothing else needs copying.
RUN CGO_ENABLED=0 go build -o /bin/api ./cmd/api

# --- Runtime stage ------------------------------------------------------
FROM alpine:3.21

RUN adduser -D -u 10001 app
USER app

COPY --from=build /bin/api /bin/api

EXPOSE 8080
ENTRYPOINT ["/bin/api"]

FROM golang:1.23-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /netbox-sync ./cmd/netbox-sync

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /netbox-sync /netbox-sync
USER nonroot:nonroot
ENTRYPOINT ["/netbox-sync"]

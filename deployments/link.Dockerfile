FROM golang:1.23-alpine AS builder
WORKDIR /src
RUN apk add --no-cache git
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/link ./cmd/link

FROM alpine:3.20
WORKDIR /app
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /out/link /app/link
COPY configs/link.yaml /app/configs/link.yaml
COPY configs/link.docker.yaml /app/configs/link.docker.yaml
EXPOSE 9002
ENTRYPOINT ["/app/link"]
CMD ["-config", "/app/configs/link.yaml"]

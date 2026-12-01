FROM golang:1.23-alpine AS builder
WORKDIR /src
RUN apk add --no-cache git
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/user ./cmd/user

FROM alpine:3.20
WORKDIR /app
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /out/user /app/user
COPY configs/user.yaml /app/configs/user.yaml
COPY configs/user.docker.yaml /app/configs/user.docker.yaml
EXPOSE 9001
ENTRYPOINT ["/app/user"]
CMD ["-config", "/app/configs/user.yaml"]

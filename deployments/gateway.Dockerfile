# 多阶段构建：编译期用 golang 镜像，运行期只保留二进制，镜像更小、攻击面更低。
FROM golang:1.23-alpine AS builder
WORKDIR /src
RUN apk add --no-cache git
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/gateway ./cmd/gateway

FROM alpine:3.20
WORKDIR /app
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /out/gateway /app/gateway
COPY configs/gateway.yaml /app/configs/gateway.yaml
COPY configs/gateway.docker.yaml /app/configs/gateway.docker.yaml
EXPOSE 8080
ENTRYPOINT ["/app/gateway"]
CMD ["-config", "/app/configs/gateway.yaml"]

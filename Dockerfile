# 构建阶段
FROM golang:1.21-alpine AS builder
ENV GOPROXY=https://goproxy.cn,direct
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o gssh .

# 运行阶段
FROM alpine:latest
RUN apk add --no-cache openssh-client
WORKDIR /app
COPY --from=builder /build/gssh .
RUN mkdir -p /root/.gssh
VOLUME /root/.gssh
EXPOSE 8422
ENTRYPOINT ["./gssh", "daemon", "start", "--port", "8422"]

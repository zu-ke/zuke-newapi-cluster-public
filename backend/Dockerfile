# 基础镜像与模块代理均可通过构建参数替换（国内环境可指向加速源）
ARG GO_IMAGE=golang:1.26-alpine
ARG RUNTIME_IMAGE=alpine:3.20

# ---------- 构建阶段 ----------
FROM ${GO_IMAGE} AS builder
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /src
RUN apk add --no-cache git ca-certificates
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/lb-manager .

# ---------- 运行阶段 ----------
FROM ${RUNTIME_IMAGE}
RUN apk add --no-cache ca-certificates tzdata openssh-client docker-cli && \
    adduser -D -u 10001 app
WORKDIR /app
COPY --from=builder /out/lb-manager /app/lb-manager
USER app
EXPOSE 8080 8081 8082
HEALTHCHECK --interval=10s --timeout=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/health || exit 1
ENTRYPOINT ["/app/lb-manager"]

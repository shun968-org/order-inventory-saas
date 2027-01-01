# syntax=docker/dockerfile:1

# ビルド用のステージ。ベースイメージはタグではなくダイジェストで固定する。
# 更新するときは、新しいダイジェストに差し替えて再ビルドする。
FROM golang:1.27-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
# CGO を無効にして、OS のライブラリに依存しない静的バイナリを作る。
# API と、メール通知を送るコマンド(cmd/notify)の両方をビルドする。
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/notify ./cmd/notify

# 実行用のステージ。distroless の静的バイナリ用イメージを使う。
# シェルもパッケージマネージャーも入っておらず、パッチを当てる対象が少ない。
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab

COPY --from=build /out/api /api
COPY --from=build /out/notify /notify

USER nonroot:nonroot
EXPOSE 8080

# 既定は API を起動する。通知のコマンドは compose から command: ["/notify"] で実行する。
CMD ["/api"]

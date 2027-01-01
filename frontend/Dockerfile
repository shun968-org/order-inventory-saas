# React の SPA をビルドし、nginx で配るマルチステージのイメージ。

FROM node:26-alpine AS build
WORKDIR /app

# 依存を先に入れてレイヤーを分ける。
COPY package.json package-lock.json ./
RUN npm ci

COPY . .
RUN npm run build

FROM nginx:1.31-alpine
# 8080 番で待ち受け、SPA のフォールバックと /healthz を返す設定。
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist /usr/share/nginx/html

EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s \
  CMD wget -qO- http://127.0.0.1:8080/healthz > /dev/null || exit 1

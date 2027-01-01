FROM node:26-alpine AS page
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
COPY internal/text/ /src/internal/text/
RUN npm run build

FROM golang:1.26.12-alpine AS program
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY --from=page /src/internal/web/page/ internal/web/page/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /cairn ./cmd/cairn && mkdir /data

FROM alpine:3
RUN apk add --no-cache ca-certificates tzdata
COPY --from=program /cairn /usr/local/bin/cairn
COPY --from=program --chown=1000:1000 /data /data
USER 1000:1000
ENV CAIRN_HOME=/data
VOLUME /data
ENTRYPOINT ["cairn"]
CMD ["serve"]

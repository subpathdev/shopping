FROM golang:1.27.4-alpine AS build
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# SQLite is pure Go (modernc), the time zone data is compiled in: no cgo, no
# system files needed at run time.
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /shopping ./cmd/shopping

FROM alpine:3.23
RUN adduser -D -H -u 65532 -g "" shopping \
	&& install -d -o 65532 -g 65532 /data
COPY --from=build /shopping /shopping
USER 65532:65532
ENV DATA_DIR=/data
# 8080: HTTP API and web app, 8081: MCP. The database is /data/shopping.db.
EXPOSE 8080 8081
VOLUME /data
HEALTHCHECK --interval=30s --timeout=3s CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/shopping"]
CMD ["serve"]

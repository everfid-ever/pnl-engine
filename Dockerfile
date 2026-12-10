FROM golang:1.25.5-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/pnl-engine ./cmd/pnl-engine \
 && CGO_ENABLED=0 go build -trimpath -o /out/pnl-db ./cmd/pnl-db \
 && CGO_ENABLED=0 go build -trimpath -o /out/pnl-cli ./cmd/pnl-cli

FROM alpine:3.23.0
WORKDIR /app
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/ ./
COPY config/rules.json ./config/rules.json
COPY testdata/csv/ ./testdata/csv/
USER 65532:65532
ENV PNL_ADDR=0.0.0.0:8080 PNL_RULES_FILE=/app/config/rules.json
EXPOSE 8080
ENTRYPOINT ["/app/pnl-engine"]

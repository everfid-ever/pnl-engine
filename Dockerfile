FROM golang:1.25.5-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/pnl-engine . \
 && CGO_ENABLED=0 go build -trimpath -o /out/pnl-consumer ./cmd/pnl-consumer \
 && CGO_ENABLED=0 go build -trimpath -o /out/pnl-db ./cmd/pnl-db \
 && CGO_ENABLED=0 go build -trimpath -o /out/pnl-cli ./cmd/pnl-cli

FROM alpine:3.23.0
WORKDIR /app
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/ ./
COPY etc/rules.json ./etc/rules.json
RUN mkdir /app/batch && chown 65532:65532 /app/batch
USER 65532:65532
ENV PNL_ADDR=0.0.0.0:8080 PNL_RULES_FILE=/app/etc/rules.json
EXPOSE 8080
ENTRYPOINT ["/app/pnl-engine"]

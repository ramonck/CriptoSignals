# Crypto Signals Bot

A multi‑asset crypto signals bot written in Go, producing a single static binary with SQLite storage, an embedded dark‑cinematic web frontend, and Docker support.

## Features

- **Strategy**: IMACD_LB (LazyBear) on 30‑min candles, with QQE exit logic.
- **Data source**: Binance public REST + WebSocket klines (fapi), no API keys required.
- **Storage**: SQLite via pure‑Go driver (`modernc.org/sqlite`).
- **Binary**: Single static executable (`cryptosignals`).
- **Web UI**: Read‑only, dark, mobile‑first, shows per‑symbol cards, history, stats, and live SSE updates.
- **API**: `GET /api_signals`, `GET /api_history?symbol=…`, `GET /sse?symbol=…`, `GET /healthz`.
- **Config**: YAML/ENV (symbol list, port).
- **OPS**: Structured logs, graceful shutdown, `/healthz`.

## Quick start (local Go)

```bash
# 1️⃣ Clone / cd into the repo
git clone <repo-url>
cd cryptosignals

# 2️⃣ Install dependencies
go mod tidy   # fetches modernc.org/sqlite & gorilla/websocket

# 3️⃣ Build the binary
go build -o cryptosignals ./...

# 4️⃣ Run (default port 8080)
./cryptosignals
```

Open `http://localhost:8080` in your browser.

### Environment variables

| Variable | Default | Description |
|----------|---------|-------------|
| `SYMBOLS` | `BTCUSDT,ETHUSDT,SOLUSDT,BNBUSDT,XRPUSDT,DOGEUSDT,ADAUSDT,LINKUSDT,AVAXUSDT,LTCUSDT` | Comma‑separated list of USDT‑m perpetual symbols the bot watches. |
| `PORT` | `8080` | TCP port for the HTTP/SSE server. |
| `DB_PATH` | `./signals.db` | Path to the SQLite file that stores events. |

## Docker

### Dockerfile

```dockerfile
FROM golang:1.22-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY *.go ./
RUN go build -o cryptosignals .

FROM alpine:3.19
RUN addgroup -S appgroup && adduser -S appuser -G appgroup

WORKDIR /app
COPY --from=builder /src/cryptosignals /app/cryptosignals
COPY signals.db ./signals.db  # optional persistent DB

USER appuser

EXPOSE 8080
ENTRYPOINT ["/app/cryptosignals"]
```

### docker‑compose.yml

```yaml
version: "3.9"
services:
  cryptosignals:
    build: .
    ports:
      - "8080:8080"
    environment:
      - SYMBOLS=BTCUSDT,ETHUSDT,SOLUSDT,BNBUSDT,XRPUSDT,DOGEUSDT,ADAUSDT,LINKUSDT,AVAXUSDT,LTCUSDT
      - DB_PATH=/app/signals.db
    volumes:
      - ./signals.db:/app/signals.db:ro  # persist signals across restarts
```

Run:

```bash
docker compose up --build
```

The UI will be at `http://localhost:8080`.

## How the bot works

1. **Warm‑up** – On first run (or restart) the background goroutine downloads ≥ 300 historical 30 min klines per symbol from Binance (REST) and feeds them through `SymbolState.ProcessCandle`.  
2. **State machine** – Per‑symbol state (FLAT / LONG / SHORT) is persisted in SQLite. On restart the saved events are loaded, ensuring **no duplicate calls** for events that happened while offline.  
3. **Live candle feed** – In production connect to the Binance WebSocket (`wss://stream.binance.com:9443/ws/<symbol>@kline_30m`) and push each closed candle into `ProcessCandle`. The logic then:  
   * Updates ZLEMA (34), SMMA (34) for upper/lower.  
   * Computes `md`, `signal = SMA(md,9)`, `hist = md – signal`.  
   * Detects a crossing → **LONG** or **SHORT** (or a **flip** if the opposite side is open).  
   * Checks the two exit conditions (flatten / QQE) and records an `Exit` event with reason and realised %.  
4. **API & UI** – The HTTP server exposes current state, indicator values, and history. The frontend shows a card per symbol (LONG/SHORT/FLAT, entry price, entry time in *America/Sao_Paulo* and UTC, unrealised %, time‑in‑trade, last event). History, stats, and live SSE updates are also provided.

## TODO / next steps

- Real Binance WS integration (replace stub in `main.go`).
- Full QQE exit logic (orange/blue crossover).
- Flattening exit detection.
- Stats endpoint (`/stats`) and proper unrealised % calculation.
- Graceful shutdown / signal handling.
- Unit tests for indicators and integration test with a fixed BTCUSDT dataset.

## License

MIT (or whatever you prefer).
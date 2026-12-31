// +build ignore

package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"cryptosignals"
)

// config holds the bot configuration.
type config struct {
	Symbols   []string
	Port      int
	Timeframe string // e.g. "30m"
}

// loadConfig reads environment variables.
func loadConfig() *config {
	symbols := os.Getenv("SYMBOLS")
	if symbols == "" {
		symbols = "BTCUSDT,ETHUSDT,SOLUSDT,BNBUSDT,XRPUSDT,DOGEUSDT,ADAUSDT,LINKUSDT,AVAXUSDT,LTCUSDT"
	}
	symList := strings.Split(symbols, ",")
	port := 8080
	if p := os.Getenv("PORT"); p != "" {
		var pi int
		fmt.Sscanf(p, "%d", &pi)
		port = pi
	}
	return &config{
		Symbols:   symList,
		Port:      port,
		Timeframe: "30m",
	}
}

// symbolMap maps symbol name to *cryptosignals.SymbolState.
var symbolMap = make(map[string]*cryptosignals.SymbolState)

// db is the global SQLite connection.
var sqlDB *cryptosignals.DB

// initDB opens (or creates) the SQLite file and runs migrations.
func initDB(path string) error {
	var err error
	sqlDB, err = cryptosignals.NewDB(path)
	if err != nil {
		return fmt.Errorf("failed to init db: %w", err)
	}
	// Pre‑seed states for each symbol
	cfg := loadConfig()
	for _, sym := range cfg.Symbols {
		symbolMap[sym] = cryptosignals.NewSymbolState()
		// Optionally load history from DB to avoid duplicate calls on restart
		evts, err := sqlDB.LoadHistory(sym)
		if err != nil && err != sql.ErrNoRows {
			log.Printf("warning: load history for %s: %v", sym, err)
		}
		// For now just log; replay will happen later.
		log.Printf("initialized symbol %s with %d persisted events", sym, len(evts))
	}
	return nil
}

// healthz handler.
func healthz(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok"))
}

// apiSignals returns current state + indicator values for all symbols.
func apiSignals(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	type signalInfo struct {
		Symbol      string  `json:"symbol"`
		Side        string  `json:"side"`
		EntryPrice  float64 `json:"entry_price"`
		EntryTime   int64   `json:"entry_time"`
		UnrealizedPct float64 `json:"unrealized_pct"`
		TimeInTrade string  `json:"time_in_trade"`
		LastEvent   string  `json:"last_event"`
		MD          float64 `json:"md"`
		Signal      float64 `json:"signal"`
		Hist        float64 `json:"hist"`
		QQEOrange   float64 `json:"qqe_orange"`
		QQEBlue     float64 `json:"qqe_blue"`
	}
	var infos []signalInfo
	for _, sym := range loadConfig().Symbols {
		s := symbolMap[sym]
		if s == nil {
			continue
		}
		s.mu.Lock()
		unr := 0.0
		var sideStr string
		switch s.Side {
		case cryptosignals.SideLONG:
			sideStr = "LONG"
			unr = 0 // placeholder; compute from current price later
		case cryptosignals.SideSHORT:
			sideStr = "SHORT"
			unr = 0
		default:
			sideStr = "FLAT"
		}
		info := signalInfo{
			Symbol:      sym,
			Side:        sideStr,
			EntryPrice:  s.EntryPrice,
			EntryTime:   s.EntryTime,
			UnrealizedPct: unr,
			TimeInTrade: "0", // placeholder
			LastEvent:   "none",
			MD:          s.MD,
			Signal:      s.Signal,
			Hist:        s.LastHist,
			QQEOrange:   0,
			QQEBlue:     0,
		}
		s.mu.Unlock()
		infos = append(infos, info)
	}
	json.NewEncoder(w).Encode(infos)
}

// apiHistory returns history for a given symbol.
func apiHistory(w http.ResponseWriter, r *http.Request) {
	sym := r.URL.Query().Get("symbol")
	if sym == "" {
		http.Error(w, "missing symbol", http.StatusBadRequest)
		return
	}
	s := symbolMap[sym]
	if s == nil {
		http.Error(w, "symbol not found", http.StatusNotFound)
		return
	}
	s.mu.Lock()
	evts, err := sqlDB.LoadHistory(sym)
	s.mu.Unlock()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	// limit to last 50 for brevity
	max := 50
	if len(evts) < max {
		max = len(evts)
	}
	start := len(evts) - max
	if start < 0 {
		start = 0
	}
	for i := start; i < len(evts); i++ {
		if err := enc.Encode(&evts[i]); err != nil {
			log.Printf("encode error: %v", err)
			return
		}
	}
}

// SSE handler for live updates (simple text events).
func sseHandler(w http.ResponseWriter, r *http.Request) {
	sym := r.URL.Query().Get("symbol")
	if sym == "" {
		http.Error(w, "missing symbol", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}
	// Send initial state placeholder
	fmt.Fprintf(w, "data: %s\n\n", "initial state")
	flusher.Flush()
	// Keep connection alive; in a real app you'd push via a broadcaster.
	// For now just hold the connection with periodic pings.
	for {
		time.Sleep(15 * time.Second)
		fmt.Fprintf(w, "data: ping\n\n")
		flusher.Flush()
	}
}

// root serves a simple HTML page (inline).
func rootHandler(w http.ResponseWriter, r *http.Request) {
	html := `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<title>Crypto Signals</title>
<style>
	body{margin:0;background:#0d0d0d;color:#e0e0e0;font-family:Arial,sans-serif;}
	.card{border:1px solid #1e1e1e;border-radius:8px;padding:12px;margin:8px;background:#161616;}}
	.card h3{margin:0 0 4px 0;color:#00d4aa;}
	.side-long{color:#00d4aa;}
	.side-short{color:#ff6b6b;}
	.side-flat{color:#888888;}
	table{width:100%;border-collapse:collapse;margin-top:8px;}
	td,th{border:1px solid #333;padding:4px;text-align:left;}
</style>
</head>
<body>
<div id="root"></div>
<script>
async function fetchSignals(){const r=await fetch('/api_signals');const data=await r.json();const root=document.getElementById('root');root.innerHTML='';data.forEach(d=>{const sd=(d.side==='LONG')?'long':(d.side==='SHORT')?'short':'flat';const sideCls='side-'+sd;root.innerHTML+=`<div class="card"><h3>${d.symbol}</h3><p class="${sideCls}">${sd}</p><p>Entry: ${d.entry_price}</p><p>Unrealized: ${d.unrealized_pct}%</p><p>Last event: ${d.last_event}</p></div>`});}`
	setInterval(fetchSignals,15000);
	fetchSignals();
</script>
</body></html>`
	w.Header().Set("Content-Type", "text/html")
	w.Write([]byte(html))
}

// Serve static HTML at / (and /index.html)
func main() {
	cfg := loadConfig()
	log.Printf("starting bot with symbols %v on port %d", cfg.Symbols, cfg.Port)

	// Init DB
	dbPath := "./signals.db"
	if err := initDB(dbPath); err != nil {
		log.Fatal(err)
	}
	defer sqlDB.Close()

	// -----------------------------------------------------------------
	// Web routes
	// -----------------------------------------------------------------
	mux := http.NewServeMux()

	mux.HandleFunc("/", rootHandler)
	mux.HandleFunc("/api_signals", apiSignals)
	mux.HandleFunc("/api_history", apiHistory)
	mux.HandleFunc("/sse", sseHandler)
	mux.HandleFunc("/healthz", healthz)

	// -----------------------------------------------------------------
	// Background: replay historical candles for each symbol.
	// -----------------------------------------------------------------
	go func() {
		log.Println("background: starting historical replay (stub)")
		// For demonstration, generate a few dummy candles and process them.
		for _, sym := range cfg.Symbols {
			// Process a few dummy candles
			for i := 0; i < 5; i++ {
				now := time.Now().Add(-time.Duration(i*30) * time.Minute)
				c := cryptosignals.Candle{
					OpenTime:   now,
					CloseTime:  now.Add(30 * time.Minute),
					Open:       20000 + i*100,
					High:       20100 + i*100,
					Low:        19900 + i*100,
					Close:      20050 + i*100,
					Volume:     1000,
				}
				// process
				evts := symbolMap[sym].ProcessCandle(c)
				for _, ev := range evts {
					if err := sqlDB.SaveEvent(sym, ev); err != nil {
						log.Printf("save event error: %v", err)
					}
				}
				log.Printf("processed candle %d for %s, events: %d", i, sym, len(evts))
			}
		}
		log.Println("background: replay finished (stub)")
	}()

	// -----------------------------------------------------------------
	// Start HTTP server
	// -----------------------------------------------------------------
	addr := fmt.Sprintf(":%d", cfg.Port)
	log.Printf("listening on %s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}

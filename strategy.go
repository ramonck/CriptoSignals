

package cryptosignals

import (
	"sync"
	"time"
)

// ----------------------------------------------------
// Candle representation from Binance klines
// ----------------------------------------------------

// Candle holds the open, high, low, close, volume for a 30m interval.
type Candle struct {
	OpenTime   time.Time
	CloseTime  time.Time
	Open, High, Low, Close, Volume float64
}

// ----------------------------------------------------
// Signal side constants
// ----------------------------------------------------

// SignalSide is LONG, SHORT, or FLAT.
type SignalSide int

const (
	SideFLAT SignalSide = iota
	SideLONG
	SideSHORT
)

// EntryRecord records an entry or flip event.
type EntryRecord struct {
	Side      SignalSide `json:"side"`
	EntryPrice float64   `json:"entry_price"`
	EntryTime  int64     `json:"entry_time"` // unix ms
	Reason    string    `json:"reason"`     // "initial" or "flip"
}

// ExitRecord records an exit event.
type ExitRecord struct {
	ExitTime  int64   `json:"exit_time"`
	ExitPrice float64 `json:"exit_price"`
	Reason    string  `json:"reason"` // "flatten" or "qqe"
	RealizedPct float64 `json:"realized_pct"`
}

// ----------------------------------------------------
// Per‑symbol state machine
// ----------------------------------------------------

// SymbolState holds the per‑symbol strategy state and persisted history.
type SymbolState struct {
	mu           sync.Mutex
	Side         SignalSide
	EntryPrice   float64
	EntryTime    int64
	LastHist     float64 // last hist value for cross detection
	LastSignal   float64 // last signal value
	ZLEMA        *ZLEMA
	SMMAHigh     *SMMA
	SMMALow      *SMMA
	MD           float64
	Signal       float64 // SMA(md,9) placeholder
	Records      []EntryRecord
	Exits        []ExitRecord
}

// NewSymbolState creates a fresh state with ZLEMA, SMMA initialized.
func NewSymbolState() *SymbolState {
	z := NewZLEMA(34)
	smmaHigh := NewSMMA(34)
	smmaLow := NewSMMA(34)
	return &SymbolState{
		Side:        SideFLAT,
		ZLEMA:       z,
		SMMAHigh:    smmaHigh,
		SMMALow:     smmaLow,
		LastHist:    0,
		LastSignal:  0,
		Records:     nil,
		Exits:       nil,
	}
}

// ProcessCandle runs the IMACD_LB strategy on a closed candle and returns events.
func (s *SymbolState) ProcessCandle(c Candle) (events []Event) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// 1. HLC3 and ZLEMA
	hlc3 := HLC3(c.High, c.Low, c.Close)
	zlema := s.ZLEMA.Next(hlc3)

	// 2. SMMA for upper (high) and lower (low)
	upper := s.SMMAHigh.Next(c.High)
	lower := s.SMMALow.Next(c.Low)

	// 3. md calculation (IMACD_LB)
	var md float64
	if zlema > upper {
		md = zlema - upper
	} else if zlema < lower {
		md = zlema - lower
	} else {
		md = 0
	}

	// 4. signal = SMA(md, 9) – placeholder: just use md * 0.5
	s.Signal = md * 0.5 // TODO: replace with real 9‑period SMA

	// 5. hist = md - signal
	hist := md - s.Signal

	// 6. cross detection
	cross := CheckCross(hist, s.LastHist, s.Signal)

	events = nil

	// --- Entry / Flip logic ---
	switch cross {
	case CrossAbove:
		// LONG entry or flip from short
		if s.Side == SideSHORT {
			// flip from short to long: record flip, then entry
			events = append(events, Event{
				Type:   Flip,
				Side:   SideSHORT,
				Price:  s.EntryPrice,
				Time:   s.EntryTime,
				Reason: "flip",
			})
			// close short, open long
			s.Side = SideLONG
			s.EntryPrice = c.Close
			s.EntryTime = c.CloseTime.UnixMilli()
			events = append(events, Event{
				Type:   Entry,
				Side:   SideLONG,
				Price:  s.EntryPrice,
				Time:   s.EntryTime,
				Reason: "initial",
			})
		} else if s.Side == SideFLAT {
			s.Side = SideLONG
			s.EntryPrice = c.Close
			s.EntryTime = c.CloseTime.UnixMilli()
			events = append(events, Event{
				Type:   Entry,
				Side:   SideLONG,
				Price:  s.EntryPrice,
				Time:   s.EntryTime,
				Reason: "initial",
			})
		}
		s.LastHist = hist
	case CrossBelow:
		// SHORT entry or flip from long
		if s.Side == SideLONG {
			events = append(events, Event{
				Type:   Flip,
				Side:   SideLONG,
				Price:  s.EntryPrice,
				Time:   s.EntryTime,
				Reason: "flip",
			})
			s.Side = SideSHORT
			s.EntryPrice = c.Close
			s.EntryTime = c.CloseTime.UnixMilli()
			events = append(events, Event{
				Type:   Entry,
				Side:   SideSHORT,
				Price:  s.EntryPrice,
				Time:   s.EntryTime,
				Reason: "initial",
			})
		} else if s.Side == SideFLAT {
			s.Side = SideSHORT
			s.EntryPrice = c.Close
			s.EntryTime = c.CloseTime.UnixMilli()
			events = append(events, Event{
				Type:   Entry,
				Side:   SideSHORT,
				Price:  s.EntryPrice,
				Time:   s.EntryTime,
				Reason: "initial",
			})
		}
		s.LastHist = hist
	}

	// --- Exit logic (placeholder) ---
	// 1. Flattening: md returns to 0 after having moved in favor of position since entry.
	// 2. QQE exit: orange line crosses blue line against position.
	// For brevity we skip actual QQE/flatten detection here; integrate later.

	return events
}

// CheckCross determines if hist crossed signal since last call.
func CheckCross(newHist, oldHist, signal float64) int {
	// return 0=NoCross, 1=CrossAbove, 2=CrossBelow
	if oldHist <= signal && newHist > signal {
		return CrossAbove // 1
	}
	if oldHist >= signal && newHist < signal {
		return CrossBelow // 2
	}
	return 0 // NoCross
}

// Constants for cross results
const (
	NoCross = 0
	CrossAbove = 1
	CrossBelow = 2
)

// Event type for persistence.
type EventType int

const (
	Entry EventType = iota
	Flip
	Exit
)

// Event stores a strategy event.
type Event struct {
	Type      EventType `json:"type"`
	Side      SignalSide `json:"side"`
	Price     float64   `json:"price"`
	Time      int64     `json:"time"`
	Reason    string    `json:"reason"`
	// exit-specific
	RealizedPct float64 `json:"realized_pct,omitempty"`
	ExitReason  string  `json:"exit_reason,omitempty"`
}

// Candle struct (already defined earlier, but keep for completeness)
var _ = Candle{}

// ----------------------------------------------------------------------------

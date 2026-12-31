

package cryptosignals

import "math"

// ---------- HLC3 ----------
// HLC3 returns (High + Low + Close) / 3
func HLC3(high, low, close float64) float64 {
	return (high + low + close) / 3.0
}

// ---------- EMA ----------
// EMA computes an exponential moving average given alpha = 2/(period+1).
// If prevEMA is NaN, the first price becomes the EMA.
func EMA(alpha float64, prevEMA, price float64) float64 {
	if math.IsNaN(prevEMA) {
		return price
	}
	return alpha*price + (1.0-alpha)*prevEMA
}

// ---------- ZLEMA (Zero‑Lag EMA) ----------
// ZLEMA uses the standard definition: ZLEMA = EMA + (EMA - EMA_prev)
// We keep the previous EMA to compute the lag correction.
type ZLEMA struct {
	alpha   float64
	ema     float64 // current EMA
	emaPrev float64 // previous EMA (before this update)
}

// NewZLEMA creates a ZLEMA calculator with the given period.
func NewZLEMA(period int) *ZLEMA {
	alpha := 2.0 / float64(period+1)
	return &ZLEMA{alpha: alpha}
}

// Next updates the ZLEMA with a new hlc3 value and returns the ZLEMA value.
func (z *ZLEMA) Next(hlc3 float64) float64 {
	z.ema = EMA(z.alpha, z.ema, hlc3)
	zema := z.ema + (z.ema - z.emaPrev)
	z.emaPrev = z.ema
	return zema
}

// ---------- SMMA (Smoothed Moving Average, Wilder's SMMA) ----------
// SMMA_t = (SMMA_{t-1} * (period-1) + price) / period
type SMMA struct {
	period int
	smma   float64
}

// NewSMMA creates an SMMA calculator.
func NewSMMA(period int) *SMMA {
	return &SMMA{period: period}
}

// InitWithPrices seeds the SMMA with a simple SMA of the first `period` prices.
func (s *SMMA) InitWithPrices(prices []float64) {
	if len(prices) < s.period {
		return
	}
	sum := 0.0
	for i := 0; i < s.period; i++ {
		sum += prices[i]
	}
	s.smma = sum / float64(s.period)
}

// Next updates SMMA with a new price and returns the SMMA value.
func (s *SMMA) Next(price float64) float64 {
	s.smma = (s.smma*(float64(s.period)-1) + price) / float64(s.period)
	return s.smma
}

// ---------- RSI (Relative Strength Index) ----------
// Standard 14‑period RSI using Wilder smoothing (alpha = 1/period).
type RSI struct {
	period int
	gains  []float64 // circular buffer of average gains
	losses   []float64 // circular buffer of average losses
	idx      int       // next position to write
	prevClose float64   // most recent close price, set externally before first bar
}

// NewRSI creates an RSI calculator with the given period.
func NewRSI(period int) *RSI {
	return &RSI{period: period, gains: make([]float64, period), losses: make([]float64, period)}
}

// SetPrevClose sets the close price of the bar before the first one we will feed.
// This is required to compute the initial change.
func (r *RSI) SetPrevClose(prev float64) {
	r.prevClose = prev
}

// Next adds a new close price and returns the current RSI value (0‑100).
// It implements the classic Wilder smoothed RSI.
func (r *RSI) Next(close float64) float64 {
	if r.idx == 0 {
		// first bar – just store previous close, no RSI yet
		r.prevClose = close
		r.idx = 1
		return math.NaN()
	}
	change := close - r.prevClose
	r.prevClose = close

	// If we are still filling the initial window
	if r.idx < r.period {
		r.gains[r.idx] = math.Max(change, 0)
		r.losses[r.idx] = math.Max(-change, 0)
		r.idx++
		if r.idx == r.period {
			// compute simple average over the first `period` changes
			var avgGain, avgLoss float64
			for i := 1; i <= r.period; i++ {
				avgGain += r.gains[i]
				avgLoss += r.losses[i]
			}
			avgGain /= float64(r.period)
			avgLoss /= float64(r.period)
			// seed the circular buffers so subsequent Wilder smoothing works
			r.gains[0] = avgGain
			r.losses[0] = avgLoss
			r.idx = 1 // next write will be at index 1
			if avgLoss == 0 {
				return 100.0
			}
			return 100.0 - (100.0 / (1.0 + avgGain/avgLoss))
		}
		return 100.0 - (100.0 / (1.0 + (r.gains[r.idx-1]/r.losses[r.idx-1])))
	}

	// Wilder smoothing phase (steady state)
	alpha := 1.0 / float64(r.period)
	if change > 0 {
		r.gains[r.idx] = alpha*change + (1-alpha)*r.gains[(r.idx-1+r.period)%r.period]
		r.losses[r.idx] = alpha*0 + (1-alpha)*r.losses[(r.idx-1+r.period)%r.period]
	} else {
		r.gains[r.idx] = alpha*0 + (1-alpha)*r.gains[(r.idx-1+r.period)%r.period]
		r.losses[r.idx] = alpha*(-change) + (1-alpha)*r.losses[(r.idx-1+r.period)%r.period]
	}
	r.idx = (r.idx + 1) % r.period

	avgGain := r.gains[r.idx]
	avgLoss := r.losses[r.idx]
	if avgLoss == 0 {
		return 100.0
	}
	return 100.0 - (100.0 / (1.0 + avgGain/avgLoss))
}

// ---------- QQE (Quantitative Quality Analytics, MT4/Glaz modification) ----------
// Orange line = EMA(RSI(14), period=5)   (smoothing factor 5)
// Blue line  = Wilder EMA(period=27) applied twice to |delta RsiMa|, then * factor 4.238
type QQE struct {
	rsi          *RSI           // RSI(14)
	rsiEma       *EMAwrapper    // EMA of RSI with period 5
	deltaAbsEMA  *wilderEMA     // Wilder EMA of |delta RsiMa|, period 27 (first pass)
	deltaAbsEMAB *wilderEMA     // second Wilder EMA pass
	factor       float64        // Fast QQE Factor 4.238
	prevOrange   float64        // previous orange line, needed for delta
	orangeValid  bool
}

// EMAwrapper is a simple exponential moving average with a fixed alpha.
type EMAwrapper struct {
	alpha float64
	ema   float64
}

// NewEMAwrapper creates an EMA with the given period (alpha = 2/(period+1)).
func NewEMAwrapper(period int) *EMAwrapper {
	return &EMAwrapper{alpha: 2.0 / float64(period+1)}
}

// Next updates the EMA with a new value and returns the smoothed value.
func (e *EMAwrapper) Next(v float64) float64 {
	e.ema = e.alpha*v + (1-e.alpha)*e.ema
	return e.ema
}

// wilderEMA implements a Wilder (also called smoothed) EMA with alpha = 1/period.
type wilderEMA struct {
	period int
	alpha  float64
	ema    float64
	valid  bool
}

// NewWilderEMA returns a new Wilder EMA with the given period.
func NewWilderEMA(period int) *wilderEMA {
	return &wilderEMA{period: period, alpha: 1.0 / float64(period)}
}

// Next feeds a new absolute delta value and returns the current smoothed value.
func (w *wilderEMA) Next(val float64) float64 {
	if !w.valid {
		w.ema = val
		w.valid = true
		return w.ema
	}
	w.ema = w.alpha*val + (1-w.alpha)*w.ema
	return w.ema
}

// NewQQE creates a new QQE calculator.
func NewQQE() *QQE {
	rsi := NewRSI(14)
	rsiEma := NewEMAwrapper(5) // smoothing factor 5
	return &QQE{
		rsi:         rsi,
		rsiEma:      rsiEma,
		deltaAbsEMA: NewWilderEMA(27),
		deltaAbsEMAB: NewWilderEMA(27),
		factor:      4.238,
	}
}

// Next processes a new close price and returns the orange (RsiMa) and blue lines.
// It must be called on every candle (close price) even if RSI warm‑up not yet complete.
func (q *QQE) Next(close float64) (orange, blue float64) {
	// 1. RSI(14)
	rsiVal := q.rsi.Next(close)
	if math.IsNaN(rsiVal) {
		return math.NaN(), math.NaN()
	}

	// 2. orange line = EMA(RSI, period=5)
	orange = q.rsiEma.Next(rsiVal)

	// 3. delta of orange line (previous - current)
	var delta float64
	if q.orangeValid {
		delta = q.prevOrange - orange // absolute difference; we'll take abs later
	} else {
		delta = 0
		q.orangeValid = true
	}
	q.prevOrange = orange

	// 4. absolute delta
	absDelta := math.Abs(delta)

	// 5. first Wilder EMA of |delta|
	blue1 := q.deltaAbsEMA.Next(absDelta)

	// 6. second Wilder EMA of the result (still period 27)
	blue2 := q.deltaAbsEMAB.Next(blue1)

	// 7. multiply by Fast QQE Factor 4.238
	blue = blue2 * q.factor

	return orange, blue
}

// --------------------------------------------------------------------------

// strategy.go contains the IMACD_LB logic and state machine.

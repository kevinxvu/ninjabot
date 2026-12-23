package tools

// TrailingStop follows the price up at a fixed distance and never moves down.
type TrailingStop struct {
	peak   float64 // highest price seen since Start
	stop   float64
	active bool
}

func NewTrailingStop() *TrailingStop {
	return &TrailingStop{}
}

func (t *TrailingStop) Start(current, stop float64) {
	t.stop = stop
	t.peak = current
	t.active = true
}

func (t *TrailingStop) Stop() {
	t.active = false
}

func (t TrailingStop) Active() bool {
	return t.active
}

// Update moves the stop with a new price and reports whether it was hit.
func (t *TrailingStop) Update(current float64) bool {
	if !t.active {
		return false
	}

	// Only a new peak raises the stop: rebounds below it must not tighten it.
	if current > t.peak {
		t.stop += current - t.peak
		t.peak = current
		return false
	}

	return current <= t.stop
}

package present

import (
	"math"
	"testing"
)

func TestChartRejectsNonFiniteValuesAndTicksNeverEmpty(t *testing.T) {
	for _, value := range []any{math.NaN(), math.Inf(1), math.Inf(-1), float32(math.NaN()), "NaN", "Inf", "-Infinity"} {
		if _, ok := ReadChartValue(value); ok {
			t.Errorf("ReadChartValue(%v) returned ok=true, want false", value)
		}
	}

	for _, pair := range [][2]float64{
		{math.NaN(), 1},
		{math.Inf(-1), math.Inf(1)},
		{-math.MaxFloat64, math.MaxFloat64},
		{0, math.SmallestNonzeroFloat64},
	} {
		ticks := buildChartTicks(pair[0], pair[1], 4)
		if len(ticks.values) == 0 {
			t.Errorf("buildChartTicks(%v, %v, 4) returned empty ticks", pair[0], pair[1])
		}
	}
}

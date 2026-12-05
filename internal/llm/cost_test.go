package llm

import "testing"

func TestEstimateCost(t *testing.T) {
	cases := []struct {
		name          string
		input, output int64
		inputRate     float64
		outputRate    float64
		want          int64
	}{
		{name: "disabled", input: 1000000, output: 1000000, want: 0},
		{name: "one million each", input: 1000000, output: 1000000, inputRate: 100, outputRate: 200, want: 300},
		{name: "half million input", input: 500000, output: 0, inputRate: 100, want: 50},
		{name: "rounding", input: 1, output: 1, inputRate: 500000, outputRate: 500000, want: 1},
		{name: "small tokens", input: 1000, output: 1000, inputRate: 100, outputRate: 200, want: 0},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			if got := estimateCost(item.input, item.output, item.inputRate, item.outputRate); got != item.want {
				t.Fatalf("estimateCost = %d, want %d", got, item.want)
			}
		})
	}
}

// Package prices knows what AI models cost.
package prices

import "strings"

// Price is in millionths of a US dollar per million tokens.
type Price struct {
	Input, Write, Reused, Output int64
	// Above LongFrom input tokens the whole request costs LongTimes as much.
	LongFrom, LongTimes int64
}

// Free is the price of a model on the owner's own computer.
var Free = Price{}

// IsFree reports whether nothing is ever charged.
func (p Price) IsFree() bool { return p == Free }

func dollars(input, reused, output float64) Price {
	m := func(v float64) int64 { return int64(v*1e6 + 0.5) }
	return Price{Input: m(input), Write: m(input * 1.25), Reused: m(reused), Output: m(output)}
}

// Anthropic's published prices, December 2026.
var claude = map[string]Price{
	"claude-fable-5-2":  dollars(8, 0.20, 40),
	"claude-opus-5-6":   dollars(4, 0.20, 20),
	"claude-opus-5-5":   dollars(4, 0.20, 20),
	"claude-sonnet-5-6": dollars(2, 0.10, 10),
	"claude-sonnet-5-5": dollars(2, 0.10, 10),
	"claude-haiku-5-5":  haiku(),
}

func haiku() Price {
	p := dollars(0.10, 0.01, 0.50)
	p.LongFrom, p.LongTimes = 100_000, 5
	return p
}

// Claude returns the price of a Claude model, and whether it is known.
func Claude(model string) (Price, bool) {
	p, ok := claude[strings.TrimSpace(model)]
	return p, ok
}

// Custom is a price the owner entered. Reused text costs the full input price
// unless they said otherwise.
func Custom(input, reused, output float64) Price {
	if reused == 0 {
		reused = input
	}
	p := dollars(input, reused, output)
	return p
}

// Usage counts the tokens of one call.
type Usage struct{ Input, Write, Reused, Output int64 }

// TotalInput is everything the model read.
func (u Usage) TotalInput() int64 { return u.Input + u.Write + u.Reused }

func (p Price) times(input int64) int64 {
	if p.LongFrom > 0 && input > p.LongFrom {
		return p.LongTimes
	}
	return 1
}

// Cost is the price of one call in millionths, rounded up.
func (p Price) Cost(u Usage) int64 {
	sum := (u.Input*p.Input + u.Write*p.Write + u.Reused*p.Reused + u.Output*p.Output) * p.times(u.TotalInput())
	return (sum + 999_999) / 1_000_000
}

// Most is the highest a call could cost.
func (p Price) Most(input, output int64) int64 {
	return p.Cost(Usage{Write: input, Output: output})
}

// Search is what Anthropic charges for one web search, in millionths.
const Search = 10_000

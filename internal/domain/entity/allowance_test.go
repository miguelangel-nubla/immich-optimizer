package entity

import (
	"math"
	"testing"
)

func TestParseAllowance(t *testing.T) {
	for in, want := range map[string]Allowance{
		"":       {},
		"0":      {},
		"0%":     {},
		"0KB":    {},
		"500B":   {Bytes: 500},
		"64KB":   {Bytes: 64 << 10},
		"64 kb":  {Bytes: 64 << 10},
		"64KiB":  {Bytes: 64 << 10},
		"1.5MB":  {Bytes: 3 << 19},
		" 2 GB ": {Bytes: 2 << 30},
		"10%":    {Percent: 10},
		"2.5 %":  {Percent: 2.5},
		"1000%":  {Percent: 1000},
	} {
		got, err := ParseAllowance(in)
		if err != nil || got != want {
			t.Errorf("ParseAllowance(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"64", "65536", "-1KB", "-5%", "KB", "%", "ten%", "64XB", "true", "1e400KB", "NaN%", "99999999999GB"} {
		if got, err := ParseAllowance(in); err == nil {
			t.Errorf("ParseAllowance(%q) = %+v, want an error", in, got)
		}
	}
}

func TestAllowanceAccepts(t *testing.T) {
	cases := []struct {
		a                Allowance
		original, output int64
		want             bool
	}{
		// Nothing allowed: only a smaller result is used.
		{Allowance{}, 100, 99, true},
		{Allowance{}, 100, 100, false},
		{Allowance{}, 100, 101, false},
		// A size.
		{Allowance{Bytes: 50}, 100, 99, true},
		{Allowance{Bytes: 50}, 100, 100, true},
		{Allowance{Bytes: 50}, 100, 150, true},
		{Allowance{Bytes: 50}, 100, 151, false},
		// A share of the original.
		{Allowance{Percent: 10}, 1000, 1100, true},
		{Allowance{Percent: 10}, 1000, 1101, false},
		{Allowance{Percent: 10}, 5, 5, true},
		{Allowance{Percent: 10}, 5, 6, false},
		// No overflow.
		{Allowance{Bytes: math.MaxInt64}, 100, math.MaxInt64, true},
		{Allowance{Percent: 1e30}, 100, math.MaxInt64, true},
	}
	for _, c := range cases {
		if got := c.a.Accepts(c.original, c.output); got != c.want {
			t.Errorf("%+v.Accepts(%d, %d) = %v, want %v", c.a, c.original, c.output, got, c.want)
		}
	}
}

func TestAllowanceString(t *testing.T) {
	for _, s := range []string{"0", "500B", "64KB", "1536KB", "2GB", "10%", "2.5%"} {
		a, err := ParseAllowance(s)
		if err != nil || a.String() != s {
			t.Errorf("%q reads as %+v (%v) and is written %q", s, a, err, a.String())
		}
	}
}

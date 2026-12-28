package entity

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Allowance is how much larger than its original the result of a task may be
// and still be used in place of it: the task's "accept_larger" in the tasks
// file. It is either a size or a share of the original's size. The zero
// value allows nothing: a result is then used only when it is smaller.
type Allowance struct {
	// Bytes is the size written with a unit ("64KB").
	Bytes int64
	// Percent is the share of the original's size ("10%").
	Percent float64
}

// allowanceUnits are the units of a size, 1024 to the next as everywhere
// else in the optimizer's output.
var allowanceUnits = []struct {
	suffix string
	bytes  float64
}{
	// Longer suffixes first: "KB" also ends in "B".
	{"KIB", 1 << 10}, {"MIB", 1 << 20}, {"GIB", 1 << 30},
	{"KB", 1 << 10}, {"MB", 1 << 20}, {"GB", 1 << 30},
	{"B", 1},
}

// AllowanceSyntax describes what ParseAllowance takes, for error messages.
const AllowanceSyntax = `a size with its unit (B, KB, MB or GB, as in "64KB") or a percentage of the original's size (as in "10%")`

// ParseAllowance reads an "accept_larger" value: a size with its unit
// ("500B", "64KB", "1.5 MB", "1GB") or a percentage of the original's size
// ("10%"). Empty and "0" are the zero Allowance.
func ParseAllowance(s string) (Allowance, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" {
		return Allowance{}, nil
	}
	number := func(text string) (float64, error) {
		n, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, fmt.Errorf("%q is not a number", strings.TrimSpace(text))
		}
		if n < 0 {
			return 0, fmt.Errorf("it cannot be negative")
		}
		return n, nil
	}
	if text, ok := strings.CutSuffix(s, "%"); ok {
		n, err := number(text)
		if err != nil {
			return Allowance{}, err
		}
		return Allowance{Percent: n}, nil
	}
	for _, u := range allowanceUnits {
		text, ok := strings.CutSuffix(s, u.suffix)
		if !ok {
			continue
		}
		n, err := number(text)
		if err != nil {
			return Allowance{}, err
		}
		if n*u.bytes >= math.MaxInt64 {
			return Allowance{}, fmt.Errorf("it is too large")
		}
		return Allowance{Bytes: int64(n * u.bytes)}, nil
	}
	// A bare number would be a guess between bytes and percent. Only zero
	// needs no unit.
	if n, err := number(s); err == nil && n == 0 {
		return Allowance{}, nil
	}
	return Allowance{}, fmt.Errorf("it has no unit")
}

// IsZero reports whether nothing larger is allowed.
func (a Allowance) IsZero() bool { return a.Bytes <= 0 && a.Percent <= 0 }

// Of returns how many bytes larger than an original of that size a result
// may be.
func (a Allowance) Of(original int64) int64 {
	if a.IsZero() || original <= 0 {
		return 0
	}
	if a.Percent > 0 {
		n := float64(original) * a.Percent / 100
		if n >= math.MaxInt64-float64(original) {
			return math.MaxInt64 - original
		}
		return int64(n)
	}
	if a.Bytes > math.MaxInt64-original {
		return math.MaxInt64 - original
	}
	return a.Bytes
}

// Accepts reports whether a result of output bytes is used in place of an
// original of original bytes: it is smaller, or no larger than allowed.
func (a Allowance) Accepts(original, output int64) bool {
	if output < original {
		return true
	}
	return !a.IsZero() && output <= original+a.Of(original)
}

// String is the allowance as it is written in the tasks file.
func (a Allowance) String() string {
	switch {
	case a.Percent > 0:
		return strconv.FormatFloat(a.Percent, 'f', -1, 64) + "%"
	case a.Bytes <= 0:
		return "0"
	}
	// The largest unit that gives a whole number.
	for _, u := range []struct {
		suffix string
		bytes  int64
	}{{"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}} {
		if a.Bytes%u.bytes == 0 {
			return strconv.FormatInt(a.Bytes/u.bytes, 10) + u.suffix
		}
	}
	return strconv.FormatInt(a.Bytes, 10) + "B"
}

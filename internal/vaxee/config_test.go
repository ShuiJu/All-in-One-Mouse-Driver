package vaxee

import (
	"errors"
	"math"
	"strconv"
	"testing"
)

func TestParseInt(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  int
	}{
		{"0", 0},
		{" \t00042\r\n", 42},
		{strconv.Itoa(math.MaxInt), math.MaxInt},
	} {
		if got, err := parseInt(tc.input); got != tc.want || err != nil {
			t.Errorf("parseInt(%q) = %d, %v; want %d, nil", tc.input, got, err, tc.want)
		}
	}
	for _, input := range []string{"", " \t", "+1", "-1", "-0", "1 2", "1_2", "０", "0x10"} {
		if got, err := parseInt(input); got != 0 || err == nil {
			t.Errorf("parseInt(%q) = %d, %v; want zero and a syntax error", input, got, err)
		}
	}
	// Both values previously wrapped: one negative, one back to a valid zero.
	for _, input := range []string{strconv.FormatUint(uint64(math.MaxInt)+1, 10),
		map[int]string{32: "4294967296", 64: "18446744073709551616"}[strconv.IntSize]} {
		if got, err := parseInt(input); got != 0 || !errors.Is(err, strconv.ErrRange) {
			t.Errorf("parseInt(%q) = %d, %v; want zero and ErrRange", input, got, err)
		}
	}
}

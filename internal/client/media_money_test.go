package client

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Media prices print exactly: every significant digit, at least 2 decimals, never rounded.
func TestMediaMoneyIsExact(t *testing.T) {
	for v, want := range map[float64]string{
		0.015: "0.015", 0.125: "0.125", 0.025: "0.025", 0.09: "0.09", 1: "1.00", 0: "0.00",
		0.007340032: "0.007340032", 0.06291456: "0.06291456", 0.7: "0.70", 12.5: "12.50",
	} {
		require.Equal(t, want, mediaMoney(v), "%v", v)
		require.Equal(t, "$"+want, FormatMediaUSD(v), "%v", v)
	}
}

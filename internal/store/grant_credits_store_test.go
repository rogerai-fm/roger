package store

// grant_credits_store_test.go: a grant's usage in credits and its caps in credits (founder
// ruling 2026-12-11): chat and media spend count in one measure, on both backends.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestGrantCreditUsageParity(t *testing.T) {
	for name, s := range parityStores(t) {
		t.Run(name, func(t *testing.T) {
			cs, ok := s.(GrantCreditStore)
			require.True(t, ok, "the store counts grant credits")
			sfx := time.Now().Format("150405.000000")
			id := "grant_cr_" + sfx
			now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
			require.NoError(t, cs.AddGrantCredits(id, 0.004, now))
			require.NoError(t, cs.AddGrantCredits(id, 0.0105, now))
			require.NoError(t, s.AddGrantUsage(id, 1500, now))
			u, err := s.GrantUsageOf(id, now)
			require.NoError(t, err)
			require.InDelta(t, 0.0145, u.DayCredits, 1e-12)
			require.InDelta(t, 0.0145, u.MonthCredits, 1e-12)
			require.Equal(t, int64(1500), u.DayTokens, "tokens are still counted beside credits")
			next := now.Add(24 * time.Hour)
			u, err = s.GrantUsageOf(id, next)
			require.NoError(t, err)
			require.Zero(t, u.DayCredits, "a new UTC day starts at 0")
			require.InDelta(t, 0.0145, u.MonthCredits, 1e-12, "the same UTC month keeps counting")
			require.Error(t, cs.AddGrantCredits(id, -1, now), "spend is never negative")
		})
	}
}

func TestGrantCreditCapsParity(t *testing.T) {
	for name, s := range parityStores(t) {
		t.Run(name, func(t *testing.T) {
			sfx := time.Now().Format("150405.000000")
			owner := "own-cc-" + sfx
			g := Grant{ID: "grant_cc_" + sfx, SecretHash: "hcc-" + sfx, Owner: owner, Label: "capped", PriceOut: 0.5,
				DailyCreditCap: 1.5, MonthlyCreditCap: 20, CreatedAt: 1}
			require.NoError(t, s.CreateGrant(g))
			got, ok, err := s.GrantBySecretHash("hcc-" + sfx)
			require.NoError(t, err)
			require.True(t, ok)
			require.Equal(t, 1.5, got.DailyCreditCap)
			require.Equal(t, 20.0, got.MonthlyCreditCap)
			patched, ok, err := s.UpdateGrant(g.ID, owner, GrantPatch{DailyCreditCap: pf(2.25)})
			require.NoError(t, err)
			require.True(t, ok)
			require.Equal(t, 2.25, patched.DailyCreditCap)
			require.Equal(t, 20.0, patched.MonthlyCreditCap, "a patch keeps what it does not name")
			list, err := s.GrantsByOwner(owner)
			require.NoError(t, err)
			require.Len(t, list, 1)
			require.Equal(t, 2.25, list[0].DailyCreditCap)
		})
	}
}

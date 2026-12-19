package store

// media_money_fixes_test.go: the money and store fixes before media goes on (docs/media-api.md,
// "Money and store fixes before media goes on (2026-12-13)"), on the in-memory store and on a
// real Postgres.

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"rogerai.fm/roger/v7/internal/protocol"
)

// storedReceipt reads the receipt a store kept for a request id.
func storedReceipt(t *testing.T, db mediaStoreUnderTest, id string) (protocol.UsageReceipt, bool) {
	t.Helper()
	switch s := db.(type) {
	case *Mem:
		return s.ReceiptOf(id)
	case *Postgres:
		var raw []byte
		if err := s.db.QueryRow(`SELECT receipt FROM rogerai.receipts WHERE request_id=$1`, id).Scan(&raw); err != nil {
			return protocol.UsageReceipt{}, false
		}
		var rec protocol.UsageReceipt
		require.NoError(t, json.Unmarshal(raw, &rec))
		return rec, true
	}
	t.Fatalf("unknown store %T", db)
	return protocol.UsageReceipt{}, false
}

// Fix 1: the signed receipt carries the amount actually charged (after the hold cap) and the
// station share, and the broker signature covers them.
func TestMediaReceiptCarriesTheChargedAmount(t *testing.T) {
	_, bpriv, _ := ed25519.GenerateKey(nil)
	bpub := hex.EncodeToString(bpriv.Public().(ed25519.PublicKey))
	sign := func(r *protocol.UsageReceipt) { r.SignBroker(bpriv) }
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		al := uniq("al")
		fund(t, db, al, 10)
		j := testMediaJob(al, 2, 0.3)
		j.Node = uniq("node")
		res, err := db.CreateMediaJob(j, HoldGuard{}, lim())
		require.NoError(t, err)
		require.True(t, res.Created)
		base := protocol.UsageReceipt{NodeID: j.Node, Model: j.Model, Unit: protocol.UnitMegapixel, Units: 1_000_000, PriceOut: j.PriceOut, TS: 1}

		r0 := base
		r0.RequestID = j.ID + "/0"
		c, ok, err := db.SettleMediaFile(j.ID, 0, 0.2, r0, sign)
		require.NoError(t, err)
		require.True(t, ok)
		require.InDelta(t, 0.2, c, 1e-12)
		// The second file asks 0.2 but only 0.1 of the hold is left: it is charged 0.1.
		r1 := base
		r1.RequestID = j.ID + "/1"
		c, ok, err = db.SettleMediaFile(j.ID, 1, 0.2, r1, sign)
		require.NoError(t, err)
		require.True(t, ok)
		require.InDelta(t, 0.1, c, 1e-12)

		for i, want := range []float64{0.2, 0.1} {
			rec, found := storedReceipt(t, db, j.ID+"/"+strconv.Itoa(i))
			require.True(t, found)
			require.NotNil(t, rec.Charged, "the receipt states what was charged")
			require.NotNil(t, rec.StationShare, "the receipt states the station share")
			require.InDelta(t, want, *rec.Charged, 1e-12)
			require.InDelta(t, want*j.Share, *rec.StationShare, 1e-12)
			ok, covers := rec.VerifyBrokerCoverage(bpub)
			require.True(t, ok, "the stored receipt verifies with the charge in it")
			require.True(t, covers)
		}
		e, err := db.EarningsOf(j.Node)
		require.NoError(t, err)
		require.InDelta(t, 0.3*j.Share, e, 1e-9, "earnings match the sum of the signed station shares")
	})
}

// grantJob is a job priced by a grant the payer added (M10), with the given hold.
func grantJob(payer, grant string, hold float64) MediaJob {
	j := testMediaJob(payer, 1, hold)
	j.AddedGrant = grant
	return j
}

func grantLim(grant string, daily, monthly float64) MediaCreateLimits {
	l := lim()
	l.Grant, l.GrantDailyCap, l.GrantMonthlyCap = grant, daily, monthly
	return l
}

// Fix 2: a grant's credit caps count its open media holds at submit, the way the account's own
// daily cap does, so jobs waiting to settle cannot overrun the cap.
func TestMediaGrantCreditCapCountsOpenHolds(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		g := uniq("grant")
		al := uniq("al")
		fund(t, db, al, 10)
		res, err := db.CreateMediaJob(grantJob(al, g, 0.04), HoldGuard{}, grantLim(g, 0.05, 0))
		require.NoError(t, err)
		require.True(t, res.Created)
		open, err := db.MediaGrantOpenHolds(g)
		require.NoError(t, err)
		require.InDelta(t, 0.04, open, 1e-12)

		// 0.04 open + 0.02 asked is over the 0.05 daily cap, with nothing settled yet.
		res, err = db.CreateMediaJob(grantJob(al, g, 0.02), HoldGuard{}, grantLim(g, 0.05, 0))
		require.NoError(t, err)
		require.False(t, res.Created)
		require.True(t, res.OverGrantDaily, "open holds count against the grant's daily cap")
		require.InDelta(t, 9.96, balanceOf(t, db, al), 1e-9, "a refused job holds nothing")

		// Exactly up to the cap is allowed.
		res, err = db.CreateMediaJob(grantJob(al, g, 0.01), HoldGuard{}, grantLim(g, 0.05, 0))
		require.NoError(t, err)
		require.True(t, res.Created)

		// The monthly cap counts settled credits and open holds the same way.
		g2 := uniq("grant")
		require.NoError(t, db.(GrantCreditStore).AddGrantCredits(g2, 0.5, time.Now()))
		res, err = db.CreateMediaJob(grantJob(al, g2, 0.3), HoldGuard{}, grantLim(g2, 0, 1))
		require.NoError(t, err)
		require.True(t, res.Created)
		res, err = db.CreateMediaJob(grantJob(al, g2, 0.3), HoldGuard{}, grantLim(g2, 0, 1))
		require.NoError(t, err)
		require.True(t, res.OverGrantMonthly, "0.5 settled + 0.3 open + 0.3 asked is over 1")
	})
}

// Fix 2: settling a file moves its charge from the grant's open holds to its credits in the same
// transaction, so the cap measure never dips between the two.
func TestMediaGrantSettleMovesHoldToCredits(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		g := uniq("grant")
		al := uniq("al")
		fund(t, db, al, 10)
		j := grantJob(al, g, 0.04)
		res, err := db.CreateMediaJob(j, HoldGuard{}, grantLim(g, 1, 1))
		require.NoError(t, err)
		require.True(t, res.Created)
		_, ok, err := db.SettleMediaFile(j.ID, 0, 0.03, protocol.UsageReceipt{RequestID: j.ID + "/0", NodeID: j.Node, TS: 1}, nil)
		require.NoError(t, err)
		require.True(t, ok)
		u, err := db.GrantUsageOf(g, time.Now())
		require.NoError(t, err)
		require.InDelta(t, 0.03, u.DayCredits, 1e-12, "the settle counts the charge against the grant")
		require.InDelta(t, 0.03, u.MonthCredits, 1e-12)
		open, err := db.MediaGrantOpenHolds(g)
		require.NoError(t, err)
		require.InDelta(t, 0.01, open, 1e-12)
		_, err = db.CloseMediaJobHold(j.ID)
		require.NoError(t, err)
		open, err = db.MediaGrantOpenHolds(g)
		require.NoError(t, err)
		require.Zero(t, open)
	})
}

// Fix 2: many accounts submitting at once on one grant cannot jointly pass its cap.
func TestMediaGrantCreditCapUnderConcurrentSubmits(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		g := uniq("grant")
		const n = 24
		payers := make([]string, n)
		for i := range payers {
			payers[i] = uniq("p")
			fund(t, db, payers[i], 1)
		}
		var wg sync.WaitGroup
		var mu sync.Mutex
		created := 0
		var errs []error
		jobs := make([]MediaJob, n) // built first: testMediaJob counts on a package variable
		for i := range jobs {
			jobs[i] = grantJob(payers[i], g, 0.01)
		}
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(j MediaJob) {
				defer wg.Done()
				res, err := db.CreateMediaJob(j, HoldGuard{}, grantLim(g, 0.05, 0))
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					errs = append(errs, err)
				}
				if res.Created {
					created++
				}
			}(jobs[i])
		}
		wg.Wait()
		require.Empty(t, errs)
		require.Equal(t, 5, created, "0.05 holds five 0.01 jobs, however many submit at once")
		open, err := db.MediaGrantOpenHolds(g)
		require.NoError(t, err)
		require.InDelta(t, 0.05, open, 1e-9)
	})
}

// Fix 3: "paid" (F4, F4a) counts only a top-up that was not refunded or charged back.
func TestPaidTopupStopsCountingWhenReversed(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		now := time.Now()
		paid := func(acct string) bool {
			t.Helper()
			ok, err := db.HasPaidTopup(acct)
			require.NoError(t, err)
			return ok
		}

		// A Stripe top-up, then a refund of it.
		al, sess := uniq("al"), uniq("cs")
		pi, ch := uniq("pi"), uniq("ch")
		_, _, err := db.CreditOnce("stripe:"+sess, al, 10)
		require.NoError(t, err)
		require.NoError(t, db.LinkCharge(sess, pi, ch, al, 10))
		require.True(t, paid(al))
		_, _, err = db.RefundLineage(uniq("re"), []string{pi, ch}, al, "", 4, now)
		require.NoError(t, err)
		require.False(t, paid(al), "a refunded top-up no longer counts as paid, even in part")
		// A second top-up that stands makes the account paid again.
		sess2 := uniq("cs")
		_, _, err = db.CreditOnce("stripe:"+sess2, al, 5)
		require.NoError(t, err)
		require.NoError(t, db.LinkCharge(sess2, uniq("pi"), uniq("ch"), al, 5))
		require.True(t, paid(al))

		// A Stripe top-up charged back.
		bo, sess3 := uniq("bo"), uniq("cs")
		pi3, ch3 := uniq("pi"), uniq("ch")
		_, _, err = db.CreditOnce("stripe:"+sess3, bo, 10)
		require.NoError(t, err)
		require.NoError(t, db.LinkCharge(sess3, pi3, ch3, bo, 10))
		_, err = db.ChargebackLineage(uniq("dp"), bo, "", 10, now)
		require.NoError(t, err)
		require.NoError(t, db.NoteRecovery([]string{pi3, ch3}, 10))
		require.False(t, paid(bo), "a charged-back top-up no longer counts as paid")

		// An Apple in-app purchase, then Apple's refund of it.
		cy, txn := uniq("cy"), uniq("t")
		_, _, err = db.CreditOnce("apple:"+txn, cy, 3)
		require.NoError(t, err)
		require.NoError(t, db.LinkCharge("apple-txn-"+txn, "apple:"+txn, "apple:"+txn, cy, 3))
		require.True(t, paid(cy))
		_, _, err = db.RefundLineage("applerefund:"+txn, []string{"apple:" + txn}, cy, "apple-refund-"+txn, 3, now)
		require.NoError(t, err)
		require.False(t, paid(cy), "a refunded Apple purchase no longer counts as paid")

		// A top-up with no charge mapping counts until the account has any refund or chargeback.
		dd := uniq("dd")
		_, _, err = db.CreditOnce("stripe:"+uniq("cs"), dd, 10)
		require.NoError(t, err)
		require.True(t, paid(dd))
		_, err = db.ChargebackLineage(uniq("dp"), dd, "", 1, now)
		require.NoError(t, err)
		require.False(t, paid(dd), "an unmapped top-up stops counting once the account was refunded or charged back")
	})
}

// Fix 4: a free job writes one $0 metering receipt and no money rows (M9).
func TestMediaFreeJobWritesOneZeroReceipt(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		al := uniq("al")
		fund(t, db, al, 10)
		rowsBefore, err := db.LedgerOf(al, nil, 100)
		require.NoError(t, err)
		j := testMediaJob(al, 2, 0)
		j.PriceOut, j.MinPerFile, j.Node = 0, 0, uniq("node")
		res, err := db.CreateMediaJob(j, HoldGuard{}, lim())
		require.NoError(t, err)
		require.True(t, res.Created)
		zero := 0.0
		rec := protocol.UsageReceipt{RequestID: j.ID, NodeID: j.Node, Model: j.Model, Unit: protocol.UnitMegapixel,
			Units: 2_000_000, TS: 1, Charged: &zero, StationShare: &zero}
		ok, err := db.RecordMediaFreeReceipt(j.ID, rec)
		require.NoError(t, err)
		require.True(t, ok)
		ok, err = db.RecordMediaFreeReceipt(j.ID, rec)
		require.NoError(t, err)
		require.False(t, ok, "one receipt per job, however often it is asked")

		es, err := db.RecentByUser(al, 10)
		require.NoError(t, err)
		require.Len(t, es, 1, "the free job shows in metering")
		require.Equal(t, j.ID, es[0].RequestID)
		require.Zero(t, es[0].Cost)
		require.Zero(t, es[0].OwnerShare)
		got, found := storedReceipt(t, db, j.ID)
		require.True(t, found)
		require.Equal(t, 2_000_000, got.Units)
		rowsAfter, err := db.LedgerOf(al, nil, 100)
		require.NoError(t, err)
		require.Len(t, rowsAfter, len(rowsBefore), "no money rows")
		require.InDelta(t, 10, balanceOf(t, db, al), 1e-9)
		e, err := db.EarningsOf(j.Node)
		require.NoError(t, err)
		require.Zero(t, e)
	})
}

// Fix 6: the media tables are pruned on their own retention, and never a record still needed for
// money (an open hold), a running job, or an open upstream cost.
func TestMediaPruneKeepsWhatIsStillNeeded(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		now := time.Now()
		old := now.Add(-500 * 24 * time.Hour).UnixMilli()
		al := uniq("al")
		fund(t, db, al, 10)
		mk := func(hold float64, finish string) MediaJob {
			j := testMediaJob(al, 1, hold)
			j.Created = old
			res, err := db.CreateMediaJob(j, HoldGuard{}, MediaCreateLimits{MaxActive: 100, DailyCap: -1, MaxPrice: 2})
			require.NoError(t, err)
			require.True(t, res.Created)
			if finish == MediaReady {
				_, _, err := db.UpdateMediaJob(j.ID, nil, func(x *MediaJob) bool { x.Status, x.Ready = MediaReady, old; return true })
				require.NoError(t, err)
				return j
			}
			if finish != "" {
				_, changed, _, err := db.FinishMediaJob(j.ID, nil, func(x *MediaJob) bool {
					x.Status, x.Finished, x.Reason = finish, old, "queue_timeout"
					return true
				})
				require.NoError(t, err)
				require.True(t, changed)
			}
			return j
		}
		gone := mk(0.01, MediaFailed)   // finished long ago, hold returned: pruned
		freeOld := mk(0, MediaExpired)  // a free job finished long ago: pruned
		running := mk(0.01, "")         // an old job that never finished: kept
		holding := mk(0.01, MediaReady) // ready, still holding its money: kept
		fresh := testMediaJob(al, 1, 0.01)
		res, err := db.CreateMediaJob(fresh, HoldGuard{}, MediaCreateLimits{MaxActive: 100, DailyCap: -1, MaxPrice: 2})
		require.NoError(t, err)
		require.True(t, res.Created)
		_, _, _, err = db.FinishMediaJob(fresh.ID, nil, func(x *MediaJob) bool { x.Status, x.Finished = MediaCancelled, now.UnixMilli(); return true })
		require.NoError(t, err)

		uw := db.(MediaUnderwaterStore)
		node := uniq("node")
		for _, id := range []string{gone.ID, running.ID, fresh.ID} {
			require.NoError(t, uw.RecordMediaUpstreamCost(MediaUpstreamCost{JobID: id, Node: node, Reported: 0.01, At: old}))
		}
		_, _, err = uw.ResolveMediaUpstreamCost(gone.ID, 0.009, old) // judged long ago (underwater)
		require.NoError(t, err)
		_, _, err = uw.ResolveMediaUpstreamCost(fresh.ID, 0.02, now.UnixMilli()) // judged now; running stays open
		require.NoError(t, err)

		who := uniq("who")
		require.NoError(t, db.AppendMediaAudit(MediaAudit{At: now.Add(-800 * 24 * time.Hour).UnixMilli(), Who: who, Setting: "very old"}))
		require.NoError(t, db.AppendMediaAudit(MediaAudit{At: old, Who: who, Setting: "kept two years"}))

		acct := uniq("acct")
		today := now.UTC().Format("2006-01-02")
		ref, err := db.MediaFetchOpen(acct, uniq("f"), today, 10, 4, 1<<30, time.Hour)
		require.NoError(t, err)
		require.Empty(t, ref)
		// An old day, and a lease that expires at once (an open cleans its own account's expired
		// leases, so this one is opened last).
		ref, err = db.MediaFetchOpen(acct, uniq("f"), "2020-01-01", 10, 4, 1<<30, time.Millisecond)
		require.NoError(t, err)
		require.Empty(t, ref)
		time.Sleep(5 * time.Millisecond)

		got, err := db.PruneMedia(time.Now(), DefaultMediaRetention, 1000)
		require.NoError(t, err)
		require.GreaterOrEqual(t, got.Jobs, 2)
		for _, id := range []string{gone.ID, freeOld.ID} {
			_, found, err := db.MediaJobByID(id)
			require.NoError(t, err)
			require.False(t, found, "a job finished past its retention is pruned")
		}
		for _, id := range []string{running.ID, holding.ID, fresh.ID} {
			_, found, err := db.MediaJobByID(id)
			require.NoError(t, err)
			require.True(t, found, "a running, holding or recent job is kept")
		}
		costs, err := uw.MediaUpstreamCosts(node, 0, 10)
		require.NoError(t, err)
		require.Len(t, costs, 2, "the old judged cost is pruned; the open and the recent ones stay")
		for _, c := range costs {
			require.NotEqual(t, gone.ID, c.JobID)
		}
		audits, err := db.MediaAudits(1000)
		require.NoError(t, err)
		n := 0
		for _, a := range audits {
			if a.Who == who {
				n++
				require.Equal(t, "kept two years", a.Setting)
			}
		}
		require.Equal(t, 1, n, "audit rows are kept two years")
		require.GreaterOrEqual(t, got.FetchBytes, 1)
		require.GreaterOrEqual(t, got.Fetches, 1)
		// Today's fetch counters still count: a second open sees the first.
		ref, err = db.MediaFetchOpen(acct, uniq("f"), today, 10, 4, 25, time.Hour)
		require.NoError(t, err)
		require.Empty(t, ref)
		ref, err = db.MediaFetchOpen(acct, uniq("f"), today, 10, 4, 25, time.Hour)
		require.NoError(t, err)
		require.NotEmpty(t, ref, "today's byte count survived the prune")
	})
}

// Fix 7: a verify claim holds for its whole lease on both stores, returns the claim it wrote,
// and a pass that lost its claim cannot count its try.
func TestMediaVerifyClaimIsExclusiveForItsLease(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		al := uniq("al")
		fund(t, db, al, 10)
		j := testMediaJob(al, 1, 0.01)
		res, err := db.CreateMediaJob(j, HoldGuard{}, lim())
		require.NoError(t, err)
		require.True(t, res.Created)
		due := time.Now().UnixMilli()
		_, _, err = db.UpdateMediaJob(j.ID, nil, func(x *MediaJob) bool { x.Status, x.VerifyAt = MediaReady, due; return true })
		require.NoError(t, err)
		lease := 90 * time.Minute
		mine := func(js []MediaJob) (MediaJob, bool) {
			for _, x := range js {
				if x.ID == j.ID {
					return x, true
				}
			}
			return MediaJob{}, false
		}
		a, err := db.ClaimMediaVerify(due, lease, 1000)
		require.NoError(t, err)
		ja, ok := mine(a)
		require.True(t, ok)
		require.Equal(t, due+lease.Milliseconds(), ja.VerifyClaim, "the claim names its lease end")
		b, err := db.ClaimMediaVerify(due+(11*time.Minute).Milliseconds(), lease, 1000)
		require.NoError(t, err)
		_, ok = mine(b)
		require.False(t, ok, "no second claim inside the lease")
		c, err := db.ClaimMediaVerify(due+lease.Milliseconds()+1, lease, 1000)
		require.NoError(t, err)
		jc, ok := mine(c)
		require.True(t, ok, "a lapsed claim is taken over")
		count := func(claimed MediaJob) bool {
			_, changed, err := db.UpdateMediaJob(j.ID, []string{MediaReady}, func(x *MediaJob) bool {
				if x.VerifyTry != claimed.VerifyTry || x.VerifyClaim != claimed.VerifyClaim {
					return false
				}
				x.VerifyTry++
				x.VerifyClaim = 0
				return true
			})
			require.NoError(t, err)
			return changed
		}
		require.True(t, count(jc), "the pass holding the claim counts its try")
		require.False(t, count(ja), "the pass that lost its claim does not")
		got, _, err := db.MediaJobByID(j.ID)
		require.NoError(t, err)
		require.Equal(t, 1, got.VerifyTry)
	})
}

// Fix 8: the open media holds can be counted cheaply, for the rollback check.
func TestMediaOpenHoldsCount(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		before, err := db.MediaOpenHolds()
		require.NoError(t, err)
		al := uniq("al")
		fund(t, db, al, 10)
		img := testMediaJob(al, 1, 0.25)
		vid := testMediaJob(al, 1, 0.5)
		vid.ID, vid.Modality = "vid_"+img.ID[4:], protocol.ModalityVideo
		for _, j := range []MediaJob{img, vid} {
			res, err := db.CreateMediaJob(j, HoldGuard{}, lim())
			require.NoError(t, err)
			require.True(t, res.Created)
		}
		// A chat hold is not a media hold.
		_, err = db.HoldFor(al, uniq("chat"), 1)
		require.NoError(t, err)
		got, err := db.MediaOpenHolds()
		require.NoError(t, err)
		require.Equal(t, before.Image+1, got.Image)
		require.Equal(t, before.Video+1, got.Video)
		require.InDelta(t, before.Credits+0.75, got.Credits, 1e-9)
		_, err = db.CloseMediaJobHold(img.ID)
		require.NoError(t, err)
		_, err = db.CloseMediaJobHold(vid.ID)
		require.NoError(t, err)
		got, err = db.MediaOpenHolds()
		require.NoError(t, err)
		require.Equal(t, before, got)
	})
}

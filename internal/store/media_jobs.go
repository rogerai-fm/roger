package store

// media_jobs.go: media generation jobs (docs/media-api.md J, M, F4, Z1, Z5; media slice 3).
//
// A media job owns its hold (M6): the hold row in pending_holds is keyed by the job id, the
// generic orphan sweep skips it (mediaHoldRef), each file's settle takes its charge out of that
// row (SettleMediaFile), and CloseMediaJobHold returns what is left exactly once. Job state lives
// beside the hold (J10): CreateMediaJob places the hold and writes the job in one transaction,
// and every later change is a compare-and-set under the job row's lock (UpdateMediaJob).

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"rogerai.fm/roger/v7/internal/protocol"
)

// Media job statuses (J3).
const (
	MediaQueued    = "queued"
	MediaRunning   = "running"
	MediaReady     = "ready"
	MediaExpired   = "expired"
	MediaFailed    = "failed"
	MediaCancelled = "cancelled"
)

// MediaTerminal reports a status no job leaves.
func MediaTerminal(s string) bool {
	return s == MediaExpired || s == MediaFailed || s == MediaCancelled
}

// mediaHoldRef reports a pending-hold request id that belongs to a media job, which the generic
// orphan sweep must never reclaim (M6).
func mediaHoldRef(requestID string) bool {
	return strings.HasPrefix(requestID, "img_") || strings.HasPrefix(requestID, "vid_")
}

// MediaFile is one generated file of a job and its delivery record.
type MediaFile struct {
	Index       int     `json:"i"`
	SHA256      string  `json:"sha256"`
	Bytes       int64   `json:"bytes"`
	MediaType   string  `json:"type"`
	Units       float64 `json:"units"`       // measured pixels (image) from the header the broker read (M3)
	Width       int     `json:"w,omitempty"` // broker-measured, set when a full fetch matched (R1)
	Height      int     `json:"h,omitempty"`
	Complete    bool    `json:"complete,omitempty"`
	Settled     bool    `json:"settled,omitempty"`
	Unusable    bool    `json:"unusable,omitempty"`
	Gone        bool    `json:"gone,omitempty"`
	WrittenOff  bool    `json:"written_off,omitempty"`
	FullFetches int     `json:"full_fetches,omitempty"`
	RangeReads  int     `json:"range_reads,omitempty"` // Range reads served (FB3)
	Cost        float64 `json:"cost,omitempty"`
	// DurationMs is a video's measured duration (R4: the stts sum, rounded down to the ms) and
	// BilledMs the milliseconds it was charged for (M3), both set by the broker.
	DurationMs int64 `json:"ms,omitempty"`
	BilledMs   int64 `json:"billed_ms,omitempty"`
}

// Resolved reports a file whose money is decided: settled, unusable, gone or written off.
func (f MediaFile) Resolved() bool { return f.Settled || f.Unusable || f.Gone || f.WrittenOff }

// MediaJob is one media job. Times are unix milliseconds.
type MediaJob struct {
	ID, Payer, Account, GrantID, Node, StationAcct string
	Model, Modality, Status, Reason, Prompt, Size  string
	IdemKey, Fingerprint, Day                      string
	N                                              int
	PriceOut, MinPerFile, Share                    float64 // locked at submit; Share = operator share of a charge
	Hold, HeldOpen, Charged                        float64
	Created, Dispatched, Ready, Finished           int64
	VerifyTry                                      int
	VerifyAt, VerifyClaim                          int64
	Files                                          []MediaFile
	// AddedGrant is the grant the caller added that priced this job with its own media price
	// (M10, founder ruling 2026-12-10); "" when none did. GrantID stays the bearer grant, the
	// J5 read key, so the account that made the job still reads it.
	AddedGrant string
	// Video only (V1 to V5, 2026-12-12): the seconds, aspect, tier and sound the job got, and
	// the max_seconds of the offer it was sent to (R4's length bound).
	Seconds, MaxSeconds int
	Aspect, Resolution  string
	Audio               bool
}

// MediaCreateLimits are the submit limits the create transaction decides (J8, F4, J9).
type MediaCreateLimits struct {
	MaxActive int     // queued or running jobs of this modality per account (J8)
	DailyCap  float64 // the account's daily media cap (F4); < 0 = no cap
	MaxPrice  float64 // the request's max_price (M4); the hold above it is refused
	IdemSince int64   // unix ms: an Idempotency-Key older than this is forgotten (J9, 24 h)
	// Grant is the grant the job counts against (the bearer grant, else the added grant that
	// priced it), and GrantDailyCap and GrantMonthlyCap its credit caps (0 = none). The grant's
	// credits spent today (this month), plus its open media holds, plus this job's hold must stay
	// within each cap, decided under a per-grant lock (M10, fix 2 of 2026-12-13).
	Grant                          string
	GrantDailyCap, GrantMonthlyCap float64
}

// grantCapOver reports which of a grant's credit caps a new hold would pass, given its credits
// spent today and this month and its open media holds (fix 2 of 2026-12-13).
func (lim MediaCreateLimits) grantCapOver(day, month, open, hold float64) (daily, monthly bool) {
	if lim.Grant == "" || hold <= 0 {
		return false, false
	}
	daily = lim.GrantDailyCap > 0 && day+open+hold > lim.GrantDailyCap+CapEpsilon
	monthly = lim.GrantMonthlyCap > 0 && month+open+hold > lim.GrantMonthlyCap+CapEpsilon
	return daily, monthly
}

// mediaJobGrant is the grant a job counts against: the bearer grant key, else the grant the
// caller added that priced it (M10).
func mediaJobGrant(j MediaJob) string {
	if j.GrantID != "" {
		return j.GrantID
	}
	return j.AddedGrant
}

// MediaCreate is the outcome of CreateMediaJob. Exactly one refusal flag is set when the job was
// not created; Replay returns the earlier job for the same key and body.
type MediaCreate struct {
	Job          MediaJob
	Created      bool
	Replay       bool
	IdemMismatch bool
	OverActive   bool
	OverDaily    bool
	OverMaxPrice bool
	SeedOnly     bool
	OverCap      bool // the monthly cap
	NoFunds      bool
	KeyLimit     bool
	// OverGrantDaily and OverGrantMonthly: the hold would pass the grant's credit cap (lim.Grant).
	OverGrantDaily   bool
	OverGrantMonthly bool
}

// MediaStore is the media job state. Both stores implement it; the broker type-asserts it.
type MediaStore interface {
	CreateMediaJob(j MediaJob, g HoldGuard, lim MediaCreateLimits) (MediaCreate, error)
	MediaJobByID(id string) (MediaJob, bool, error)
	// UpdateMediaJob runs fn on the job under its lock when its status is one of from (any
	// status when from is empty) and writes the result when fn returns true.
	UpdateMediaJob(id string, from []string, fn func(*MediaJob) bool) (MediaJob, bool, error)
	// SettleMediaFile charges one file out of the job's hold row (M6, Z1), once. ok=false when
	// the file was already resolved or the hold row is gone (no money moves). Once the charge
	// is known (cost capped at what is left of the hold), the receipt gets the amount charged
	// and the station share, and sign (when not nil) signs it before it is stored (2026-12-13).
	// A file whose twin (another file of the job with the same sha256) is already settled is
	// charged 0, decided under the job's lock in the same step (R5, RR6 of 2026-12-13).
	SettleMediaFile(id string, index int, cost float64, rec protocol.UsageReceipt, sign func(*protocol.UsageReceipt)) (charged float64, ok bool, err error)
	// CloseMediaJobHold returns what is left of the job's hold to the payer, once.
	CloseMediaJobHold(id string) (returned float64, err error)
	// MediaOpenHolds counts the media holds still open (pending_holds rows of img_ and vid_ jobs)
	// and what they hold: the check before a rollback (fix 8 of 2026-12-13).
	MediaOpenHolds() (MediaHolds, error)
	// PruneMedia deletes media rows past their retention, at most limit per table (fix 6 of
	// 2026-12-13): finished jobs that hold nothing, judged upstream costs, audit rows, expired
	// fetch leases and fetch byte counts of past days. It never deletes a job that still holds
	// money or has not finished, or an upstream cost not yet judged.
	PruneMedia(now time.Time, r MediaRetention, limit int) (MediaPruned, error)
	// RecordMediaFreeReceipt keeps the one $0 metering receipt of a free job (M9; fix 4 of
	// 2026-12-13): a receipt row for its payer and node at cost 0, and no wallet, ledger or
	// earnings row. ok is false when the receipt was already kept.
	RecordMediaFreeReceipt(jobID string, rec protocol.UsageReceipt) (ok bool, err error)
	// MediaGrantOpenHolds is what the media jobs a grant priced or made still hold: credits
	// that count against its credit caps until they settle or go back (fix 2 of 2026-12-13).
	MediaGrantOpenHolds(grant string) (float64, error)
	// FinishMediaJob is UpdateMediaJob for a terminal change: when fn changes the job, what is
	// left of its hold goes back in the same transaction (M6, M8).
	FinishMediaJob(id string, from []string, fn func(*MediaJob) bool) (job MediaJob, changed bool, returned float64, err error)
	// CloseTerminalMediaHolds returns up to limit holds still attached to finished jobs.
	CloseTerminalMediaHolds(limit int) (closed int, err error)
	// MediaJobsInStatus lists jobs in status whose time field (created, dispatched or ready) is
	// at or before before, for the deadline and expiry sweeps.
	// A non-empty modality lists that modality's jobs only, so one modality's backlog cannot
	// starve the other's deadlines (J6).
	MediaJobsInStatus(status, modality string, before int64, limit int) ([]MediaJob, error)
	// ClaimMediaVerify claims up to limit ready jobs whose verify try is due, one instance each.
	ClaimMediaVerify(now int64, lease time.Duration, limit int) ([]MediaJob, error)
	MediaDailyUsage(account, day string) (float64, error)
	MediaCap(account string) (cap float64, source string, set bool, err error)
	// SetMediaCap sets the account's cap now and drops any pending raise (F4a).
	SetMediaCap(account string, cap float64, source string) error
	// MediaCapPending is the account's raise waiting out its 24 hours (F4a): the new cap, who
	// asked, and when it is due (unix ms).
	MediaCapPending(account string) (cap float64, source string, dueMs int64, set bool, err error)
	// SetMediaCapPending records (or replaces) the account's pending raise.
	SetMediaCapPending(account string, cap float64, source string, dueMs int64) error
	// SetMediaCapPendingIf records the raise only while the account's cap row is still what the
	// owner read (seen), in one step: an admin change in between wins and ok is false.
	SetMediaCapPendingIf(account string, cap float64, source string, dueMs int64, seen MediaCapSeen) (ok bool, err error)
	// ClearMediaCapPending drops the account's pending raise, if any.
	ClearMediaCapPending(account string) error
	// ApplyDueMediaCap moves a pending raise that is due at nowMs into the cap, exactly once
	// across instances; applied is false when none was due.
	ApplyDueMediaCap(account string, nowMs int64) (applied bool, cap float64, source string, err error)
	HasPaidTopup(account string) (bool, error)
	// SetMediaCapIf sets the cap now (dropping any pending raise) only while the account's cap row
	// is still what the owner read (F4a): an admin change in between wins.
	SetMediaCapIf(account string, cap float64, source string, seen MediaCapSeen) (ok bool, err error)
	// MediaTopupReversedSince reports a refund or chargeback on the account at or after sinceSec
	// (unix seconds): a raise that comes due after one no longer has its paid top-up behind it.
	MediaTopupReversedSince(account string, sinceSec int64) (bool, error)
	// MediaFetchOpen admits a content fetch of n bytes for account under the open-fetch limit
	// and the day's byte budget, across instances; refused names the limit ("" = admitted).
	MediaFetchOpen(account, fetchID, day string, n int64, openLimit int, dayLimit int64, lease time.Duration) (refused string, err error)
	MediaFetchClose(account, fetchID, day string, unsent int64) error
	// MediaJobByIdem finds the payer's job of modality for an Idempotency-Key created at or
	// after since. A key is scoped to its modality (J9, 2026-12-12).
	MediaJobByIdem(payer, key, modality string, since int64) (MediaJob, bool, error)
	MediaSettingsJSON() (raw string, found bool, err error)
	SetMediaSettingsJSON(raw string) error
	AppendMediaAudit(a MediaAudit) error
	MediaAudits(limit int) ([]MediaAudit, error)
}

// MediaHolds is the open media holds, per modality, and the credits they hold.
type MediaHolds struct {
	Image, Video int
	Credits      float64
}

// MediaRetention is how long each media table keeps its rows (fix 6 of 2026-12-13).
type MediaRetention struct {
	// Jobs counts from a job's finish; UpstreamCosts from when the cost was judged; Audit from
	// the change. FetchDays is the UTC days of fetch byte counts kept, today included.
	Jobs, UpstreamCosts, Audit time.Duration
	FetchDays                  int
}

// DefaultMediaRetention is the retention the broker prunes with (docs/media-api.md, fix 6; the
// numbers await founder confirmation). Jobs and their upstream costs are money and abuse records:
// kept 400 days, past the card dispute and app store refund windows and the one-year preservation
// target of Z7. Audit rows are kept two years. Fetch leases go when they expire; fetch byte counts
// are kept for today and yesterday (a fetch returns its unsent bytes to the day it reserved them).
var DefaultMediaRetention = MediaRetention{
	Jobs: 400 * 24 * time.Hour, UpstreamCosts: 400 * 24 * time.Hour, Audit: 730 * 24 * time.Hour, FetchDays: 2,
}

// MediaPruned counts the rows one PruneMedia pass deleted, per table.
type MediaPruned struct {
	Jobs, UpstreamCosts, Audits, Fetches, FetchBytes int
}

// Add sums two passes.
func (p MediaPruned) Add(q MediaPruned) MediaPruned {
	return MediaPruned{Jobs: p.Jobs + q.Jobs, UpstreamCosts: p.UpstreamCosts + q.UpstreamCosts, Audits: p.Audits + q.Audits,
		Fetches: p.Fetches + q.Fetches, FetchBytes: p.FetchBytes + q.FetchBytes}
}

// AnyFull reports whether any table gave a whole batch of limit rows, so more may be due.
func (p MediaPruned) AnyFull(limit int) bool {
	return limit > 0 && max(p.Jobs, p.UpstreamCosts, p.Audits, p.Fetches, p.FetchBytes) >= limit
}

// Total is every row the pass deleted.
func (p MediaPruned) Total() int {
	return p.Jobs + p.UpstreamCosts + p.Audits + p.Fetches + p.FetchBytes
}

// fetchDayCutoff is the oldest UTC day whose fetch byte count is kept.
func (r MediaRetention) fetchDayCutoff(now time.Time) string {
	days := max(r.FetchDays, 1)
	return now.UTC().AddDate(0, 0, -(days - 1)).Format("2006-01-02")
}

// MediaAudit is one media settings change, applied or refused. It never holds a key or a token.
type MediaAudit struct {
	At                     int64
	Who, Setting, Old, New string
	Refused                bool
}

var errMediaNoJob = errors.New("media job not found")

// MediaFingerprint is the unsalted sha256 of a submit's length-prefixed fields: what a job stored
// before the third review fixes (T3). The broker still computes it, only to recognise such a job.
func MediaFingerprint(parts ...string) string {
	h := sha256.New()
	writeFingerprintParts(h, parts)
	return hex.EncodeToString(h.Sum(nil))
}

// MediaFingerprintKeyed is the Idempotency-Key fingerprint a job stores: HMAC-SHA256 under key
// over the same length-prefixed fields, so a stored fingerprint cannot be used to test a guessed
// prompt without the broker's secret (T3).
func MediaFingerprintKeyed(key []byte, parts ...string) string {
	h := hmac.New(sha256.New, key)
	writeFingerprintParts(h, parts)
	return hex.EncodeToString(h.Sum(nil))
}

func writeFingerprintParts(h hash.Hash, parts []string) {
	for _, p := range parts {
		h.Write([]byte(strconv.Itoa(len(p))))
		h.Write([]byte{0})
		h.Write([]byte(p))
	}
}

// stampMediaCharge writes the amount a file was charged and the station's share of it into the
// receipt and signs it (2026-12-13). Called once the charge is final, before the receipt is kept.
func stampMediaCharge(rec protocol.UsageReceipt, charged, share float64, sign func(*protocol.UsageReceipt)) protocol.UsageReceipt {
	c, s := charged, share
	rec.Charged, rec.StationShare = &c, &s
	if sign != nil {
		sign(&rec)
	}
	return rec
}

// mediaUsage is what a job counts toward its day's cap: what it charged plus what it still holds.
func mediaUsage(j MediaJob) float64 { return j.Charged + j.HeldOpen }

// paidTopupKey reports a top-up ledger key from a paid source: a Stripe checkout or an Apple
// in-app purchase (F4a). Seed, grant and admin credit carry no such key.
func paidTopupKey(k string) bool {
	return strings.HasPrefix(k, "stripe:") || strings.HasPrefix(k, "apple:")
}

// topupSession is the checkout_charges session id a paid top-up's ledger key was linked under:
// the Stripe checkout session for "stripe:<session>", "apple-txn-<id>" for "apple:<id>" (iap.go).
func topupSession(k string) string {
	if s, ok := strings.CutPrefix(k, "stripe:"); ok {
		return s
	}
	return "apple-txn-" + strings.TrimPrefix(k, "apple:")
}

func finiteNonNeg(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 }

// ---- in-memory twin -------------------------------------------------------------------------

type memMedia struct {
	settings *string
	audits   []MediaAudit
	jobs     map[string]*MediaJob
	caps     map[string]memMediaCap
	pending  map[string]memMediaCapPending
	fetches  map[string]memMediaFetch
	bytes    map[string]int64 // account|day -> fetched bytes
}

type memMediaCap struct {
	cap    float64
	source string
}

// MediaCapSeen is the account's cap row as the owner read it: Set false means no row (the
// broker default was in force).
type MediaCapSeen struct {
	Set    bool
	Cap    float64
	Source string
}

type memMediaCapPending struct {
	cap    float64
	source string
	due    int64
}

type memMediaFetch struct {
	account string
	expires int64
}

func (m *Mem) media() *memMedia {
	if m.mj == nil {
		m.mj = &memMedia{jobs: map[string]*MediaJob{}, caps: map[string]memMediaCap{},
			pending: map[string]memMediaCapPending{},
			fetches: map[string]memMediaFetch{}, bytes: map[string]int64{}}
	}
	return m.mj
}

func cloneJob(j *MediaJob) MediaJob {
	c := *j
	c.Files = append([]MediaFile(nil), j.Files...)
	return c
}

func (m *Mem) CreateMediaJob(j MediaJob, g HoldGuard, lim MediaCreateLimits) (MediaCreate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	mm := m.media()
	var out MediaCreate
	if j.IdemKey != "" {
		for _, x := range mm.jobs {
			if x.Payer == j.Payer && x.IdemKey == j.IdemKey && x.Modality == j.Modality && x.Created >= lim.IdemSince {
				out.Job = cloneJob(x)
				if x.Fingerprint == j.Fingerprint {
					out.Replay = true
				} else {
					out.IdemMismatch = true
				}
				return out, nil
			}
		}
	}
	// The grant's credit caps count its open holds (fix 2 of 2026-12-13). m.mu serializes every
	// create, so concurrent submits on one grant see each other's holds.
	if lim.Grant != "" && j.Hold > 0 {
		open := m.mediaGrantOpenLocked(lim.Grant)
		now := g.Now
		if now.IsZero() {
			now = time.Now()
		}
		m.gs.mu.Lock()
		day, month := m.gs.dayCred[lim.Grant+"|"+dayKey(now)], m.gs.monCred[lim.Grant+"|"+monthKey(now)]
		m.gs.mu.Unlock()
		if d, mo := lim.grantCapOver(day, month, open, j.Hold); d || mo {
			out.OverGrantDaily, out.OverGrantMonthly = d, mo
			return out, nil
		}
	}
	active, used := 0, 0.0
	for _, x := range mm.jobs {
		if x.Account != j.Account {
			continue
		}
		if x.Modality == j.Modality && (x.Status == MediaQueued || x.Status == MediaRunning) {
			active++
		}
		if x.Day == j.Day {
			used += mediaUsage(*x)
		}
	}
	if lim.MaxActive > 0 && active >= lim.MaxActive {
		out.OverActive = true
		return out, nil
	}
	if lim.DailyCap >= 0 && used+j.Hold > lim.DailyCap+CapEpsilon {
		out.OverDaily = true
		return out, nil
	}
	if j.Hold > lim.MaxPrice+CapEpsilon {
		out.OverMaxPrice = true
		return out, nil
	}
	if j.Hold > 0 {
		if m.wallet[j.Payer]-m.seedRemain[j.Payer] < j.Hold-CapEpsilon && m.wallet[j.Payer] >= j.Hold-CapEpsilon {
			out.SeedOnly = true
			return out, nil
		}
		res, err := m.holdGuardedLocked(j.Payer, j.ID, j.Hold, g)
		if errors.Is(err, ErrKeyLimit) {
			out.KeyLimit = true
			return out, nil
		}
		if err != nil {
			return out, err
		}
		if res.OverCap {
			out.OverCap = true
			return out, nil
		}
		if !res.OK {
			out.NoFunds = true
			return out, nil
		}
	}
	j.HeldOpen = j.Hold
	c := j
	c.Files = append([]MediaFile(nil), j.Files...)
	mm.jobs[j.ID] = &c
	out.Job, out.Created = cloneJob(&c), true
	return out, nil
}

func (m *Mem) MediaJobByID(id string) (MediaJob, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	x, ok := m.media().jobs[id]
	if !ok {
		return MediaJob{}, false, nil
	}
	return cloneJob(x), true, nil
}

func statusIn(s string, from []string) bool {
	if len(from) == 0 {
		return true
	}
	for _, f := range from {
		if s == f {
			return true
		}
	}
	return false
}

func (m *Mem) UpdateMediaJob(id string, from []string, fn func(*MediaJob) bool) (MediaJob, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	x, ok := m.media().jobs[id]
	if !ok || !statusIn(x.Status, from) {
		if ok {
			return cloneJob(x), false, nil
		}
		return MediaJob{}, false, nil
	}
	c := cloneJob(x)
	if !fn(&c) {
		return cloneJob(x), false, nil
	}
	*x = c
	return cloneJob(x), true, nil
}

func (m *Mem) SettleMediaFile(id string, index int, cost float64, rec protocol.UsageReceipt, sign func(*protocol.UsageReceipt)) (float64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	x, ok := m.media().jobs[id]
	if !ok || index < 0 || index >= len(x.Files) || x.Files[index].Resolved() {
		return 0, false, nil
	}
	ph, held := m.pendingHolds[id]
	if !held {
		x.Files[index].Settled = true // no hold row: no money moves, ever (M6)
		return 0, false, nil
	}
	if mediaTwinSettled(x.Files, index) {
		cost = 0 // a duplicate of a file already settled (R5, RR6)
	}
	cost = math.Max(0, math.Min(cost, ph.amount))
	if rec.RequestID != "" && m.settled[rec.RequestID] {
		return 0, false, nil
	}
	if rec.RequestID != "" {
		m.settled[rec.RequestID] = true
	}
	ph.amount -= cost
	m.pendingHolds[id] = ph
	m.spend[x.Payer] += cost
	earn := cost * x.Share // media never draws seed and pays the full share (M10)
	rec = stampMediaCharge(rec, cost, earn, sign)
	m.earnings[x.Node] += earn
	m.entries = append(m.entries, Entry{RequestID: rec.RequestID, User: x.Payer, Node: x.Node,
		Model: rec.ServedModel(), Cost: cost, OwnerShare: earn, TS: rec.TS})
	m.appendLedgerLocked(x.Payer, "consumer", KindHoldRelease, cost, "", StatePosted, rec.RequestID, rec.TS)
	m.appendLedgerLocked(x.Payer, "consumer", KindSpend, -cost, "spend:"+rec.RequestID, StatePosted, rec.RequestID, rec.TS)
	if x.StationAcct != "" && earn > 0 {
		m.addLotForAccountLocked(x.Node, x.StationAcct, rec.RequestID, earn, false, time.Now())
	}
	m.retainReceiptLocked(rec)
	x.Files[index].Settled, x.Files[index].Cost = true, cost
	x.Charged += cost
	x.HeldOpen = math.Max(0, x.HeldOpen-cost)
	// The charge moves from the grant's open holds to its credits in the same step, so its cap
	// measure never dips (M10, fix 2 of 2026-12-13).
	if gid := mediaJobGrant(*x); gid != "" && cost > 0 {
		now := time.Now()
		m.gs.mu.Lock()
		m.gs.dayCred[gid+"|"+dayKey(now)] += cost
		m.gs.monCred[gid+"|"+monthKey(now)] += cost
		m.gs.mu.Unlock()
	}
	return cost, true, nil
}

func (m *Mem) MediaOpenHolds() (MediaHolds, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out MediaHolds
	for id, ph := range m.pendingHolds {
		switch {
		case strings.HasPrefix(id, "img_"):
			out.Image++
		case strings.HasPrefix(id, "vid_"):
			out.Video++
		default:
			continue
		}
		out.Credits += ph.amount
	}
	return out, nil
}

func (m *Mem) PruneMedia(now time.Time, r MediaRetention, limit int) (MediaPruned, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out MediaPruned
	mm := m.media()
	jobCut := now.Add(-r.Jobs).UnixMilli()
	for id, x := range mm.jobs {
		if out.Jobs >= limit {
			break
		}
		if _, held := m.pendingHolds[id]; held || !MediaTerminal(x.Status) || x.Finished <= 0 || x.Finished > jobCut || x.HeldOpen > 0 {
			continue
		}
		delete(mm.jobs, id)
		out.Jobs++
	}
	costCut := now.Add(-r.UpstreamCosts).UnixMilli()
	for id, c := range m.underwater().costs {
		if out.UpstreamCosts >= limit {
			break
		}
		if c.State != MediaCostOpen && c.At <= costCut {
			delete(m.underwater().costs, id)
			out.UpstreamCosts++
		}
	}
	auditCut := now.Add(-r.Audit).UnixMilli()
	kept := mm.audits[:0]
	for _, a := range mm.audits {
		if a.At <= auditCut && out.Audits < limit {
			out.Audits++
			continue
		}
		kept = append(kept, a)
	}
	mm.audits = kept
	nowMs := now.UnixMilli()
	for id, f := range mm.fetches {
		if out.Fetches >= limit {
			break
		}
		if f.expires <= nowMs {
			delete(mm.fetches, id)
			out.Fetches++
		}
	}
	dayCut := r.fetchDayCutoff(now)
	for k := range mm.bytes {
		if out.FetchBytes >= limit {
			break
		}
		if i := strings.LastIndexByte(k, '|'); i >= 0 && k[i+1:] < dayCut {
			delete(mm.bytes, k)
			out.FetchBytes++
		}
	}
	return out, nil
}

func (m *Mem) RecordMediaFreeReceipt(jobID string, rec protocol.UsageReceipt) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	x, ok := m.media().jobs[jobID]
	if !ok || rec.RequestID == "" || m.settled[rec.RequestID] {
		return false, nil
	}
	m.settled[rec.RequestID] = true
	m.entries = append(m.entries, Entry{RequestID: rec.RequestID, User: x.Payer, Node: x.Node, Model: rec.ServedModel(), TS: rec.TS})
	m.retainReceiptLocked(rec)
	return true, nil
}

func (m *Mem) MediaGrantOpenHolds(grant string) (float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.mediaGrantOpenLocked(grant), nil
}

func (m *Mem) mediaGrantOpenLocked(grant string) float64 {
	if grant == "" {
		return 0
	}
	open := 0.0
	for _, x := range m.media().jobs {
		if x.HeldOpen > 0 && mediaJobGrant(*x) == grant {
			open += x.HeldOpen
		}
	}
	return open
}

func (m *Mem) CloseMediaJobHold(id string) (float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closeMediaHoldLocked(id), nil
}

func (m *Mem) closeMediaHoldLocked(id string) float64 {
	x, ok := m.media().jobs[id]
	ph, held := m.pendingHolds[id]
	if ok {
		x.HeldOpen = 0
	}
	if !held {
		return 0
	}
	delete(m.pendingHolds, id)
	m.wallet[ph.user] += ph.amount
	m.appendLedgerLocked(ph.user, "consumer", KindHoldRelease, ph.amount, "release:"+id, StatePosted, id, 0)
	return ph.amount
}

func (m *Mem) FinishMediaJob(id string, from []string, fn func(*MediaJob) bool) (MediaJob, bool, float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	x, ok := m.media().jobs[id]
	if !ok {
		return MediaJob{}, false, 0, nil
	}
	if !statusIn(x.Status, from) {
		return cloneJob(x), false, 0, nil
	}
	c := cloneJob(x)
	if !fn(&c) {
		return cloneJob(x), false, 0, nil
	}
	*x = c
	back := m.closeMediaHoldLocked(id)
	return cloneJob(x), true, back, nil
}

func (m *Mem) CloseTerminalMediaHolds(limit int) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for id, x := range m.media().jobs {
		if n >= limit {
			break
		}
		if !MediaTerminal(x.Status) {
			continue
		}
		if _, held := m.pendingHolds[id]; !held && x.HeldOpen <= 0 {
			continue
		}
		m.closeMediaHoldLocked(id)
		n++
	}
	return n, nil
}

func mediaTimeOf(j *MediaJob, status string) int64 {
	switch status {
	case MediaRunning:
		return j.Dispatched
	case MediaReady:
		return j.Ready
	}
	return j.Created
}

func (m *Mem) MediaJobsInStatus(status, modality string, before int64, limit int) ([]MediaJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []MediaJob
	for _, x := range m.media().jobs {
		if x.Status == status && (modality == "" || x.Modality == modality) && mediaTimeOf(x, status) <= before {
			out = append(out, cloneJob(x))
		}
	}
	sort.Slice(out, func(i, k int) bool { return out[i].ID < out[k].ID })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Mem) ClaimMediaVerify(now int64, lease time.Duration, limit int) ([]MediaJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []MediaJob
	for _, x := range m.media().jobs {
		if x.Status == MediaReady && x.VerifyAt > 0 && x.VerifyAt <= now && x.VerifyClaim <= now {
			x.VerifyClaim = now + lease.Milliseconds()
			out = append(out, cloneJob(x))
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (m *Mem) MediaDailyUsage(account, day string) (float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	used := 0.0
	for _, x := range m.media().jobs {
		if x.Account == account && x.Day == day {
			used += mediaUsage(*x)
		}
	}
	return used, nil
}

func (m *Mem) MediaCap(account string) (float64, string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.media().caps[account]
	return c.cap, c.source, ok, nil
}

func (m *Mem) SetMediaCap(account string, cap float64, source string) error {
	if !finiteNonNeg(cap) {
		return errors.New("media cap must be a finite number >= 0")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.media().caps[account] = memMediaCap{cap: cap, source: source}
	delete(m.media().pending, account)
	return nil
}

func (m *Mem) MediaCapPending(account string) (float64, string, int64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.media().pending[account]
	return p.cap, p.source, p.due, ok, nil
}

func (m *Mem) SetMediaCapPending(account string, cap float64, source string, dueMs int64) error {
	if !finiteNonNeg(cap) {
		return errors.New("media cap must be a finite number >= 0")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.media().pending[account] = memMediaCapPending{cap: cap, source: source, due: dueMs}
	return nil
}

func (m *Mem) SetMediaCapPendingIf(account string, cap float64, source string, dueMs int64, seen MediaCapSeen) (bool, error) {
	if !finiteNonNeg(cap) {
		return false, errors.New("media cap must be a finite number >= 0")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c, set := m.media().caps[account]
	if set != seen.Set || (set && (c.cap != seen.Cap || c.source != seen.Source)) {
		return false, nil
	}
	m.media().pending[account] = memMediaCapPending{cap: cap, source: source, due: dueMs}
	return true, nil
}

func (m *Mem) ClearMediaCapPending(account string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.media().pending, account)
	return nil
}

func (m *Mem) ApplyDueMediaCap(account string, nowMs int64) (bool, float64, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.media().pending[account]
	if !ok || p.due > nowMs {
		return false, 0, "", nil
	}
	delete(m.media().pending, account)
	m.media().caps[account] = memMediaCap{cap: p.cap, source: p.source}
	return true, p.cap, p.source, nil
}

func (m *Mem) SetMediaCapIf(account string, cap float64, source string, seen MediaCapSeen) (bool, error) {
	if !finiteNonNeg(cap) {
		return false, errors.New("media cap must be a finite number >= 0")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c, set := m.media().caps[account]
	if set != seen.Set || (set && (c.cap != seen.Cap || c.source != seen.Source)) {
		return false, nil
	}
	m.media().caps[account] = memMediaCap{cap: cap, source: source}
	delete(m.media().pending, account)
	return true, nil
}

func (m *Mem) MediaTopupReversedSince(account string, sinceSec int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.ledger {
		if r.Holder == account && (r.Kind == KindRefund || r.Kind == KindChargeback) && r.TS >= sinceSec {
			return true, nil
		}
	}
	return false, nil
}

// HasPaidTopup reports a Stripe or Apple top-up on the account that still stands (F4, F4a; fix 3
// of 2026-12-13): its charge has had nothing refunded or charged back. A top-up whose charge was
// never mapped (LinkCharge failed) counts only while the account has no refund or chargeback.
func (m *Mem) HasPaidTopup(account string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	reversed := false
	for _, r := range m.ledger {
		if r.Holder == account && (r.Kind == KindRefund || r.Kind == KindChargeback) {
			reversed = true
		}
	}
	for _, r := range m.ledger {
		if r.Holder != account || r.Kind != KindTopup || !paidTopupKey(r.IdemKey) {
			continue
		}
		mapped, recovered := false, 0.0
		for ref, c := range m.charges {
			if c.sessionID == topupSession(r.IdemKey) {
				mapped = true
				recovered = math.Max(recovered, m.recoveredOnCharge[ref])
			}
		}
		if mapped && recovered <= CapEpsilon || !mapped && !reversed {
			return true, nil
		}
	}
	return false, nil
}

func (m *Mem) MediaFetchOpen(account, fetchID, day string, n int64, openLimit int, dayLimit int64, lease time.Duration) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	mm := m.media()
	now := time.Now().UnixMilli()
	open := 0
	for id, f := range mm.fetches {
		if f.expires <= now {
			delete(mm.fetches, id)
			continue
		}
		if f.account == account {
			open++
		}
	}
	if open >= openLimit {
		return MediaRefusedOpen, nil
	}
	k := account + "|" + day
	if mm.bytes[k]+n > dayLimit {
		return MediaRefusedBytes, nil
	}
	mm.bytes[k] += n
	mm.fetches[fetchID] = memMediaFetch{account: account, expires: now + lease.Milliseconds()}
	return "", nil
}

func (m *Mem) MediaFetchClose(account, fetchID, day string, unsent int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	mm := m.media()
	delete(mm.fetches, fetchID)
	k := account + "|" + day
	if unsent > 0 {
		mm.bytes[k] -= min(unsent, mm.bytes[k])
	}
	return nil
}

// Refusal reasons MediaFetchOpen returns (D5, Z5).
const (
	MediaRefusedOpen  = "too many media downloads at once - wait for one to finish"
	MediaRefusedBytes = "daily media download limit reached - it resets at 00:00 UTC"
)

func (m *Mem) MediaJobByIdem(payer, key, modality string, since int64) (MediaJob, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var best *MediaJob
	for _, x := range m.media().jobs {
		if x.Payer == payer && x.IdemKey == key && key != "" && x.Modality == modality && x.Created >= since && (best == nil || x.Created > best.Created) {
			best = x
		}
	}
	if best == nil {
		return MediaJob{}, false, nil
	}
	return cloneJob(best), true, nil
}

func (m *Mem) MediaSettingsJSON() (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.media().settings; s != nil {
		return *s, true, nil
	}
	return "", false, nil
}

func (m *Mem) SetMediaSettingsJSON(raw string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.media().settings = &raw
	return nil
}

func (m *Mem) AppendMediaAudit(a MediaAudit) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.media().audits = append(m.media().audits, a)
	return nil
}

func (m *Mem) MediaAudits(limit int) ([]MediaAudit, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.media().audits
	out := make([]MediaAudit, 0, len(a))
	for i := len(a) - 1; i >= 0 && (limit <= 0 || len(out) < limit); i-- {
		out = append(out, a[i])
	}
	return out, nil
}

// mediaTwinSettled reports whether another file of the job with the same sha256 is already
// settled: such a file is a duplicate and is charged 0 (R5, A10). The stores call it under the
// job's lock, in the settle itself, so two twins settling at once are billed once (RR6).
func mediaTwinSettled(files []MediaFile, index int) bool {
	sha := files[index].SHA256
	for i, g := range files {
		if i != index && sha != "" && g.SHA256 == sha && g.Settled {
			return true
		}
	}
	return false
}

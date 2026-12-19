package store

// media_jobs_postgres.go: the Postgres media job store (media_jobs.go has the contract).

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"time"

	"rogerai.fm/roger/v7/internal/protocol"
)

// mediaSchema is appended to schema (NewPostgres). Every statement is idempotent.
const mediaSchema = `
CREATE TABLE IF NOT EXISTS rogerai.media_jobs (
    id            TEXT PRIMARY KEY,
    payer         TEXT NOT NULL,
    account       TEXT NOT NULL,
    grant_id      TEXT NOT NULL DEFAULT '',
    node          TEXT NOT NULL,
    station_acct  TEXT NOT NULL DEFAULT '',
    model         TEXT NOT NULL,
    modality      TEXT NOT NULL,
    status        TEXT NOT NULL,
    reason        TEXT NOT NULL DEFAULT '',
    prompt        TEXT NOT NULL DEFAULT '',
    size          TEXT NOT NULL DEFAULT '',
    n             INT NOT NULL DEFAULT 1,
    idem_key      TEXT NOT NULL DEFAULT '',
    fingerprint   TEXT NOT NULL DEFAULT '',
    day           TEXT NOT NULL,
    price_out     DOUBLE PRECISION NOT NULL,
    min_per_file  DOUBLE PRECISION NOT NULL,
    share         DOUBLE PRECISION NOT NULL,
    hold          DOUBLE PRECISION NOT NULL,
    held_open     DOUBLE PRECISION NOT NULL,
    charged       DOUBLE PRECISION NOT NULL DEFAULT 0,
    created_ms    BIGINT NOT NULL,
    dispatched_ms BIGINT NOT NULL DEFAULT 0,
    ready_ms      BIGINT NOT NULL DEFAULT 0,
    finished_ms   BIGINT NOT NULL DEFAULT 0,
    verify_try    INT NOT NULL DEFAULT 0,
    verify_at     BIGINT NOT NULL DEFAULT 0,
    verify_claim  BIGINT NOT NULL DEFAULT 0,
    files         JSONB NOT NULL DEFAULT '[]');
-- added_grant (the grant that priced the job, M10) is added by ensureColumns (migrate_columns.go).
CREATE INDEX IF NOT EXISTS media_jobs_account_day ON rogerai.media_jobs (account, day);
CREATE INDEX IF NOT EXISTS media_jobs_status ON rogerai.media_jobs (status, created_ms);
CREATE INDEX IF NOT EXISTS media_jobs_idem ON rogerai.media_jobs (payer, idem_key) WHERE idem_key<>'';
CREATE INDEX IF NOT EXISTS media_jobs_verify ON rogerai.media_jobs (verify_at) WHERE status='ready' AND verify_at>0;
-- Jobs still holding money: few at any time, read by the grant cap check (fix 2 of 2026-12-13).
CREATE INDEX IF NOT EXISTS media_jobs_open_hold ON rogerai.media_jobs (held_open) WHERE held_open>0;
CREATE TABLE IF NOT EXISTS rogerai.media_settings (
    id   INT PRIMARY KEY,
    body TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS rogerai.media_audit (
    id      BIGSERIAL PRIMARY KEY,
    at_ms   BIGINT NOT NULL,
    who     TEXT NOT NULL,
    setting TEXT NOT NULL,
    old_v   TEXT NOT NULL DEFAULT '',
    new_v   TEXT NOT NULL DEFAULT '',
    refused BOOLEAN NOT NULL DEFAULT false);
CREATE TABLE IF NOT EXISTS rogerai.media_caps (
    account    TEXT PRIMARY KEY,
    cap        DOUBLE PRECISION NOT NULL,
    source     TEXT NOT NULL,
    updated_ms BIGINT NOT NULL);
CREATE TABLE IF NOT EXISTS rogerai.media_upstream_costs (
    job_id   TEXT PRIMARY KEY,
    node     TEXT NOT NULL,
    reported DOUBLE PRECISION NOT NULL,
    earned   DOUBLE PRECISION NOT NULL DEFAULT 0,
    state    TEXT NOT NULL,
    at_ms    BIGINT NOT NULL);
CREATE INDEX IF NOT EXISTS media_upstream_costs_node ON rogerai.media_upstream_costs (node, at_ms);
CREATE TABLE IF NOT EXISTS rogerai.media_offair (
    node        TEXT PRIMARY KEY,
    off         BOOLEAN NOT NULL,
    at_ms       BIGINT NOT NULL,
    reason      TEXT NOT NULL DEFAULT '',
    offer_fp    TEXT NOT NULL DEFAULT '',
    on_since_ms BIGINT NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS rogerai.media_blocks (
    block_id   TEXT PRIMARY KEY,
    account    TEXT NOT NULL,
    node       TEXT NOT NULL,
    created_ms BIGINT NOT NULL,
    private    BOOLEAN NOT NULL DEFAULT false,
    UNIQUE (account, node));
CREATE TABLE IF NOT EXISTS rogerai.media_cap_pending (
    account    TEXT PRIMARY KEY,
    cap        DOUBLE PRECISION NOT NULL,
    source     TEXT NOT NULL,
    due_ms     BIGINT NOT NULL,
    asked_ms   BIGINT NOT NULL);
CREATE TABLE IF NOT EXISTS rogerai.media_fetches (
    fetch_id   TEXT PRIMARY KEY,
    account    TEXT NOT NULL,
    expires_ms BIGINT NOT NULL);
CREATE INDEX IF NOT EXISTS media_fetches_account ON rogerai.media_fetches (account);
-- Read by PruneMedia (fix 6 of 2026-12-13).
CREATE INDEX IF NOT EXISTS media_fetches_expires ON rogerai.media_fetches (expires_ms);
CREATE INDEX IF NOT EXISTS media_audit_at ON rogerai.media_audit (at_ms);
CREATE INDEX IF NOT EXISTS media_upstream_costs_at ON rogerai.media_upstream_costs (at_ms) WHERE state<>'open';
CREATE TABLE IF NOT EXISTS rogerai.media_fetch_bytes (
    account TEXT NOT NULL,
    day     TEXT NOT NULL,
    bytes   BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (account, day));
CREATE INDEX IF NOT EXISTS media_fetch_bytes_day ON rogerai.media_fetch_bytes (day);
`

const mediaCols = `id,payer,account,grant_id,node,station_acct,model,modality,status,reason,prompt,size,n,
	idem_key,fingerprint,day,price_out,min_per_file,share,hold,held_open,charged,created_ms,dispatched_ms,
	ready_ms,finished_ms,verify_try,verify_at,verify_claim,files,added_grant,seconds,max_seconds,aspect,
	resolution,audio`

type rowScanner interface{ Scan(dest ...any) error }

func scanMediaJob(r rowScanner) (MediaJob, error) {
	var j MediaJob
	var files []byte
	err := r.Scan(&j.ID, &j.Payer, &j.Account, &j.GrantID, &j.Node, &j.StationAcct, &j.Model, &j.Modality,
		&j.Status, &j.Reason, &j.Prompt, &j.Size, &j.N, &j.IdemKey, &j.Fingerprint, &j.Day, &j.PriceOut,
		&j.MinPerFile, &j.Share, &j.Hold, &j.HeldOpen, &j.Charged, &j.Created, &j.Dispatched, &j.Ready,
		&j.Finished, &j.VerifyTry, &j.VerifyAt, &j.VerifyClaim, &files, &j.AddedGrant, &j.Seconds, &j.MaxSeconds,
		&j.Aspect, &j.Resolution, &j.Audio)
	if err != nil {
		return j, err
	}
	if len(files) > 0 {
		if err := json.Unmarshal(files, &j.Files); err != nil {
			return j, err
		}
	}
	return j, nil
}

func writeMediaJob(tx *sql.Tx, j MediaJob, insert bool) error {
	files, err := json.Marshal(j.Files)
	if err != nil {
		return err
	}
	if j.Files == nil {
		files = []byte("[]")
	}
	if insert {
		_, err = tx.Exec(`INSERT INTO rogerai.media_jobs (`+mediaCols+`) VALUES
			($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,
			$32,$33,$34,$35,$36)`,
			j.ID, j.Payer, j.Account, j.GrantID, j.Node, j.StationAcct, j.Model, j.Modality, j.Status, j.Reason,
			j.Prompt, j.Size, j.N, j.IdemKey, j.Fingerprint, j.Day, j.PriceOut, j.MinPerFile, j.Share, j.Hold,
			j.HeldOpen, j.Charged, j.Created, j.Dispatched, j.Ready, j.Finished, j.VerifyTry, j.VerifyAt,
			j.VerifyClaim, files, j.AddedGrant, j.Seconds, j.MaxSeconds, j.Aspect, j.Resolution, j.Audio)
		return err
	}
	_, err = tx.Exec(`UPDATE rogerai.media_jobs SET status=$2,reason=$3,prompt=$4,dispatched_ms=$5,ready_ms=$6,
		finished_ms=$7,verify_try=$8,verify_at=$9,verify_claim=$10,files=$11,node=$12,station_acct=$13 WHERE id=$1`,
		j.ID, j.Status, j.Reason, j.Prompt, j.Dispatched, j.Ready, j.Finished, j.VerifyTry, j.VerifyAt,
		j.VerifyClaim, files, j.Node, j.StationAcct)
	return err
}

// lockMediaAccount serializes the create transactions of one account, so concurrent submits
// cannot jointly pass the job limit or the daily cap (F4).
func lockMediaAccount(tx *sql.Tx, account string) error {
	_, err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext('rogerai.media:' || $1))`, account)
	return err
}

func (p *Postgres) CreateMediaJob(j MediaJob, g HoldGuard, lim MediaCreateLimits) (MediaCreate, error) {
	var out MediaCreate
	tx, err := p.db.Begin()
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err := lockMediaAccount(tx, j.Account); err != nil {
		return out, err
	}
	if j.Payer != j.Account {
		if err := lockMediaAccount(tx, j.Payer); err != nil {
			return out, err
		}
	}
	if j.IdemKey != "" {
		row := tx.QueryRow(`SELECT `+mediaCols+` FROM rogerai.media_jobs
			WHERE payer=$1 AND idem_key=$2 AND modality=$4 AND created_ms>=$3 ORDER BY created_ms DESC LIMIT 1`, j.Payer, j.IdemKey, lim.IdemSince, j.Modality)
		switch x, err := scanMediaJob(row); err {
		case nil:
			out.Job = x
			if x.Fingerprint == j.Fingerprint {
				out.Replay = true
			} else {
				out.IdemMismatch = true
			}
			return out, tx.Commit()
		case sql.ErrNoRows:
		default:
			return out, err
		}
	}
	// The grant's credit caps count its open holds (fix 2 of 2026-12-13). A per-grant lock, taken
	// after the account locks, serializes the creates of every account that added the grant.
	if lim.Grant != "" && j.Hold > 0 && (lim.GrantDailyCap > 0 || lim.GrantMonthlyCap > 0) {
		if err := lockMediaAccount(tx, "grant:"+lim.Grant); err != nil {
			return out, err
		}
		now := g.Now
		if now.IsZero() {
			now = time.Now()
		}
		var day, month, open float64
		if err := tx.QueryRow(`SELECT
			COALESCE((SELECT credits FROM rogerai.grant_usage WHERE grant_id=$1 AND bucket=$2),0),
			COALESCE((SELECT credits FROM rogerai.grant_usage WHERE grant_id=$1 AND bucket=$3),0),
			COALESCE((SELECT SUM(held_open) FROM rogerai.media_jobs WHERE held_open>0 AND
				(grant_id=$1 OR (grant_id='' AND added_grant=$1))),0)`,
			lim.Grant, dayKey(now), monthKey(now)).Scan(&day, &month, &open); err != nil {
			return out, err
		}
		if d, mo := lim.grantCapOver(day, month, open, j.Hold); d || mo {
			out.OverGrantDaily, out.OverGrantMonthly = d, mo
			return out, tx.Commit()
		}
	}
	var active int
	var used float64
	if err := tx.QueryRow(`SELECT
		(SELECT COUNT(*) FROM rogerai.media_jobs WHERE account=$1 AND modality=$2 AND status IN ('queued','running')),
		(SELECT COALESCE(SUM(charged+held_open),0) FROM rogerai.media_jobs WHERE account=$1 AND day=$3)`,
		j.Account, j.Modality, j.Day).Scan(&active, &used); err != nil {
		return out, err
	}
	if lim.MaxActive > 0 && active >= lim.MaxActive {
		out.OverActive = true
		return out, tx.Commit()
	}
	if lim.DailyCap >= 0 && used+j.Hold > lim.DailyCap+CapEpsilon {
		out.OverDaily = true
		return out, tx.Commit()
	}
	if j.Hold > lim.MaxPrice+CapEpsilon {
		out.OverMaxPrice = true
		return out, tx.Commit()
	}
	if j.Hold > 0 {
		var bal, seed float64
		switch err := tx.QueryRow(`SELECT balance, seed_remaining FROM rogerai.wallet WHERE usr=$1 FOR UPDATE`, j.Payer).Scan(&bal, &seed); err {
		case nil:
		case sql.ErrNoRows:
			out.NoFunds = true
			return out, tx.Commit()
		default:
			return out, err
		}
		if bal >= j.Hold-CapEpsilon && bal-seed < j.Hold-CapEpsilon {
			out.SeedOnly = true
			return out, tx.Commit()
		}
		res, err := p.holdGuardedTx(tx, j.Payer, j.ID, j.Hold, g)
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
	if err := writeMediaJob(tx, j, true); err != nil {
		return out, err
	}
	out.Job, out.Created = j, true
	return out, tx.Commit()
}

func (p *Postgres) MediaJobByID(id string) (MediaJob, bool, error) {
	j, err := scanMediaJob(p.db.QueryRow(`SELECT `+mediaCols+` FROM rogerai.media_jobs WHERE id=$1`, id))
	if err == sql.ErrNoRows {
		return MediaJob{}, false, nil
	}
	return j, err == nil, err
}

func (p *Postgres) UpdateMediaJob(id string, from []string, fn func(*MediaJob) bool) (MediaJob, bool, error) {
	tx, err := p.db.Begin()
	if err != nil {
		return MediaJob{}, false, err
	}
	defer tx.Rollback()
	j, err := scanMediaJob(tx.QueryRow(`SELECT `+mediaCols+` FROM rogerai.media_jobs WHERE id=$1 FOR UPDATE`, id))
	if err == sql.ErrNoRows {
		return MediaJob{}, false, nil
	}
	if err != nil {
		return MediaJob{}, false, err
	}
	if !statusIn(j.Status, from) {
		return j, false, nil
	}
	c := j
	c.Files = append([]MediaFile(nil), j.Files...)
	if !fn(&c) {
		return j, false, nil
	}
	if err := writeMediaJob(tx, c, false); err != nil {
		return j, false, err
	}
	return c, true, tx.Commit()
}

func (p *Postgres) SettleMediaFile(id string, index int, cost float64, rec protocol.UsageReceipt, sign func(*protocol.UsageReceipt)) (float64, bool, error) {
	tx, err := p.db.Begin()
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	j, err := scanMediaJob(tx.QueryRow(`SELECT `+mediaCols+` FROM rogerai.media_jobs WHERE id=$1 FOR UPDATE`, id))
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	if index < 0 || index >= len(j.Files) || j.Files[index].Resolved() {
		return 0, false, nil
	}
	var held float64
	switch err := tx.QueryRow(`SELECT amount FROM rogerai.pending_holds WHERE request_id=$1 FOR UPDATE`, id).Scan(&held); err {
	case sql.ErrNoRows:
		j.Files[index].Settled = true // no hold row: no money moves, ever (M6)
		if err := writeMediaJob(tx, j, false); err != nil {
			return 0, false, err
		}
		return 0, false, tx.Commit()
	case nil:
	default:
		return 0, false, err
	}
	if mediaTwinSettled(j.Files, index) {
		cost = 0 // a duplicate of a file already settled, decided under the row lock (R5, RR6)
	}
	cost = math.Max(0, math.Min(cost, held))
	// Media is paid from paid funds only (M10): the seed drawdown chat uses never runs here, and
	// the station earns its full share of every charge.
	earn := cost * j.Share
	rec = stampMediaCharge(rec, cost, earn, sign)
	if won, _, err := p.claimReceipt(tx, j.Payer, j.Node, cost, rec); err != nil {
		return 0, false, err
	} else if !won {
		return 0, false, tx.Commit()
	}
	if _, err := tx.Exec(`UPDATE rogerai.pending_holds SET amount=amount-$2 WHERE request_id=$1`, id, cost); err != nil {
		return 0, false, err
	}
	if _, err := tx.Exec(`INSERT INTO rogerai.earnings(node,balance) VALUES($1,$2)
		ON CONFLICT (node) DO UPDATE SET balance=rogerai.earnings.balance+$2`, j.Node, earn); err != nil {
		return 0, false, err
	}
	if err := p.fillEarnShare(tx, j.Payer, j.Node, cost, rec, earn); err != nil {
		return 0, false, err
	}
	if err := appendLedger(tx, j.Payer, "consumer", KindHoldRelease, cost, "release:"+rec.RequestID, StatePosted, rec.RequestID, rec.TS); err != nil {
		return 0, false, err
	}
	if err := appendLedger(tx, j.Payer, "consumer", KindSpend, -cost, "spend:"+rec.RequestID, StatePosted, rec.RequestID, rec.TS); err != nil {
		return 0, false, err
	}
	if j.StationAcct != "" && earn > 0 {
		if err := p.addLotForAccount(tx, j.Node, j.StationAcct, rec.RequestID, earn, false, time.Now()); err != nil {
			return 0, false, err
		}
	}
	j.Files[index].Settled, j.Files[index].Cost = true, cost
	if _, err := tx.Exec(`UPDATE rogerai.media_jobs SET charged=charged+$2, held_open=GREATEST(held_open-$2,0) WHERE id=$1`, id, cost); err != nil {
		return 0, false, err
	}
	// The charge moves from the grant's open holds to its credits in the same transaction, so its
	// cap measure never dips (M10, fix 2 of 2026-12-13).
	if gid := mediaJobGrant(j); gid != "" && cost > 0 {
		now := time.Now()
		for _, win := range []string{dayKey(now), monthKey(now)} {
			if _, err := tx.Exec(`INSERT INTO rogerai.grant_usage(grant_id,bucket,tokens,credits) VALUES($1,$2,0,$3)
				ON CONFLICT (grant_id,bucket) DO UPDATE SET credits=rogerai.grant_usage.credits+$3`, gid, win, cost); err != nil {
				return 0, false, err
			}
		}
	}
	if err := writeMediaJob(tx, j, false); err != nil {
		return 0, false, err
	}
	return cost, true, tx.Commit()
}

func (p *Postgres) MediaOpenHolds() (MediaHolds, error) {
	var out MediaHolds
	err := p.db.QueryRow(`SELECT COUNT(*) FILTER (WHERE left(request_id,4)='img_'),
		COUNT(*) FILTER (WHERE left(request_id,4)='vid_'), COALESCE(SUM(amount),0)
		FROM rogerai.pending_holds WHERE left(request_id,4) IN ('img_','vid_')`).Scan(&out.Image, &out.Video, &out.Credits)
	return out, err
}

func (p *Postgres) PruneMedia(now time.Time, r MediaRetention, limit int) (MediaPruned, error) {
	var out MediaPruned
	jobCut := now.Add(-r.Jobs).UnixMilli()
	steps := []struct {
		n    *int
		q    string
		args []any
	}{
		// A job goes only once it is finished, past its retention, and holds nothing: no
		// held_open and no hold row (M6). created_ms bounds the scan by the status index.
		{&out.Jobs, `DELETE FROM rogerai.media_jobs WHERE id IN (SELECT j.id FROM rogerai.media_jobs j
			WHERE j.status IN ('expired','failed','cancelled') AND j.created_ms<=$1 AND j.finished_ms>0
			AND j.finished_ms<=$1 AND j.held_open=0
			AND NOT EXISTS (SELECT 1 FROM rogerai.pending_holds h WHERE h.request_id=j.id) LIMIT $2)`,
			[]any{jobCut, limit}},
		{&out.UpstreamCosts, `DELETE FROM rogerai.media_upstream_costs WHERE job_id IN (SELECT job_id
			FROM rogerai.media_upstream_costs WHERE state<>'open' AND at_ms<=$1 LIMIT $2)`,
			[]any{now.Add(-r.UpstreamCosts).UnixMilli(), limit}},
		{&out.Audits, `DELETE FROM rogerai.media_audit WHERE id IN (SELECT id FROM rogerai.media_audit
			WHERE at_ms<=$1 LIMIT $2)`, []any{now.Add(-r.Audit).UnixMilli(), limit}},
		{&out.Fetches, `DELETE FROM rogerai.media_fetches WHERE fetch_id IN (SELECT fetch_id
			FROM rogerai.media_fetches WHERE expires_ms<=$1 LIMIT $2)`, []any{now.UnixMilli(), limit}},
		{&out.FetchBytes, `DELETE FROM rogerai.media_fetch_bytes WHERE (account,day) IN (SELECT account,day
			FROM rogerai.media_fetch_bytes WHERE day<$1 LIMIT $2)`, []any{r.fetchDayCutoff(now), limit}},
	}
	for _, st := range steps {
		res, err := p.db.Exec(st.q, st.args...)
		if err != nil {
			return out, err
		}
		n, _ := res.RowsAffected()
		*st.n = int(n)
	}
	return out, nil
}

func (p *Postgres) RecordMediaFreeReceipt(jobID string, rec protocol.UsageReceipt) (bool, error) {
	if rec.RequestID == "" {
		return false, nil
	}
	rj, err := json.Marshal(rec)
	if err != nil {
		return false, err
	}
	res, err := p.db.Exec(`INSERT INTO rogerai.receipts
		(request_id,usr,node,model,prompt_tokens,completion_tokens,cost,owner_share,ts,receipt,grant_id,relay_request_id)
		SELECT $1,payer,node,$3,0,0,0,0,$4,$5,$6,NULL FROM rogerai.media_jobs WHERE id=$2
		ON CONFLICT (request_id) DO NOTHING`,
		rec.RequestID, jobID, rec.ServedModel(), rec.TS, rj, nullStr(rec.GrantID))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (p *Postgres) MediaGrantOpenHolds(grant string) (float64, error) {
	if grant == "" {
		return 0, nil
	}
	var open float64
	err := p.db.QueryRow(`SELECT COALESCE(SUM(held_open),0) FROM rogerai.media_jobs WHERE held_open>0 AND
		(grant_id=$1 OR (grant_id='' AND added_grant=$1))`, grant).Scan(&open)
	return open, err
}

func (p *Postgres) CloseMediaJobHold(id string) (float64, error) {
	tx, err := p.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	amount, err := closeMediaHoldTx(tx, id)
	if err != nil {
		return 0, err
	}
	return amount, tx.Commit()
}

// closeMediaHoldTx returns what is left of the job's hold to its payer inside tx. It locks the job
// row before the hold row, the same order SettleMediaFile uses, so the two never deadlock.
func closeMediaHoldTx(tx *sql.Tx, id string) (float64, error) {
	var one int
	if err := tx.QueryRow(`SELECT 1 FROM rogerai.media_jobs WHERE id=$1 FOR UPDATE`, id).Scan(&one); err != nil && err != sql.ErrNoRows {
		return 0, err
	}
	var usr string
	var amount float64
	switch err := tx.QueryRow(`DELETE FROM rogerai.pending_holds WHERE request_id=$1 RETURNING usr, amount`, id).Scan(&usr, &amount); err {
	case sql.ErrNoRows:
		_, err := tx.Exec(`UPDATE rogerai.media_jobs SET held_open=0 WHERE id=$1`, id)
		return 0, err
	case nil:
	default:
		return 0, err
	}
	if _, err := tx.Exec(`UPDATE rogerai.wallet SET balance=balance+$2 WHERE usr=$1`, usr, amount); err != nil {
		return 0, err
	}
	if err := appendLedger(tx, usr, "consumer", KindHoldRelease, amount, "release:"+id, StatePosted, id, 0); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`UPDATE rogerai.media_jobs SET held_open=0 WHERE id=$1`, id); err != nil {
		return 0, err
	}
	return amount, nil
}

// FinishMediaJob moves a job to a terminal status and returns what is left of its hold in the same
// transaction, so a crash or an error can never leave a finished job holding money (M6, M8).
func (p *Postgres) FinishMediaJob(id string, from []string, fn func(*MediaJob) bool) (MediaJob, bool, float64, error) {
	tx, err := p.db.Begin()
	if err != nil {
		return MediaJob{}, false, 0, err
	}
	defer tx.Rollback()
	j, err := scanMediaJob(tx.QueryRow(`SELECT `+mediaCols+` FROM rogerai.media_jobs WHERE id=$1 FOR UPDATE`, id))
	if err == sql.ErrNoRows {
		return MediaJob{}, false, 0, nil
	}
	if err != nil {
		return MediaJob{}, false, 0, err
	}
	if !statusIn(j.Status, from) {
		return j, false, 0, nil
	}
	c := j
	c.Files = append([]MediaFile(nil), j.Files...)
	if !fn(&c) {
		return j, false, 0, nil
	}
	if err := writeMediaJob(tx, c, false); err != nil {
		return j, false, 0, err
	}
	back, err := closeMediaHoldTx(tx, id)
	if err != nil {
		return j, false, 0, err
	}
	c.HeldOpen = 0
	return c, true, back, tx.Commit()
}

// CloseTerminalMediaHolds returns the holds of finished jobs that still have one (a defense in depth
// sweep: FinishMediaJob closes them in the same transaction already).
func (p *Postgres) CloseTerminalMediaHolds(limit int) (int, error) {
	rows, err := p.db.Query(`SELECT j.id FROM rogerai.media_jobs j
		WHERE j.status IN ('expired','failed','cancelled')
		  AND (j.held_open > 0 OR EXISTS (SELECT 1 FROM rogerai.pending_holds h WHERE h.request_id=j.id))
		LIMIT $1`, limit)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		if _, err := p.CloseMediaJobHold(id); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (p *Postgres) MediaJobsInStatus(status, modality string, before int64, limit int) ([]MediaJob, error) {
	col := "created_ms"
	switch status {
	case MediaRunning:
		col = "dispatched_ms"
	case MediaReady:
		col = "ready_ms"
	}
	if limit <= 0 {
		limit = 1000
	}
	rows, err := p.db.Query(`SELECT `+mediaCols+` FROM rogerai.media_jobs WHERE status=$1 AND `+col+`<=$2
		AND ($4='' OR modality=$4) ORDER BY id LIMIT $3`, status, before, limit, modality)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MediaJob
	for rows.Next() {
		j, err := scanMediaJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (p *Postgres) ClaimMediaVerify(now int64, lease time.Duration, limit int) ([]MediaJob, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := p.db.Query(`UPDATE rogerai.media_jobs SET verify_claim=$2 WHERE id IN (
		SELECT id FROM rogerai.media_jobs WHERE status='ready' AND verify_at>0 AND verify_at<=$1 AND verify_claim<=$1
		ORDER BY verify_at LIMIT $3 FOR UPDATE SKIP LOCKED) RETURNING `+mediaCols, now, now+lease.Milliseconds(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MediaJob
	for rows.Next() {
		j, err := scanMediaJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (p *Postgres) MediaDailyUsage(account, day string) (float64, error) {
	var used float64
	err := p.db.QueryRow(`SELECT COALESCE(SUM(charged+held_open),0) FROM rogerai.media_jobs WHERE account=$1 AND day=$2`, account, day).Scan(&used)
	return used, err
}

func (p *Postgres) MediaCap(account string) (float64, string, bool, error) {
	var c float64
	var src string
	err := p.db.QueryRow(`SELECT cap, source FROM rogerai.media_caps WHERE account=$1`, account).Scan(&c, &src)
	if err == sql.ErrNoRows {
		return 0, "", false, nil
	}
	return c, src, err == nil, err
}

func (p *Postgres) SetMediaCap(account string, cap float64, source string) error {
	if !finiteNonNeg(cap) {
		return errors.New("media cap must be a finite number >= 0")
	}
	// The cap and the dropped pending raise land together under the account's cap lock, so a raise
	// coming due, or an owner's raise read before this change, can never land over it.
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockMediaCap(tx, account); err != nil {
		return err
	}
	if _, err := tx.Exec(`WITH dropped AS (DELETE FROM rogerai.media_cap_pending WHERE account=$1)
		INSERT INTO rogerai.media_caps(account,cap,source,updated_ms) VALUES($1,$2,$3,$4)
		ON CONFLICT (account) DO UPDATE SET cap=EXCLUDED.cap, source=EXCLUDED.source, updated_ms=EXCLUDED.updated_ms`,
		account, cap, source, time.Now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

func (p *Postgres) MediaCapPending(account string) (float64, string, int64, bool, error) {
	var c float64
	var src string
	var due int64
	err := p.db.QueryRow(`SELECT cap, source, due_ms FROM rogerai.media_cap_pending WHERE account=$1`, account).Scan(&c, &src, &due)
	if err == sql.ErrNoRows {
		return 0, "", 0, false, nil
	}
	return c, src, due, err == nil, err
}

func (p *Postgres) SetMediaCapPending(account string, cap float64, source string, dueMs int64) error {
	if !finiteNonNeg(cap) {
		return errors.New("media cap must be a finite number >= 0")
	}
	_, err := p.db.Exec(`INSERT INTO rogerai.media_cap_pending(account,cap,source,due_ms,asked_ms) VALUES($1,$2,$3,$4,$5)
		ON CONFLICT (account) DO UPDATE SET cap=EXCLUDED.cap, source=EXCLUDED.source, due_ms=EXCLUDED.due_ms, asked_ms=EXCLUDED.asked_ms`,
		account, cap, source, dueMs, time.Now().UnixMilli())
	return err
}

// lockMediaCap serializes every change to one account's cap and pending raise: the owner's
// conditional raise, an admin or owner set, and a due raise applying.
func lockMediaCap(tx *sql.Tx, account string) error {
	_, err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext('rogerai.media_cap:' || $1))`, account)
	return err
}

func (p *Postgres) SetMediaCapPendingIf(account string, cap float64, source string, dueMs int64, seen MediaCapSeen) (bool, error) {
	if !finiteNonNeg(cap) {
		return false, errors.New("media cap must be a finite number >= 0")
	}
	tx, err := p.db.Begin()
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockMediaCap(tx, account); err != nil {
		return false, err
	}
	var c float64
	var src string
	err = tx.QueryRow(`SELECT cap, source FROM rogerai.media_caps WHERE account=$1`, account).Scan(&c, &src)
	set := err == nil
	if err != nil && err != sql.ErrNoRows {
		return false, err
	}
	if set != seen.Set || (set && (c != seen.Cap || src != seen.Source)) {
		return false, nil // an admin (or another change) landed after the owner read the cap
	}
	if _, err := tx.Exec(`INSERT INTO rogerai.media_cap_pending(account,cap,source,due_ms,asked_ms) VALUES($1,$2,$3,$4,$5)
		ON CONFLICT (account) DO UPDATE SET cap=EXCLUDED.cap, source=EXCLUDED.source, due_ms=EXCLUDED.due_ms, asked_ms=EXCLUDED.asked_ms`,
		account, cap, source, dueMs, time.Now().UnixMilli()); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (p *Postgres) ClearMediaCapPending(account string) error {
	_, err := p.db.Exec(`DELETE FROM rogerai.media_cap_pending WHERE account=$1`, account)
	return err
}

func (p *Postgres) ApplyDueMediaCap(account string, nowMs int64) (bool, float64, string, error) {
	// DELETE ... RETURNING claims the row: of two instances applying at once, only one gets it.
	var c float64
	var src string
	tx, err := p.db.Begin()
	if err != nil {
		return false, 0, "", err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockMediaCap(tx, account); err != nil {
		return false, 0, "", err
	}
	err = tx.QueryRow(`WITH due AS (DELETE FROM rogerai.media_cap_pending WHERE account=$1 AND due_ms<=$2 RETURNING cap, source)
		INSERT INTO rogerai.media_caps(account,cap,source,updated_ms) SELECT $1, cap, source, $2 FROM due
		ON CONFLICT (account) DO UPDATE SET cap=EXCLUDED.cap, source=EXCLUDED.source, updated_ms=EXCLUDED.updated_ms
		RETURNING cap, source`, account, nowMs).Scan(&c, &src)
	if err == sql.ErrNoRows {
		return false, 0, "", nil
	}
	if err != nil {
		return false, 0, "", err
	}
	return true, c, src, tx.Commit()
}

func (p *Postgres) SetMediaCapIf(account string, cap float64, source string, seen MediaCapSeen) (bool, error) {
	if !finiteNonNeg(cap) {
		return false, errors.New("media cap must be a finite number >= 0")
	}
	tx, err := p.db.Begin()
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockMediaCap(tx, account); err != nil {
		return false, err
	}
	var c float64
	var src string
	err = tx.QueryRow(`SELECT cap, source FROM rogerai.media_caps WHERE account=$1`, account).Scan(&c, &src)
	set := err == nil
	if err != nil && err != sql.ErrNoRows {
		return false, err
	}
	if set != seen.Set || (set && (c != seen.Cap || src != seen.Source)) {
		return false, nil // an admin (or another change) landed after the owner read the cap
	}
	if _, err := tx.Exec(`WITH dropped AS (DELETE FROM rogerai.media_cap_pending WHERE account=$1)
		INSERT INTO rogerai.media_caps(account,cap,source,updated_ms) VALUES($1,$2,$3,$4)
		ON CONFLICT (account) DO UPDATE SET cap=EXCLUDED.cap, source=EXCLUDED.source, updated_ms=EXCLUDED.updated_ms`,
		account, cap, source, time.Now().UnixMilli()); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (p *Postgres) MediaTopupReversedSince(account string, sinceSec int64) (bool, error) {
	var ok bool
	err := p.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM rogerai.ledger WHERE holder=$1 AND kind IN ($2,$3) AND ts>=$4)`,
		account, KindRefund, KindChargeback, sinceSec).Scan(&ok)
	return ok, err
}

// HasPaidTopup: see Mem.HasPaidTopup (fix 3 of 2026-12-13). A top-up stands while its
// checkout_charges row has nothing recovered (refunds and chargebacks both add to recovered).
func (p *Postgres) HasPaidTopup(account string) (bool, error) {
	var ok bool
	err := p.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM rogerai.ledger l
		LEFT JOIN rogerai.checkout_charges c ON c.session_id = CASE WHEN l.idem_key LIKE 'stripe:%'
			THEN substr(l.idem_key, 8) ELSE 'apple-txn-' || substr(l.idem_key, 7) END
		WHERE l.holder=$1 AND l.kind=$2 AND (l.idem_key LIKE 'stripe:%' OR l.idem_key LIKE 'apple:%')
		AND CASE WHEN c.session_id IS NULL
			THEN NOT EXISTS (SELECT 1 FROM rogerai.ledger r WHERE r.holder=$1 AND r.kind IN ($3,$4))
			ELSE c.recovered <= $5 END)`, account, KindTopup, KindRefund, KindChargeback, CapEpsilon).Scan(&ok)
	return ok, err
}

func (p *Postgres) MediaFetchOpen(account, fetchID, day string, n int64, openLimit int, dayLimit int64, lease time.Duration) (string, error) {
	tx, err := p.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if err := lockMediaAccount(tx, "fetch:"+account); err != nil {
		return "", err
	}
	now := time.Now().UnixMilli()
	if _, err := tx.Exec(`DELETE FROM rogerai.media_fetches WHERE account=$1 AND expires_ms<=$2`, account, now); err != nil {
		return "", err
	}
	var open int
	var used int64
	if err := tx.QueryRow(`SELECT (SELECT COUNT(*) FROM rogerai.media_fetches WHERE account=$1),
		COALESCE((SELECT bytes FROM rogerai.media_fetch_bytes WHERE account=$1 AND day=$2),0)`, account, day).Scan(&open, &used); err != nil {
		return "", err
	}
	if open >= openLimit {
		return MediaRefusedOpen, tx.Commit()
	}
	if used+n > dayLimit {
		return MediaRefusedBytes, tx.Commit()
	}
	if _, err := tx.Exec(`INSERT INTO rogerai.media_fetch_bytes(account,day,bytes) VALUES($1,$2,$3)
		ON CONFLICT (account,day) DO UPDATE SET bytes=rogerai.media_fetch_bytes.bytes+$3`, account, day, n); err != nil {
		return "", err
	}
	if _, err := tx.Exec(`INSERT INTO rogerai.media_fetches(fetch_id,account,expires_ms) VALUES($1,$2,$3)`,
		fetchID, account, now+lease.Milliseconds()); err != nil {
		return "", err
	}
	return "", tx.Commit()
}

func (p *Postgres) MediaFetchClose(account, fetchID, day string, unsent int64) error {
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM rogerai.media_fetches WHERE fetch_id=$1`, fetchID); err != nil {
		return err
	}
	if unsent > 0 {
		if _, err := tx.Exec(`UPDATE rogerai.media_fetch_bytes SET bytes=GREATEST(bytes-$3,0) WHERE account=$1 AND day=$2`,
			account, day, unsent); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (p *Postgres) MediaJobByIdem(payer, key, modality string, since int64) (MediaJob, bool, error) {
	if key == "" {
		return MediaJob{}, false, nil
	}
	j, err := scanMediaJob(p.db.QueryRow(`SELECT `+mediaCols+` FROM rogerai.media_jobs
		WHERE payer=$1 AND idem_key=$2 AND modality=$4 AND created_ms>=$3 ORDER BY created_ms DESC LIMIT 1`, payer, key, since, modality))
	if err == sql.ErrNoRows {
		return MediaJob{}, false, nil
	}
	return j, err == nil, err
}

func (p *Postgres) MediaSettingsJSON() (string, bool, error) {
	var raw string
	err := p.db.QueryRow(`SELECT body FROM rogerai.media_settings WHERE id=1`).Scan(&raw)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	return raw, err == nil, err
}

func (p *Postgres) SetMediaSettingsJSON(raw string) error {
	_, err := p.db.Exec(`INSERT INTO rogerai.media_settings(id,body) VALUES(1,$1)
		ON CONFLICT (id) DO UPDATE SET body=EXCLUDED.body`, raw)
	return err
}

func (p *Postgres) AppendMediaAudit(a MediaAudit) error {
	_, err := p.db.Exec(`INSERT INTO rogerai.media_audit(at_ms,who,setting,old_v,new_v,refused) VALUES($1,$2,$3,$4,$5,$6)`,
		a.At, a.Who, a.Setting, a.Old, a.New, a.Refused)
	return err
}

func (p *Postgres) MediaAudits(limit int) ([]MediaAudit, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := p.db.Query(`SELECT at_ms,who,setting,old_v,new_v,refused FROM rogerai.media_audit ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MediaAudit
	for rows.Next() {
		var a MediaAudit
		if err := rows.Scan(&a.At, &a.Who, &a.Setting, &a.Old, &a.New, &a.Refused); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

var _ MediaStore = (*Postgres)(nil)
var _ MediaStore = (*Mem)(nil)

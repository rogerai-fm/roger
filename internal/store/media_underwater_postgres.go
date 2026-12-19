package store

// media_underwater_postgres.go: the C2 records on Postgres (media_underwater.go). Every judge,
// set and clear is one conditional statement, so instances racing on the same job or station
// agree on exactly one outcome.

import (
	"database/sql"
	"errors"
)

func (p *Postgres) RecordMediaUpstreamCost(c MediaUpstreamCost) error {
	if err := validUpstreamCost(c); err != nil {
		return err
	}
	if c.State == "" {
		c.State = MediaCostOpen
	}
	_, err := p.db.Exec(`INSERT INTO rogerai.media_upstream_costs(job_id,node,reported,earned,state,at_ms)
		VALUES($1,$2,$3,0,$4,$5) ON CONFLICT (job_id) DO NOTHING`, c.JobID, c.Node, c.Reported, c.State, c.At)
	return err
}

func (p *Postgres) ResolveMediaUpstreamCost(jobID string, earned float64, atMs int64) (MediaUpstreamCost, bool, error) {
	c := MediaUpstreamCost{JobID: jobID}
	err := p.db.QueryRow(`UPDATE rogerai.media_upstream_costs SET earned=$2::double precision, at_ms=$3,
		state=CASE WHEN reported > $2::double precision + $5::double precision THEN $6 ELSE $7 END
		WHERE job_id=$1 AND state=$4 RETURNING node, reported, earned, state, at_ms`,
		jobID, earned, atMs, MediaCostOpen, mediaUnderwaterSlack, MediaUnderwater, MediaAboveWater).
		Scan(&c.Node, &c.Reported, &c.Earned, &c.State, &c.At)
	if errors.Is(err, sql.ErrNoRows) {
		return MediaUpstreamCost{}, false, nil
	}
	if err != nil {
		return MediaUpstreamCost{}, false, err
	}
	return c, true, nil
}

func (p *Postgres) MarkMediaUpstreamUnrecovered(jobID string) (bool, error) {
	res, err := p.db.Exec(`UPDATE rogerai.media_upstream_costs SET state=$2 WHERE job_id=$1 AND state=$3`,
		jobID, MediaUnrecovered, MediaCostOpen)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

func (p *Postgres) MediaUnderwaterSince(node string, sinceMs int64) (int, error) {
	var n int
	err := p.db.QueryRow(`SELECT COUNT(*) FROM rogerai.media_upstream_costs WHERE node=$1 AND state=$2 AND at_ms>$3`,
		node, MediaUnderwater, sinceMs).Scan(&n)
	return n, err
}

func (p *Postgres) MediaUpstreamCosts(node string, sinceMs int64, limit int, states ...string) ([]MediaUpstreamCost, error) {
	if limit <= 0 {
		limit = 100
	}
	if states == nil {
		states = []string{}
	}
	rows, err := p.db.Query(`SELECT job_id, node, reported, earned, state, at_ms FROM rogerai.media_upstream_costs
		WHERE node=$1 AND at_ms>=$2 AND (cardinality($4::text[])=0 OR state=ANY($4::text[]))
		ORDER BY at_ms DESC, job_id DESC LIMIT $3`, node, sinceMs, limit, states)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MediaUpstreamCost
	for rows.Next() {
		var c MediaUpstreamCost
		if err := rows.Scan(&c.JobID, &c.Node, &c.Reported, &c.Earned, &c.State, &c.At); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (p *Postgres) SetMediaOffAir(o MediaOffAir) (bool, error) {
	if o.Node == "" {
		return false, errors.New("off air needs a node")
	}
	res, err := p.db.Exec(`INSERT INTO rogerai.media_offair(node,off,at_ms,reason,offer_fp,on_since_ms) VALUES($1,true,$2,$3,$4,0)
		ON CONFLICT (node) DO UPDATE SET off=true, at_ms=EXCLUDED.at_ms, reason=EXCLUDED.reason, offer_fp=EXCLUDED.offer_fp
		WHERE NOT rogerai.media_offair.off`, o.Node, o.At, o.Reason, o.OfferFP)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

func (p *Postgres) SetMediaOffAirIfUnderwater(o MediaOffAir, sinceMs int64, threshold int) (bool, int, error) {
	if o.Node == "" {
		return false, 0, errors.New("off air needs a node")
	}
	tx, err := p.db.Begin()
	if err != nil {
		return false, 0, err
	}
	defer func() { _ = tx.Rollback() }()
	// The station's off-air row is the lock an admin's on_air also takes (ClearMediaOffAir).
	if _, err := tx.Exec(`INSERT INTO rogerai.media_offair(node,off,at_ms,reason,offer_fp,on_since_ms)
		VALUES($1,false,0,'','',0) ON CONFLICT (node) DO NOTHING`, o.Node); err != nil {
		return false, 0, err
	}
	var off bool
	var on int64
	if err := tx.QueryRow(`SELECT off, on_since_ms FROM rogerai.media_offair WHERE node=$1 FOR UPDATE`, o.Node).Scan(&off, &on); err != nil {
		return false, 0, err
	}
	if on > sinceMs {
		sinceMs = on
	}
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM rogerai.media_upstream_costs WHERE node=$1 AND state=$2 AND at_ms>$3`,
		o.Node, MediaUnderwater, sinceMs).Scan(&n); err != nil {
		return false, 0, err
	}
	if off || n < threshold {
		return false, n, tx.Commit()
	}
	if _, err := tx.Exec(`UPDATE rogerai.media_offair SET off=true, at_ms=$2, reason=$3, offer_fp=$4 WHERE node=$1`,
		o.Node, o.At, o.Reason, o.OfferFP); err != nil {
		return false, 0, err
	}
	return true, n, tx.Commit()
}

func (p *Postgres) MediaOffAirAll() ([]MediaOffAir, error) {
	rows, err := p.db.Query(`SELECT node, at_ms, reason, offer_fp FROM rogerai.media_offair WHERE off`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MediaOffAir{}
	for rows.Next() {
		var o MediaOffAir
		if err := rows.Scan(&o.Node, &o.At, &o.Reason, &o.OfferFP); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (p *Postgres) ClearMediaOffAir(node string, atMs int64) (bool, error) {
	res, err := p.db.Exec(`UPDATE rogerai.media_offair SET off=false, on_since_ms=$2 WHERE node=$1 AND off`, node, atMs)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

func (p *Postgres) MediaOnAirSince(node string) (int64, error) {
	var at int64
	err := p.db.QueryRow(`SELECT on_since_ms FROM rogerai.media_offair WHERE node=$1`, node).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return at, err
}

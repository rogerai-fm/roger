package store

// media_blocks.go: the per-account blocked stations list (docs/media-api.md "Blocked stations
// (iOS 1.5)"). An account blocks the station that ran one of its jobs; a submit never dispatches
// that account's jobs to a blocked station. One row per account and node; the count and the
// insert are one step per account, so instances cannot pass the limit together (B4).

import (
	"database/sql"
	"errors"
	"sort"
)

// ErrMediaBlockLimit is a new block refused because the account already has the most it may.
var ErrMediaBlockLimit = errors.New("the account has reached its limit of blocked stations")

// MediaBlock is one blocked station for one account. At is unix ms.
type MediaBlock struct {
	ID, Account, Node string
	At                int64
	// Private is whether the station was private (not publicly listed) when it was blocked, or
	// any later time it was blocked again: the block list then never names it (B2).
	Private bool
}

// MediaBlockStore keeps media blocks. Both stores implement it; the broker type-asserts it.
type MediaBlockStore interface {
	// AddMediaBlock blocks b.Node for b.Account. A station already blocked returns its existing
	// block with created false; a new block beyond max is ErrMediaBlockLimit.
	AddMediaBlock(b MediaBlock, max int) (MediaBlock, bool, error)
	// MediaBlocks lists the account's blocks, newest first.
	MediaBlocks(account string) ([]MediaBlock, error)
	// MediaBlockedNodes is the set of nodes the account blocked.
	MediaBlockedNodes(account string) (map[string]bool, error)
	// RemoveMediaBlock removes the account's block by id; false when it has no such block.
	RemoveMediaBlock(account, id string) (MediaBlock, bool, error)
	// DeleteMediaBlocks removes every block of the account (account deletion, B10).
	DeleteMediaBlocks(account string) error
}

func validMediaBlock(b MediaBlock) error {
	if b.ID == "" || b.Account == "" || b.Node == "" {
		return errors.New("a media block needs an id, an account and a node")
	}
	return nil
}

func sortBlocksNewestFirst(list []MediaBlock) {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].At != list[j].At {
			return list[i].At > list[j].At
		}
		return list[i].ID > list[j].ID
	})
}

// ---- in-memory twin -------------------------------------------------------------------------

func (m *Mem) mediaBlocks() map[string]map[string]MediaBlock {
	if m.blocks == nil {
		m.blocks = map[string]map[string]MediaBlock{}
	}
	return m.blocks
}

func (m *Mem) AddMediaBlock(b MediaBlock, max int) (MediaBlock, bool, error) {
	if err := validMediaBlock(b); err != nil {
		return MediaBlock{}, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	acct := m.mediaBlocks()[b.Account]
	if acct == nil {
		acct = map[string]MediaBlock{}
		m.mediaBlocks()[b.Account] = acct
	}
	if have, ok := acct[b.Node]; ok {
		if b.Private && !have.Private {
			have.Private = true // the stricter flag wins (B2)
			acct[b.Node] = have
		}
		return have, false, nil
	}
	if len(acct) >= max {
		return MediaBlock{}, false, ErrMediaBlockLimit
	}
	acct[b.Node] = b
	return b, true, nil
}

func (m *Mem) MediaBlocks(account string) ([]MediaBlock, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []MediaBlock{}
	for _, b := range m.mediaBlocks()[account] {
		out = append(out, b)
	}
	sortBlocksNewestFirst(out)
	return out, nil
}

func (m *Mem) MediaBlockedNodes(account string) (map[string]bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]bool{}
	for node := range m.mediaBlocks()[account] {
		out[node] = true
	}
	return out, nil
}

func (m *Mem) RemoveMediaBlock(account, id string) (MediaBlock, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for node, b := range m.mediaBlocks()[account] {
		if b.ID == id {
			delete(m.mediaBlocks()[account], node)
			return b, true, nil
		}
	}
	return MediaBlock{}, false, nil
}

func (m *Mem) DeleteMediaBlocks(account string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.mediaBlocks(), account)
	return nil
}

// ---- Postgres -------------------------------------------------------------------------------

func (p *Postgres) AddMediaBlock(b MediaBlock, max int) (MediaBlock, bool, error) {
	if err := validMediaBlock(b); err != nil {
		return MediaBlock{}, false, err
	}
	tx, err := p.db.Begin()
	if err != nil {
		return MediaBlock{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	// One lock per account: the existing-row read, the count and the insert are one step, so
	// two instances adding at once cannot both pass the limit.
	if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext('rogerai.media_blocks:' || $1))`, b.Account); err != nil {
		return MediaBlock{}, false, err
	}
	var have MediaBlock
	err = tx.QueryRow(`SELECT block_id, account, node, created_ms, private FROM rogerai.media_blocks WHERE account=$1 AND node=$2`,
		b.Account, b.Node).Scan(&have.ID, &have.Account, &have.Node, &have.At, &have.Private)
	if err == nil {
		if b.Private && !have.Private {
			// The stricter flag wins (B2): a station seen private once stays unnamed.
			if _, err := tx.Exec(`UPDATE rogerai.media_blocks SET private=true WHERE block_id=$1`, have.ID); err != nil {
				return MediaBlock{}, false, err
			}
			have.Private = true
			return have, false, tx.Commit()
		}
		return have, false, nil
	}
	if err != sql.ErrNoRows {
		return MediaBlock{}, false, err
	}
	var n int
	if err := tx.QueryRow(`SELECT count(*) FROM rogerai.media_blocks WHERE account=$1`, b.Account).Scan(&n); err != nil {
		return MediaBlock{}, false, err
	}
	if n >= max {
		return MediaBlock{}, false, ErrMediaBlockLimit
	}
	if _, err := tx.Exec(`INSERT INTO rogerai.media_blocks(block_id,account,node,created_ms,private) VALUES($1,$2,$3,$4,$5)`,
		b.ID, b.Account, b.Node, b.At, b.Private); err != nil {
		return MediaBlock{}, false, err
	}
	return b, true, tx.Commit()
}

func (p *Postgres) MediaBlocks(account string) ([]MediaBlock, error) {
	rows, err := p.db.Query(`SELECT block_id, account, node, created_ms, private FROM rogerai.media_blocks WHERE account=$1
		ORDER BY created_ms DESC, block_id DESC`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MediaBlock{}
	for rows.Next() {
		var b MediaBlock
		if err := rows.Scan(&b.ID, &b.Account, &b.Node, &b.At, &b.Private); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (p *Postgres) MediaBlockedNodes(account string) (map[string]bool, error) {
	rows, err := p.db.Query(`SELECT node FROM rogerai.media_blocks WHERE account=$1`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out[n] = true
	}
	return out, rows.Err()
}

func (p *Postgres) RemoveMediaBlock(account, id string) (MediaBlock, bool, error) {
	var b MediaBlock
	err := p.db.QueryRow(`DELETE FROM rogerai.media_blocks WHERE account=$1 AND block_id=$2
		RETURNING block_id, account, node, created_ms, private`, account, id).Scan(&b.ID, &b.Account, &b.Node, &b.At, &b.Private)
	if err == sql.ErrNoRows {
		return MediaBlock{}, false, nil
	}
	if err != nil {
		return MediaBlock{}, false, err
	}
	return b, true, nil
}

func (p *Postgres) DeleteMediaBlocks(account string) error {
	_, err := p.db.Exec(`DELETE FROM rogerai.media_blocks WHERE account=$1`, account)
	return err
}

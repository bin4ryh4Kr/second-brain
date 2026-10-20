package index

import (
	"encoding/json"
	"time"
)

// Seen records that an agent has processed an item (e.g. a feed entry URL).
// It returns false if the item was already seen.
func (ix *Index) MarkSeen(agent, item string) (bool, error) {
	res, err := ix.db.Exec(`INSERT OR IGNORE INTO seen(agent, item, at) VALUES(?,?,?)`, agent, item, time.Now().Unix())
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

func (ix *Index) IsSeen(agent, item string) bool {
	var one int
	return ix.db.QueryRow(`SELECT 1 FROM seen WHERE agent = ? AND item = ?`, agent, item).Scan(&one) == nil
}

type Run struct {
	ID       int64    `json:"id"`
	Agent    string   `json:"agent"`
	Started  int64    `json:"started"`
	Finished int64    `json:"finished"`
	Status   string   `json:"status"` // queued | running | ok | error
	Message  string   `json:"message"`
	Outputs  []string `json:"outputs"`
}

// StartRun records a run waiting for its turn; BeginRun marks it running.
func (ix *Index) StartRun(agent string) (int64, error) {
	res, err := ix.db.Exec(`INSERT INTO runs(agent, started, status) VALUES(?,?, 'queued')`, agent, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// BeginRun marks a queued run as running, from now.
func (ix *Index) BeginRun(id int64) {
	ix.db.Exec(`UPDATE runs SET status = 'running', started = ? WHERE id = ?`, time.Now().Unix(), id)
}

func (ix *Index) FinishRun(id int64, status, message string, outputs []string) error {
	if outputs == nil {
		outputs = []string{}
	}
	out, _ := json.Marshal(outputs)
	_, err := ix.db.Exec(`UPDATE runs SET finished = ?, status = ?, message = ?, outputs = ? WHERE id = ?`,
		time.Now().Unix(), status, message, string(out), id)
	return err
}

// FailStaleRuns marks runs left queued or running by a previous process as errors.
func (ix *Index) FailStaleRuns() {
	ix.db.Exec(`UPDATE runs SET status = 'error', message = 'interrupted (server restarted)', finished = started
		WHERE status IN ('queued', 'running')`)
}

// Runs returns recent runs, newest first; agent == "" means all agents.
func (ix *Index) Runs(agent string, limit int) ([]Run, error) {
	rows, err := ix.db.Query(`
		SELECT id, agent, started, coalesce(finished, 0), status, coalesce(message, ''), coalesce(outputs, '[]')
		FROM runs WHERE (? = '' OR agent = ?) ORDER BY started DESC, id DESC LIMIT ?`, agent, agent, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		var r Run
		var outputs string
		if err := rows.Scan(&r.ID, &r.Agent, &r.Started, &r.Finished, &r.Status, &r.Message, &outputs); err != nil {
			return nil, err
		}
		json.Unmarshal([]byte(outputs), &r.Outputs)
		out = append(out, r)
	}
	return out, rows.Err()
}

// LastRun returns the start time of an agent's most recent run (0 if never).
func (ix *Index) LastRun(agent string) int64 {
	var t int64
	ix.db.QueryRow(`SELECT coalesce(max(started), 0) FROM runs WHERE agent = ?`, agent).Scan(&t)
	return t
}

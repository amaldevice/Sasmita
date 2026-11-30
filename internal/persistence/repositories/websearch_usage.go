package repositories

import (
	"context"
	"time"

	"github.com/amaldevice/sasmita/internal/usage"
)

// AddWebSearchUsage appends one websearch call. Query text is never accepted.
func (s *Store) AddWebSearchUsage(ctx context.Context, record usage.WebSearchRecord) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO websearch_usage(run_id, provider_id, egress, result_count, outcome, created_at)
		 VALUES(?,?,?,?,?,?)`,
		record.RunID, record.ProviderID, record.Egress, record.Results, record.Outcome, stamp(time.Now().UTC()))
	return err
}

// ListWebSearchUsageRecords returns websearch calls with the calendar day of
// the run that produced them, mirroring usage_records.
func (s *Store) ListWebSearchUsageRecords(ctx context.Context) ([]usage.WebSearchRecord, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT date(r.started_at), w.run_id, w.provider_id, w.egress, w.result_count, w.outcome
		 FROM websearch_usage AS w
		 JOIN runs AS r ON r.id = w.run_id
		 ORDER BY r.started_at ASC, w.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []usage.WebSearchRecord
	for rows.Next() {
		var rec usage.WebSearchRecord
		if err := rows.Scan(&rec.Day, &rec.RunID, &rec.ProviderID, &rec.Egress, &rec.Results, &rec.Outcome); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

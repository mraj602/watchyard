package store

// Records an older hub stored untyped, for typing once after an upgrade (record.md 5).

import "strings"

// SettingTypedKinds is the setting naming the kinds whose untyped records have been typed.
const SettingTypedKinds = "ingest.typed_kinds"

// UntypedRecord is a record that was stored without being typed and without an error.
type UntypedRecord struct {
	ID, DeviceID, DeviceName string
	TS, ReceivedAt           int64
	Body                     []byte
}

// UntypedRecords returns up to n records of kinds that were never typed, after (receivedAt,
// id), oldest received first.
func (tx *Tx) UntypedRecords(kinds []string, receivedAt int64, id string, n int) ([]UntypedRecord, error) {
	args := []any{receivedAt, id}
	for _, k := range kinds {
		args = append(args, k)
	}
	rows, err := tx.QueryContext(tx.ctx, `SELECT r.id, r.device_id, coalesce(d.name, ''), r.ts, r.received_at, r.body
		FROM record r LEFT JOIN device d ON d.id = r.device_id
		WHERE r.typed = 0 AND r.type_error IS NULL AND (r.received_at, r.id) > (?, ?)
			AND r.kind IN (?`+strings.Repeat(", ?", len(kinds)-1)+`)
		ORDER BY r.received_at, r.id LIMIT ?`, append(args, n)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UntypedRecord
	for rows.Next() {
		var r UntypedRecord
		var body string
		if err := rows.Scan(&r.ID, &r.DeviceID, &r.DeviceName, &r.TS, &r.ReceivedAt, &body); err != nil {
			return nil, err
		}
		r.Body = []byte(body)
		out = append(out, r)
	}
	return out, rows.Err()
}

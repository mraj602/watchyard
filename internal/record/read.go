package record

import "encoding/json"

// Decoding for readers that never write a record back. UnmarshalJSON parses every object
// twice to keep the fields this package does not know (Extra); a week of outbox is hundreds
// of MB, and a reader that only looks at it needs one pass. What these leave in Extra is
// nothing, so their results must never be encoded and stored or sent.

// readRecord is Record, Seat and Term without their UnmarshalJSON. TestReadRecordMatches
// keeps its fields those of Record.
type readRecord struct {
	V        int             `json:"v"`
	ID       string          `json:"id"`
	Kind     string          `json:"kind"`
	TS       string          `json:"ts"`
	Machine  string          `json:"machine"`
	Slot     string          `json:"slot,omitempty"`
	Seat     *seatAlias      `json:"seat,omitempty"`
	Term     *termAlias      `json:"term,omitempty"`
	Client   string          `json:"client,omitempty"`
	Redacted []string        `json:"redacted,omitempty"`
	Derived  Derived         `json:"derived,omitempty"`
	Payload  json.RawMessage `json:"payload"`
}

// Read decodes one record line into r in one pass, without the unknown fields. It accepts
// and refuses the same lines as json.Unmarshal into a Record. (A key that repeats, which no
// writer of records sends, merges here where Record.UnmarshalJSON keeps the last one.)
func Read(line []byte, r *Record) error {
	var a readRecord
	if err := json.Unmarshal(line, &a); err != nil {
		return err
	}
	a.set(r)
	return nil
}

func (a *readRecord) set(r *Record) {
	*r = Record{V: a.V, ID: a.ID, Kind: a.Kind, TS: a.TS, Machine: a.Machine, Slot: a.Slot, Seat: (*Seat)(a.Seat),
		Term: (*Term)(a.Term), Client: a.Client, Redacted: a.Redacted, Derived: a.Derived, Payload: a.Payload}
}

// ReadTokenRows is Read for a token_rows record, the payload's rows decoded in the same pass
// (r.Payload is left empty): most of a week of outbox is these, and parsing each payload again
// costs as much as parsing its line.
func ReadTokenRows(line []byte, r *Record) ([]ReadTokenRow, error) {
	var a struct {
		readRecord
		Payload struct {
			Rows []ReadTokenRow `json:"rows"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(line, &a); err != nil {
		return nil, err
	}
	a.set(r)
	return a.Payload.Rows, nil
}

// ReadTokenRow is TokenRow as a reader decodes it: in one pass, without the unknown fields.
type ReadTokenRow TokenRow

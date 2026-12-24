package record

import (
	"encoding/json"
	"reflect"
	"testing"
)

// Read gives what json.Unmarshal gives, less the unknown fields, and refuses what it refuses.
func TestReadRecordMatches(t *testing.T) {
	want, got := reflect.TypeOf(Record{}), reflect.TypeOf(readRecord{})
	n := 0
	for i := range want.NumField() {
		f := want.Field(i)
		if f.Name == "Extra" {
			continue
		}
		n++
		g, ok := got.FieldByName(f.Name)
		if !ok || g.Tag != f.Tag {
			t.Errorf("readRecord lacks %s %q", f.Name, f.Tag)
		}
	}
	if got.NumField() != n {
		t.Errorf("readRecord has %d fields, Record %d", got.NumField(), n)
	}
	for _, line := range []string{
		`{"v":1,"id":"a","kind":"hook_event","ts":"2026-12-01T00:00:00Z","machine":"m","slot":"~/.claude","seat":{"account":"x","org":"y","later":1},"term":{"app":"tmux","later":true},"client":"wy","redacted":["a"],"derived":{"k":1},"payload":{"a":[1]},"later":{"b":2}}`,
		`{"V":1,"ID":"a","Kind":"k","seat":null,"payload":null}`,
		`{"id":"a","id":"b","seat":{"account":"x"}}`,
		`{"v":"1"}`,
		`{"seat":{"account":5}}`,
		`{"seat":[]}`,
		`{"term":"tmux"}`,
		`{"derived":[1]}`,
		`{"redacted":"a"}`,
		`{"id":"a"`,
		`null`,
		`[]`,
		``,
	} {
		var full, lean Record
		ferr := json.Unmarshal([]byte(line), &full)
		lerr := Read([]byte(line), &lean)
		if (ferr == nil) != (lerr == nil) {
			t.Errorf("%s: Unmarshal says %v, Read %v", line, ferr, lerr)
			continue
		}
		if ferr != nil {
			continue
		}
		full.Extra = nil
		if full.Seat != nil {
			full.Seat.Extra = nil
		}
		if full.Term != nil {
			full.Term.Extra = nil
		}
		if !reflect.DeepEqual(full, lean) {
			t.Errorf("%s:\n full %+v %+v\n read %+v %+v", line, full, full.Seat, lean, lean.Seat)
		}
	}
}

// ReadTokenRows gives what Read and then the payload's own decoding give.
func TestReadTokenRowsMatches(t *testing.T) {
	for _, line := range []string{
		`{"v":1,"id":"a","kind":"token_rows","ts":"2026-12-01T00:00:00Z","slot":"~/.claude","payload":{"rows":[{"key":"k","ts":"t","session_id":"s","input":1,"output":2,"cache_read":3,"agent_id":"g","later":1}],"limit_hits":[{}]}}`,
		`{"id":"a","payload":{}}`,
		`{"id":"a","payload":{"rows":null}}`,
		`{"id":"a","payload":null}`,
		`{"id":"a","payload":{"rows":[{"input":"1"}]}}`,
		`{"id":"a","payload":{"rows":{}}}`,
		`{"id":"a","payload":[]}`,
		`{"v":"1","payload":{}}`,
		`{"id":"a"`,
	} {
		var want, got Record
		var p struct {
			Rows []ReadTokenRow `json:"rows"`
		}
		werr := Read([]byte(line), &want)
		if werr == nil {
			werr = json.Unmarshal(want.Payload, &p)
		}
		rows, gerr := ReadTokenRows([]byte(line), &got)
		if (werr == nil) != (gerr == nil) {
			t.Errorf("%s: want error %v, got %v", line, werr, gerr)
			continue
		}
		if werr != nil {
			continue
		}
		want.Payload = nil
		if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(rows, p.Rows) {
			t.Errorf("%s:\n got %+v %+v\nwant %+v %+v", line, got, rows, want, p.Rows)
		}
	}
}

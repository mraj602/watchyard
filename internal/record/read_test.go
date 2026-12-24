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

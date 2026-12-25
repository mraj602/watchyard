package config

import (
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// docs/guide/config.md is the config reference: it lists every key `wy config` knows, with
// the default the code uses, and no key the code does not know.
func TestConfigReferenceMatchesKeys(t *testing.T) {
	b, err := os.ReadFile("../../docs/guide/config.md")
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]string{} // key -> the default column
	row := regexp.MustCompile("(?m)^\\| `([a-z]+\\.[^`]+|version)` \\| ([^|]*?) *\\|")
	for _, m := range row.FindAllStringSubmatch(string(b), -1) {
		rows[strings.ReplaceAll(m[1], `\|`, "|")] = m[2]
	}
	want := map[string]bool{}
	for _, k := range Known() {
		want[k] = true
		if _, ok := rows[k]; !ok {
			t.Errorf("docs/guide/config.md has no row for %s", k)
		}
	}
	for k, def := range rows {
		if !want[k] {
			t.Errorf("docs/guide/config.md names %s, which wy does not know", k)
			continue
		}
		s, ok := known[k]
		if !ok || k == "tasks.kinds" {
			continue
		}
		if got := docDefault(s.def); got != def {
			t.Errorf("%s: documented default %s, code has %s", k, def, got)
		}
	}
	for f := range nextAccountFields {
		if !strings.Contains(string(b), "`"+f+"`") {
			t.Errorf("docs/guide/config.md does not name the account field %s", f)
		}
	}
}

func docDefault(def any) string {
	switch v := def.(type) {
	case string:
		return "`\"" + v + "\"`"
	case float64:
		return "`" + strconv.FormatFloat(v, 'f', -1, 64) + "`"
	}
	if reflect.ValueOf(def).Kind() == reflect.Slice {
		return "`[]`"
	}
	return "`" + fmt.Sprint(def) + "`"
}

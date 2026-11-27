package cli

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// A list field is not only never null: it is never absent either, so a
// consumer can range over the key the documented shape promises without first
// testing that it is there.
func TestEveryPayloadListKeyIsPresentEvenWhenEmpty(t *testing.T) {
	for _, data := range []any{
		updateData{}, syncData{}, statusData{}, presetData{}, presetInfoData{},
		lsData{}, lsAvailableData{}, infoData{}, discoveryData{},
		mutateData{}, registryData{}, initData{},
	} {
		out, err := json.Marshal(emptyLists(data))
		if err != nil {
			t.Fatalf("%T: %v", data, err)
		}
		var got map[string]json.RawMessage
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatalf("%T: %v", data, err)
		}
		rt := reflect.TypeOf(data)
		for i := range rt.NumField() {
			f := rt.Field(i)
			if f.Type.Kind() != reflect.Slice {
				continue
			}
			key, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if string(got[key]) != "[]" {
				t.Errorf("%T: %s = %q, want []", data, key, got[key])
			}
		}
	}
}

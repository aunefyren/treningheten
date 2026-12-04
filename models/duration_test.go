package models

import (
	"encoding/json"
	"testing"
	"time"
)

func TestSecondsConversions(t *testing.T) {
	if got := Seconds(90).Duration(); got != 90*time.Second {
		t.Errorf("Seconds(90).Duration() = %v, want 1m30s", got)
	}
	if got := SecondsFrom(1500 * time.Millisecond); got != 1 {
		t.Errorf("SecondsFrom(1.5s) = %d, want 1 (truncated)", got)
	}
	if got := FloatSeconds(59.9).ToSeconds(); got != 59 {
		t.Errorf("FloatSeconds(59.9).ToSeconds() = %d, want 59 (truncated)", got)
	}
	if got := FloatSeconds(1.5).Duration(); got != 1500*time.Millisecond {
		t.Errorf("FloatSeconds(1.5).Duration() = %v, want 1.5s", got)
	}
	if got := Milliseconds(215999).ToSeconds(); got != 215 {
		t.Errorf("Milliseconds(215999).ToSeconds() = %d, want 215 (truncated)", got)
	}
	if got := Milliseconds(1500).Duration(); got != 1500*time.Millisecond {
		t.Errorf("Milliseconds(1500).Duration() = %v, want 1.5s", got)
	}
	if p := SecondsPtr(42); p == nil || *p != 42 {
		t.Errorf("SecondsPtr(42) = %v, want a pointer to 42", p)
	}
}

// The duration types are plain numbers on the wire, so retyping a field is not an API change.
func TestDurationTypesJSONAreBareNumbers(t *testing.T) {
	type payload struct {
		S  Seconds      `json:"s"`
		P  *Seconds     `json:"p"`
		F  FloatSeconds `json:"f"`
		Ms Milliseconds `json:"ms"`
	}
	out, err := json.Marshal(payload{S: 3600, P: SecondsPtr(60), F: 12.5, Ms: 1500})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"s":3600,"p":60,"f":12.5,"ms":1500}`; string(out) != want {
		t.Errorf("marshal = %s, want %s", out, want)
	}

	var in payload
	if err := json.Unmarshal([]byte(`{"s":120,"p":null,"f":0.25,"ms":999}`), &in); err != nil {
		t.Fatal(err)
	}
	if in.S != 120 || in.P != nil || in.F != 0.25 || in.Ms != 999 {
		t.Errorf("unmarshal = %+v", in)
	}
}

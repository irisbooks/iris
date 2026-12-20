package book

import (
	jsonv2 "encoding/json/v2"
	"reflect"
	"testing"

	"github.com/irisbooks/iris/jsonx"
)

func TestOverlayConfigProjectionRoundTrip(t *testing.T) {
	cfg, err := ParseConfigBytes([]byte("name: Demo\nlanguage: ja\nregion: JP\noverlays: [jp@2026.09.1, jp-rsu@2026.10.1]\noverlay_settings:\n  jp-rsu:\n    rules:\n      custom:\n        params: {name: Sales}\n"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := jsonx.Marshal(cfg.ProjectionExtra())
	if err != nil {
		t.Fatal(err)
	}
	var extra map[string]any
	if err = jsonv2.Unmarshal(raw, &extra); err != nil {
		t.Fatal(err)
	}
	restored := Config{Extra: extra}
	if err = restored.RestoreProjectionExtra(); err != nil {
		t.Fatal(err)
	}
	if restored.Name != cfg.Name || restored.Language != cfg.Language || !reflect.DeepEqual(restored.Overlays, cfg.Overlays) || !reflect.DeepEqual(restored.Extra, cfg.Extra) {
		t.Fatalf("projection lost settings/pins: %s", raw)
	}
	if _, err = ParseConfigBytes([]byte("overlay: jp@2026.09.1\noverlays: [jp@2026.09.1]\n")); err == nil {
		t.Fatal("ambiguous pin forms accepted")
	}
}

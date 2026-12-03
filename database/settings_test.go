package database

import (
	"testing"

	"github.com/aunefyren/treningheten/models"
)

// TestServerSettings: no row means the defaults; the first save creates the one row, later saves
// update it (false included).
func TestServerSettings(t *testing.T) {
	newTestDB(t)

	settings, err := GetServerSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings.WrappedDisabled || settings.ID != ServerSettingsID {
		t.Fatalf("defaults = %+v", settings)
	}

	for _, disabled := range []bool{true, false, true} {
		saved, err := SaveServerSettings(models.ServerSettings{WrappedDisabled: disabled})
		if err != nil {
			t.Fatal(err)
		}
		read, err := GetServerSettings()
		if err != nil {
			t.Fatal(err)
		}
		if saved.WrappedDisabled != disabled || read.WrappedDisabled != disabled {
			t.Errorf("saved %v: got saved=%v read=%v", disabled, saved.WrappedDisabled, read.WrappedDisabled)
		}
	}

	var rows int64
	Instance.Model(&models.ServerSettings{}).Count(&rows)
	if rows != 1 {
		t.Errorf("rows = %d, want 1", rows)
	}
}

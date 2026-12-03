package database

import (
	"github.com/aunefyren/treningheten/models"
	"github.com/google/uuid"
)

// ServerSettingsID is the id of the single server_settings row.
var ServerSettingsID = uuid.MustParse("5e77195e-0000-4000-8000-000000000001")

// GetServerSettings returns the instance settings. Until an admin has saved any there is no row,
// and the zero value (every feature at its default) is returned.
func GetServerSettings() (settings models.ServerSettings, err error) {
	record := Instance.
		Where("server_settings.id = ?", ServerSettingsID).
		Limit(1).
		Find(&settings)
	if record.Error != nil {
		return models.ServerSettings{}, record.Error
	}
	settings.ID = ServerSettingsID
	return settings, nil
}

// SaveServerSettings writes the settings row, creating it on the first save.
func SaveServerSettings(settings models.ServerSettings) (saved models.ServerSettings, err error) {
	settings.ID = ServerSettingsID

	var count int64
	record := Instance.Model(&models.ServerSettings{}).
		Where("server_settings.id = ?", ServerSettingsID).
		Count(&count)
	if record.Error != nil {
		return models.ServerSettings{}, record.Error
	}

	if count == 0 {
		record = Instance.Create(&settings)
	} else {
		record = Instance.Model(&models.ServerSettings{}).
			Where("server_settings.id = ?", ServerSettingsID).
			Update("wrapped_disabled", settings.WrappedDisabled)
	}
	if record.Error != nil {
		return models.ServerSettings{}, record.Error
	}

	return GetServerSettings()
}

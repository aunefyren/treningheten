package models

// ServerSettings holds the instance-wide settings an admin changes at runtime from /admin, as
// opposed to config.json, which is read once at startup. There is one row (database.
// ServerSettingsID); before an admin first saves, the zero value is in force, so every field is
// named so that false is the default behaviour — WrappedDisabled rather than WrappedEnabled.
// (A `default:true` bool would also be skipped by GORM when saved as false.) See
// docs/server-settings.md.
type ServerSettings struct {
	GormModel
	WrappedDisabled bool `json:"wrapped_disabled" gorm:"not null;default:false"`
}

// ServerSettingsObject is the response shape: features worded positively.
type ServerSettingsObject struct {
	WrappedEnabled bool `json:"wrapped_enabled"`
}

// ServerSettingsUpdateRequest is the admin PUT body. Absent fields keep their value.
type ServerSettingsUpdateRequest struct {
	WrappedEnabled *bool `json:"wrapped_enabled"`
}

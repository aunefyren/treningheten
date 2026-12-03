package controllers

import (
	"net/http"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/logger"
	"github.com/aunefyren/treningheten/models"
	"github.com/gin-gonic/gin"
)

// Server settings: instance-wide switches an admin flips at runtime from /admin (today only
// Wrapped). Read on each check — one primary-key lookup — so a change applies at once, with no
// cache to keep in step. See docs/server-settings.md.

func convertServerSettingsObject(settings models.ServerSettings) models.ServerSettingsObject {
	return models.ServerSettingsObject{
		WrappedEnabled: !settings.WrappedDisabled,
	}
}

// WrappedEnabled reports whether Wrapped is switched on. A settings read that fails counts as
// off, so a broken database never shows a feature an admin turned off.
func WrappedEnabled() bool {
	settings, err := database.GetServerSettings()
	if err != nil {
		logger.Log.Warn("Failed to get server settings. Error: " + err.Error())
		return false
	}
	return !settings.WrappedDisabled
}

// requireWrappedEnabled answers 404 when Wrapped is off and reports whether the handler may go on.
func requireWrappedEnabled(context *gin.Context) bool {
	if WrappedEnabled() {
		return true
	}
	context.JSON(http.StatusNotFound, gin.H{"error": "Wrapped is turned off."})
	context.Abort()
	return false
}

// APIGetServerSettings lets any signed-in page see which features are on (GET /api/auth/settings).
func APIGetServerSettings(context *gin.Context) {
	settings, err := database.GetServerSettings()
	if err != nil {
		logger.Log.Info("Failed to get server settings. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get server settings."})
		context.Abort()
		return
	}
	context.JSON(http.StatusOK, gin.H{"settings": convertServerSettingsObject(settings), "message": "Server settings retrieved."})
}

// APIAdminUpdateServerSettings changes the settings (PUT /api/admin/settings). Fields left out of
// the body keep their value.
func APIAdminUpdateServerSettings(context *gin.Context) {
	var request models.ServerSettingsUpdateRequest
	if err := bindJSON(context, &request); err != nil || request.WrappedEnabled == nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse request."})
		context.Abort()
		return
	}

	settings, err := database.GetServerSettings()
	if err != nil {
		logger.Log.Info("Failed to get server settings. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get server settings."})
		context.Abort()
		return
	}
	settings.WrappedDisabled = !*request.WrappedEnabled

	settings, err = database.SaveServerSettings(settings)
	if err != nil {
		logger.Log.Info("Failed to save server settings. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save server settings."})
		context.Abort()
		return
	}
	context.JSON(http.StatusOK, gin.H{"settings": convertServerSettingsObject(settings), "message": "Server settings saved."})
}

package controllers

import (
	"net/http"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/logger"
	"github.com/aunefyren/treningheten/middlewares"
	"github.com/aunefyren/treningheten/models"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// sameIDSet reports whether ordered is a permutation of current: same length, no
// duplicates, and no ID outside current. A reorder must name every enabled child exactly
// once, so a stale page or a foreign ID can't leave positions half-rewritten.
func sameIDSet(ordered []uuid.UUID, current []uuid.UUID) bool {
	if len(ordered) != len(current) {
		return false
	}
	remaining := make(map[uuid.UUID]bool, len(current))
	for _, id := range current {
		remaining[id] = true
	}
	for _, id := range ordered {
		if !remaining[id] {
			return false
		}
		delete(remaining, id)
	}
	return true
}

// APISetOperationOrder rewrites the order of a session's activities.
func APISetOperationOrder(context *gin.Context) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify user ID."})
		context.Abort()
		return
	}

	exerciseID, err := uuid.Parse(context.Param("exercise_id"))
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse exercise ID."})
		context.Abort()
		return
	}

	var request models.OperationOrderRequest
	if err := bindJSON(context, &request); err != nil {
		logger.Log.Info("Failed to parse order request. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse order request."})
		context.Abort()
		return
	}

	exercise, err := database.GetExerciseByIDAndUserID(exerciseID, userID)
	if err != nil {
		logger.Log.Info("Failed to verify exercise. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify exercise."})
		context.Abort()
		return
	} else if exercise == nil {
		context.JSON(http.StatusNotFound, gin.H{"error": "Exercise not found."})
		context.Abort()
		return
	}

	operations, err := database.GetOperationsByExerciseID(exercise.ID)
	if err != nil {
		logger.Log.Info("Failed to get operations. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get operations."})
		context.Abort()
		return
	}
	currentIDs := make([]uuid.UUID, 0, len(operations))
	for _, operation := range operations {
		currentIDs = append(currentIDs, operation.ID)
	}
	if !sameIDSet(request.OperationIDs, currentIDs) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "The order must list every activity in the session exactly once."})
		context.Abort()
		return
	}

	if err := database.SetOperationPositions(exercise.ID, request.OperationIDs); err != nil {
		logger.Log.Info("Failed to save operation order. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save order."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Order saved.", "operation_ids": request.OperationIDs})
}

// APISetOperationSetOrder rewrites the order of an activity's sets.
func APISetOperationSetOrder(context *gin.Context) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify user ID."})
		context.Abort()
		return
	}

	operationID, err := uuid.Parse(context.Param("operation_id"))
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse operation ID."})
		context.Abort()
		return
	}

	var request models.OperationSetOrderRequest
	if err := bindJSON(context, &request); err != nil {
		logger.Log.Info("Failed to parse order request. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse order request."})
		context.Abort()
		return
	}

	operation, err := database.GetOperationByIDAndUserID(operationID, userID)
	if err != nil {
		context.JSON(http.StatusNotFound, gin.H{"error": "Operation not found."})
		context.Abort()
		return
	}

	operationSets, err := database.GetOperationSetsByOperationID(operation.ID)
	if err != nil {
		logger.Log.Info("Failed to get operation sets. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get operation sets."})
		context.Abort()
		return
	}
	currentIDs := make([]uuid.UUID, 0, len(operationSets))
	for _, operationSet := range operationSets {
		currentIDs = append(currentIDs, operationSet.ID)
	}
	if !sameIDSet(request.OperationSetIDs, currentIDs) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "The order must list every set in the activity exactly once."})
		context.Abort()
		return
	}

	if err := database.SetOperationSetPositions(operation.ID, request.OperationSetIDs); err != nil {
		logger.Log.Info("Failed to save operation set order. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save order."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Order saved.", "operation_set_ids": request.OperationSetIDs})
}

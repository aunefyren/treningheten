package controllers

import (
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/aunefyren/treningheten/auth"
	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/files"
	"github.com/aunefyren/treningheten/logger"
	"github.com/aunefyren/treningheten/middlewares"
	"github.com/aunefyren/treningheten/models"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

func ConvertOperationToOperationObject(operation models.Operation) (operationObject models.OperationObject, err error) {
	operationObject = models.OperationObject{}
	err = nil

	operationSets, err := database.GetOperationSetsByOperationID(operation.ID)
	if err != nil {
		logger.Log.Info("Failed to get operation sets using operation ID. Error: " + err.Error())
		return operationObject, errors.New("Failed to get operation sets using operation ID.")
	}

	operationSetObjects, err := ConvertOperationSetsToOperationSetObjects(operationSets)
	if err != nil {
		logger.Log.Info("Failed to convert operation sets to operation set objects. Error: " + err.Error())
		return operationObject, errors.New("Failed to convert operation sets to operation set objects.")
	}

	operationObject.OperationSets = operationSetObjects

	for _, operationSet := range operationSetObjects {
		if operationSet.StravaID != nil && *operationSet.StravaID != "" {
			operationObject.StravaID = operationSet.StravaID
			break
		}
	}

	if operation.ActionID != nil {
		action, err := database.GetActionByID(*operation.ActionID)
		if err != nil {
			logger.Log.Info("Failed to get action in database. Error: " + err.Error())
			return operationObject, errors.New("Failed to get action in database.")
		}

		operationObject.Action = &action
	} else {
		operationObject.Action = nil
	}

	// Flatten the linked gear's identity. Distance is left at zero here to avoid a
	// roll-up query per operation; the gear-list endpoint fills the computed total.
	if operation.GearID != nil {
		gear, err := database.GetGearByID(*operation.GearID)
		if err != nil {
			logger.Log.Info("Failed to get gear in database. Error: " + err.Error())
			return operationObject, errors.New("Failed to get gear in database.")
		} else if gear != nil {
			gearObject := ConvertGearToGearObject(*gear, models.GearUsage{})
			operationObject.Gear = &gearObject
		}
	}

	operationObject.Equipment = operation.Equipment
	operationObject.CreatedAt = operation.CreatedAt
	operationObject.DeletedAt = operation.DeletedAt
	operationObject.Enabled = operation.Enabled
	operationObject.Exercise = operation.ExerciseID
	operationObject.ID = operation.ID
	operationObject.UpdatedAt = operation.UpdatedAt
	operationObject.Type = operation.Type
	operationObject.WeightUnit = operation.WeightUnit
	operationObject.DistanceUnit = operation.DistanceUnit
	operationObject.Duration = operation.Duration
	operationObject.Position = operation.Position
	operationObject.Note = operation.Note
	operationObject.Description = operation.Description
	operationObject.Tags = []string(operation.Tags)

	return
}

func ConvertOperationsToOperationObjects(operations []models.Operation) (operationObjects []models.OperationObject, err error) {
	operationObjects = []models.OperationObject{}
	err = nil

	for _, operation := range operations {
		operationObject, err := ConvertOperationToOperationObject(operation)
		if err != nil {
			logger.Log.Info("Failed to convert operation to operation object. Ignoring... Error: " + err.Error())
			continue
		}
		operationObjects = append(operationObjects, operationObject)
	}

	// Position first (the user's or Hevy's order); CreatedAt breaks ties, so rows that
	// predate the column (all position 0) keep their creation order.
	sort.SliceStable(operationObjects, func(i, j int) bool {
		if operationObjects[i].Position != operationObjects[j].Position {
			return operationObjects[i].Position < operationObjects[j].Position
		}
		return operationObjects[j].CreatedAt.After(operationObjects[i].CreatedAt)
	})

	return
}

func ConvertOperationSetToOperationSetObject(operationSet models.OperationSet) (operationSetObject models.OperationSetObject, err error) {
	operationSetObject = models.OperationSetObject{}
	err = nil

	operationSetObject.CreatedAt = operationSet.CreatedAt
	operationSetObject.DeletedAt = operationSet.DeletedAt
	operationSetObject.Distance = operationSet.Distance
	operationSetObject.Enabled = operationSet.Enabled
	operationSetObject.ID = operationSet.ID
	operationSetObject.Operation = operationSet.OperationID
	operationSetObject.Repetitions = operationSet.Repetitions
	operationSetObject.Time = operationSet.Time
	operationSetObject.MovingTime = operationSet.MovingTime
	operationSetObject.Position = operationSet.Position
	operationSetObject.Floors = operationSet.Floors
	operationSetObject.Steps = operationSet.Steps
	operationSetObject.UpdatedAt = operationSet.UpdatedAt
	operationSetObject.Weight = operationSet.Weight
	operationSetObject.StravaID = operationSet.StravaID
	operationSetObject.StravaStreams = operationSet.StravaStreams
	operationSetObject.StravaDataRetrievedAt = operationSet.StravaDataRetrievedAt

	return
}

func ConvertOperationSetsToOperationSetObjects(operationSets []models.OperationSet) (operationSetObjects []models.OperationSetObject, err error) {
	operationSetObjects = []models.OperationSetObject{}
	err = nil

	for _, operationSet := range operationSets {
		operationSetObject, err := ConvertOperationSetToOperationSetObject(operationSet)
		if err != nil {
			logger.Log.Info("Failed to convert operation set to operation set object. Ignoring... Error: " + err.Error())
			continue
		}
		operationSetObjects = append(operationSetObjects, operationSetObject)
	}

	sort.SliceStable(operationSetObjects, func(i, j int) bool {
		if operationSetObjects[i].Position != operationSetObjects[j].Position {
			return operationSetObjects[i].Position < operationSetObjects[j].Position
		}
		return operationSetObjects[j].CreatedAt.After(operationSetObjects[i].CreatedAt)
	})

	return
}

func APIGetOperationsForUser(context *gin.Context) {
	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + "Failed to verify user ID.")
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		context.Abort()
		return
	}

	operations, err := database.GetOperationsByUserID(userID)
	if err != nil {
		logger.Log.Info("Failed to get operations. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get operations."})
		context.Abort()
		return
	}

	operationObjects, err := ConvertOperationsToOperationObjects(operations)
	if err != nil {
		logger.Log.Info("Failed to get convert operations to operation objects. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get convert operations to operation objects."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Operations retrieved.", "operations": operationObjects})
}

func APIGetOperation(context *gin.Context) {
	var operationID = context.Param("operation_id")

	operationIDUUID, err := uuid.Parse(operationID)
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse ID."})
		context.Abort()
		return
	}

	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + "Failed to verify user ID.")
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		context.Abort()
		return
	}

	operation, err := database.GetOperationByIDAndUserID(operationIDUUID, userID)
	if err != nil {
		logger.Log.Info("Failed to get operation. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get operation."})
		context.Abort()
		return
	}

	operationObject, err := ConvertOperationToOperationObject(operation)
	if err != nil {
		logger.Log.Info("Failed to get convert operation to operation object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get convert operation to operation object."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Operation retrieved.", "operation": operationObject})
}

func APIGetOperationSets(context *gin.Context) {
	operationSets := []models.OperationSet{}

	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + "Failed to verify user ID.")
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		context.Abort()
		return
	}

	operationID, okay := context.GetQuery("operation_id")
	if !okay {
		operationSets, err = database.GetOperationSetsByUserID(userID)
		if err != nil {
			logger.Log.Info("Failed to get operation sets. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get operation sets."})
			context.Abort()
			return
		}
	} else {
		// Parse id
		operationIDUUID, err := uuid.Parse(operationID)
		if err != nil {
			logger.Log.Info("Failed to parse operation ID. Error: " + err.Error())
			context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse operation ID."})
			context.Abort()
			return
		}

		operationSets, err = database.GetOperationSetsByOperationIDAndUserID(operationIDUUID, userID)
		if err != nil {
			logger.Log.Info("Failed to get operation sets. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get operation sets."})
			context.Abort()
			return
		}
	}

	operationSetObjects, err := ConvertOperationSetsToOperationSetObjects(operationSets)
	if err != nil {
		logger.Log.Info("Failed to get convert operation sets to operation set objects. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get convert operation sets to operation set objects."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Operation sets retrieved.", "operation_sets": operationSetObjects})
}

// validEquipment reports whether equipment is one of the supported equipment types.
func validEquipment(equipment string) bool {
	switch equipment {
	case "barbells", "dumbbells", "bands", "rope", "bench", "treadmill", "machine":
		return true
	}
	return false
}

// applyActionToOperation links action to operation; the action decides the operation type.
func applyActionToOperation(operation *models.Operation, action models.Action) {
	operation.ActionID = &action.ID
	operation.Action = &action
	operation.Type = action.Type
}

func APICreateOperationForUser(context *gin.Context) {
	// Initialize variables
	var operationCreationRequest models.OperationCreationRequest
	var operation models.Operation

	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify user ID."})
		context.Abort()
		return
	}

	// Parse creation request
	if err := bindJSON(context, &operationCreationRequest); err != nil {
		logger.Log.Info("Failed to parse creation request. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse creation request."})
		context.Abort()
		return
	}

	// Ownership check: the getter is user-scoped, so a session belonging to someone else (or a
	// bad id) resolves to nil. Without the nil branch this only caught database errors, and an
	// activity could be attached to another user's session.
	exercise, err := database.GetExerciseByIDAndUserID(operationCreationRequest.ExerciseID, userID)
	if err != nil {
		logger.Log.Info("Failed to verify exercise. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify exercise."})
		context.Abort()
		return
	} else if exercise == nil {
		logger.Log.Info("Exercise not found for user.")
		context.JSON(http.StatusNotFound, gin.H{"error": "Exercise not found."})
		context.Abort()
		return
	}

	operation.ActionID = nil
	operation.DistanceUnit = operationCreationRequest.DistanceUnit
	operation.ExerciseID = operationCreationRequest.ExerciseID
	operation.Type = operationCreationRequest.Type
	operation.WeightUnit = operationCreationRequest.WeightUnit
	operation.ID = uuid.New()

	if operationCreationRequest.Equipment != nil {
		trimmedEquipment := *operationCreationRequest.Equipment

		if !validEquipment(trimmedEquipment) {
			context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid equipment type."})
			context.Abort()
			return
		}

		operation.Equipment = &trimmedEquipment
	} else {
		emptyString := ""
		operation.Equipment = &emptyString
	}

	// An action is optional on create; when given it decides the type, as on update.
	if operationCreationRequest.Action != nil {
		action, err := database.GetVisibleActionByID(*operationCreationRequest.Action, userID)
		if err != nil {
			logger.Log.Info("Failed to get action by ID. Error: " + err.Error())
			context.JSON(http.StatusBadRequest, gin.H{"error": "Choose a valid exercise."})
			context.Abort()
			return
		}
		applyActionToOperation(&operation, action)
	}

	if operation.Type != "lifting" && operation.Type != "moving" && operation.Type != "timing" {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid operation type."})
		context.Abort()
		return
	}

	if operation.DistanceUnit != "km" && operation.DistanceUnit != "miles" {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid operation distance unit."})
		context.Abort()
		return
	}

	if operation.WeightUnit != "kg" && operation.WeightUnit != "lb" {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid operation weight unit."})
		context.Abort()
		return
	}

	// A new activity goes to the end of the session.
	operation.Position, err = database.GetNextOperationPosition(operation.ExerciseID)
	if err != nil {
		logger.Log.Info("Failed to get next operation position. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create operation."})
		context.Abort()
		return
	}

	operation, err = database.CreateOperationInDB(operation)
	if err != nil {
		logger.Log.Info("Failed to create operation. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create operation."})
		context.Abort()
		return
	}

	operationObject, err := ConvertOperationToOperationObject(operation)
	if err != nil {
		logger.Log.Info("Failed to get convert operation to operation object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get convert operation to operation object."})
		context.Abort()
		return
	}

	// Give achievement to user for adding operation to exercise, ignore outcome
	goSafely("achievement grant", func() {
		GiveUserAnAchievement(userID, uuid.MustParse("3d745d3a-b4b8-4194-bc72-653cfe4c351b"), time.Now(), 5)
	})

	context.JSON(http.StatusCreated, gin.H{"message": "Operation created.", "operation": operationObject})
}

func APICreateOperationSetForUser(context *gin.Context) {
	// Initialize variables
	var operationSetCreationRequest models.OperationSetCreationRequest
	var operationSet models.OperationSet

	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify user ID."})
		context.Abort()
		return
	}

	// Parse creation request
	if err := bindJSON(context, &operationSetCreationRequest); err != nil {
		logger.Log.Info("Failed to parse creation request. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse creation request."})
		context.Abort()
		return
	}

	operation, err := database.GetOperationByIDAndUserID(operationSetCreationRequest.OperationID, userID)
	if err != nil {
		logger.Log.Info("Failed to verify operation. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify operation."})
		context.Abort()
		return
	}

	operationSet.Distance = operationSetCreationRequest.Distance
	operationSet.Repetitions = operationSetCreationRequest.Repetitions
	operationSet.Time = operationSetCreationRequest.Time
	operationSet.Weight = operationSetCreationRequest.Weight
	operationSet.OperationID = operationSetCreationRequest.OperationID
	operationSet.ID = uuid.New()

	// A new set goes to the end of the activity.
	operationSet.Position, err = database.GetNextOperationSetPosition(operationSet.OperationID)
	if err != nil {
		logger.Log.Info("Failed to get next operation set position. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create operation set."})
		context.Abort()
		return
	}

	operationSet, err = database.CreateOperationSetInDB(operationSet)
	if err != nil {
		logger.Log.Info("Failed to create operation set. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create operation set."})
		context.Abort()
		return
	}

	operationSetObject, err := ConvertOperationSetToOperationSetObject(operationSet)
	if err != nil {
		logger.Log.Info("Failed to get convert operation set to operation set object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get convert operation set to operation set object."})
		context.Abort()
		return
	}

	// ConvertOperationToOperationObject already loads every set from the DB,
	// including the one just created — so it must NOT be appended again (doing so
	// returns the new set twice).
	operationObject, err := ConvertOperationToOperationObject(operation)
	if err != nil {
		logger.Log.Info("Failed to get convert operation to operation object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get convert operation to operation object."})
		context.Abort()
		return
	}

	context.JSON(http.StatusCreated, gin.H{"message": "Operation set created.", "operation_set": operationSetObject, "operation": operationObject})
}

// resolveGearIDForUser validates an explicit gear id from an operation update.
// An empty string clears the gear (returns nil). A non-empty value must parse as
// a UUID and belong to the user. clientErr carries a 400-worthy message (bad id
// or gear not owned); serverErr carries a lookup failure (500). Callers only
// invoke this when a gear value was actually supplied.
func resolveGearIDForUser(raw string, userID uuid.UUID) (gearID *uuid.UUID, clientErr string, serverErr error) {
	if raw == "" {
		return nil, "", nil
	}

	parsed, err := uuid.Parse(raw)
	if err != nil {
		return nil, "Failed to verify gear ID.", nil
	}

	gear, err := database.GetGearByIDAndUserID(parsed, userID)
	if err != nil {
		return nil, "", err
	} else if gear == nil {
		return nil, "Gear not found.", nil
	}

	return &parsed, "", nil
}

// gearAutoAssignApplies reports whether an operation update should fill in the user's primary
// gear: the request left gear alone (the caller checks that), the activity carries gear and
// has none, its action names a gear type, and the update is a transition — the action
// changed, or the activity just became gear-carrying (lifting → moving/timing). The
// transition is what keeps an explicit clear cleared: later edits of the same activity
// don't refill it. Gear already set is never swapped. See docs/gear.md.
func gearAutoAssignApplies(operation models.Operation, previousActionID *uuid.UUID, previousType string) bool {
	if operation.GearID != nil || !operationTakesGear(operation.Type) {
		return false
	}
	if operation.Action == nil || operation.Action.GearType == "" {
		return false
	}
	return !sameUUIDPointer(previousActionID, operation.ActionID) || !operationTakesGear(previousType)
}

func APIUpdateOperation(context *gin.Context) {
	// Initialize variables
	var operationUpdateRequest models.OperationUpdateRequest
	var operation models.Operation

	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify user ID."})
		context.Abort()
		return
	}

	var operationID = context.Param("operation_id")
	operationIDUUID, err := uuid.Parse(operationID)
	if err != nil {
		logger.Log.Info("Failed to verify operation ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify operation ID."})
		context.Abort()
		return
	}

	// Parse update request
	if err := bindJSON(context, &operationUpdateRequest); err != nil {
		logger.Log.Info("Failed to parse update request. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse update request."})
		context.Abort()
		return
	}

	operation, err = database.GetOperationByIDAndUserID(operationIDUUID, userID)
	if err != nil {
		logger.Log.Info("Failed to get operation. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get operation."})
		context.Abort()
		return
	}

	previousActionID := operation.ActionID
	previousType := operation.Type
	previousDistanceUnit := operation.DistanceUnit

	if operationUpdateRequest.Action != "" {
		action, err := database.GetVisibleActionByName(operationUpdateRequest.Action, userID)
		if err != nil {
			logger.Log.Info("Failed to get action by name. Error: " + err.Error())
			context.JSON(http.StatusBadRequest, gin.H{"error": "Choose a valid exercise."})
			context.Abort()
			return
		}

		applyActionToOperation(&operation, action)
	} else {
		operation.ActionID = nil
		operation.Action = nil
		operation.Type = operationUpdateRequest.Type
	}

	operation.DistanceUnit = operationUpdateRequest.DistanceUnit
	operation.WeightUnit = operationUpdateRequest.WeightUnit

	// Legacy per-operation equipment: omitted leaves it untouched, empty clears it.
	if operationUpdateRequest.Equipment != nil {
		trimmedEquipment := *operationUpdateRequest.Equipment

		if trimmedEquipment != "" && !validEquipment(trimmedEquipment) {
			context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid equipment type."})
			context.Abort()
			return
		}

		operation.Equipment = &trimmedEquipment
	}

	if operation.Type != "lifting" && operation.Type != "moving" && operation.Type != "timing" {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid operation type."})
		context.Abort()
		return
	}

	if operation.DistanceUnit != "km" && operation.DistanceUnit != "miles" {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid operation distance unit."})
		context.Abort()
		return
	}

	if operation.WeightUnit != "kg" && operation.WeightUnit != "lb" {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid operation weight unit."})
		context.Abort()
		return
	}

	// Tags are replaced only when explicitly provided; validate against the
	// controlled vocabulary and de-duplicate.
	if operationUpdateRequest.Tags != nil {
		validatedTags := []string{}
		for _, tag := range *operationUpdateRequest.Tags {
			trimmedTag := strings.TrimSpace(tag)
			if trimmedTag == "" {
				continue
			}
			if !models.IsValidTag(trimmedTag) {
				context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid tag: " + trimmedTag})
				context.Abort()
				return
			}
			if !slices.Contains(validatedTags, trimmedTag) {
				validatedTags = append(validatedTags, trimmedTag)
			}
		}
		operation.Tags = models.TagList(validatedTags)
	}

	// Description is replaced only when explicitly provided; an empty value clears it.
	if operationUpdateRequest.Description != nil {
		trimmedDescription := *operationUpdateRequest.Description
		if trimmedDescription == "" {
			operation.Description = nil
		} else {
			operation.Description = &trimmedDescription
		}
	}

	// Gear is replaced only when explicitly provided (non-moving op cards omit it);
	// an empty value clears it, otherwise the gear must belong to the user.
	if operationUpdateRequest.GearID != nil {
		gearID, clientErr, serverErr := resolveGearIDForUser(*operationUpdateRequest.GearID, userID)
		if serverErr != nil {
			logger.Log.Error("Failed to resolve gear. Error: " + serverErr.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get gear."})
			context.Abort()
			return
		} else if clientErr != "" {
			logger.Log.Warn("Rejected gear for operation update: " + clientErr)
			context.JSON(http.StatusBadRequest, gin.H{"error": clientErr})
			context.Abort()
			return
		}
		operation.GearID = gearID
	} else if gearAutoAssignApplies(operation, previousActionID, previousType) {
		gear, err := database.GetPrimaryGearForUserAndType(userID, operation.Action.GearType)
		if err != nil {
			// The suggestion is a convenience; failing to look it up must not fail the save.
			logger.Log.Warn("Failed to look up primary gear for auto-assign. Error: " + err.Error())
		} else if gear != nil {
			operation.GearID = &gear.ID
		}
	}

	operation, err = database.UpdateOperationInDB(operation)
	if err != nil {
		logger.Log.Info("Failed to update operation. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update operation."})
		context.Abort()
		return
	}

	// A new activity type tracks different best-effort distances (a run's 5 km, a ride's
	// 40 km), and a new distance unit changes the recorded distance a stream without GPS is
	// calibrated to (models.CalibratedStreams), so recompute them from the stored stream.
	if !sameUUIDPointer(previousActionID, operation.ActionID) || previousDistanceUnit != operation.DistanceUnit {
		if err := refreshBestEfforts(operation.ID, userID); err != nil {
			logger.Log.Warn("Failed to refresh best efforts for operation " + operation.ID.String() + ". Error: " + err.Error())
		}
	}

	operationObject, err := ConvertOperationToOperationObject(operation)
	if err != nil {
		logger.Log.Info("Failed to get convert operation to operation object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get convert operation to operation object."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Operation updated.", "operation": operationObject})
}

func APIUpdateOperationSet(context *gin.Context) {
	// Initialize variables
	var operationSetUpdateRequest models.OperationSetUpdateRequest
	var operationSet models.OperationSet

	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify user ID."})
		context.Abort()
		return
	}

	var operationSetID = context.Param("operation_set_id")
	operationSetIDUUID, err := uuid.Parse(operationSetID)
	if err != nil {
		logger.Log.Info("Failed to verify operation set ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify operation set ID."})
		context.Abort()
		return
	}

	// Parse update request
	if err := bindJSON(context, &operationSetUpdateRequest); err != nil {
		logger.Log.Info("Failed to parse update request. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse update request."})
		context.Abort()
		return
	}

	operationSet, err = database.GetOperationSetByIDAndUserID(operationSetIDUUID, userID)
	if err != nil {
		abortOperationSetLookup(context, err)
		return
	}

	distanceChanged := !sameFloatPointer(operationSet.Distance, operationSetUpdateRequest.Distance)
	operationSet.Distance = operationSetUpdateRequest.Distance
	operationSet.Repetitions = operationSetUpdateRequest.Repetitions
	operationSet.MovingTime = operationSetUpdateRequest.MovingTime
	operationSet.Weight = operationSetUpdateRequest.Weight
	operationSet.Floors = operationSetUpdateRequest.Floors
	operationSet.Steps = operationSetUpdateRequest.Steps

	operationSet, err = database.UpdateOperationSetInDB(operationSet)
	if err != nil {
		logger.Log.Info("Failed to update operation set. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update operation set."})
		context.Abort()
		return
	}

	// A stream without GPS is calibrated to the recorded distance (models.CalibratedStreams),
	// so its best efforts follow a corrected distance.
	if distanceChanged && operationSet.StravaStreams != nil {
		if err := refreshBestEfforts(operationSet.OperationID, userID); err != nil {
			logger.Log.Warn("Failed to refresh best efforts for operation " + operationSet.OperationID.String() + ". Error: " + err.Error())
		}
	}

	operationSetObject, err := ConvertOperationSetToOperationSetObject(operationSet)
	if err != nil {
		logger.Log.Info("Failed to get convert operation set to operation set object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get convert operation set to operation set object."})
		context.Abort()
		return
	}

	operation, err := database.GetOperationByIDAndUserID(operationSet.OperationID, userID)
	if err != nil {
		logger.Log.Info("Failed to get operation. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get operation."})
		context.Abort()
		return
	}

	operationObject, err := ConvertOperationToOperationObject(operation)
	if err != nil {
		logger.Log.Info("Failed to get convert operation to operation object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get convert operation to operation object."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Operation set updated.", "operation_set": operationSetObject, "operation": operationObject})
}

func APIDeleteOperation(context *gin.Context) {
	var operationID = context.Param("operation_id")

	operationIDUUID, err := uuid.Parse(operationID)
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse ID."})
		context.Abort()
		return
	}

	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + "Failed to verify user ID.")
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		context.Abort()
		return
	}

	operation, err := database.GetOperationByIDAndUserID(operationIDUUID, userID)
	if err != nil {
		logger.Log.Info("Failed to get operation. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get operation."})
		context.Abort()
		return
	}

	operation.Enabled = false
	operation, err = database.UpdateOperationInDB(operation)
	if err != nil {
		logger.Log.Info("Failed to update operation in the database. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update operation in the database."})
		context.Abort()
		return
	}

	operationObject, err := ConvertOperationToOperationObject(operation)
	if err != nil {
		logger.Log.Info("Failed to get convert operation to operation object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get convert operation to operation object."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Operation deleted.", "operation": operationObject})
}

// abortOperationSetLookup answers a failed GetOperationSetByIDAndUserID: 404 when the set
// doesn't exist or isn't the caller's, 500 otherwise.
func abortOperationSetLookup(context *gin.Context, err error) {
	if errors.Is(err, database.ErrOperationSetNotFound) {
		context.JSON(http.StatusNotFound, gin.H{"error": "Operation set not found."})
		context.Abort()
		return
	}
	logger.Log.Info("Failed to get operation set. Error: " + err.Error())
	context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get operation set."})
	context.Abort()
}

func APIDeleteOperationSet(context *gin.Context) {
	var operationSetID = context.Param("operation_set_id")

	operationSetIDUUID, err := uuid.Parse(operationSetID)
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse ID."})
		context.Abort()
		return
	}

	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + "Failed to verify user ID.")
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		context.Abort()
		return
	}

	operationSet, err := database.GetOperationSetByIDAndUserID(operationSetIDUUID, userID)
	if err != nil {
		abortOperationSetLookup(context, err)
		return
	}

	operationSet.Enabled = false
	operationSet, err = database.UpdateOperationSetInDB(operationSet)
	if err != nil {
		logger.Log.Info("Failed to update operation in the database. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update operation in the database."})
		context.Abort()
		return
	}

	operationSetObject, err := ConvertOperationSetToOperationSetObject(operationSet)
	if err != nil {
		logger.Log.Info("Failed to get convert operation set to operation set object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get convert operation set to operation set object."})
		context.Abort()
		return
	}

	operation, err := database.GetOperationByIDAndUserID(operationSet.OperationID, userID)
	if err != nil {
		logger.Log.Info("Failed to get operation from the database. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get operation from the database."})
		context.Abort()
		return
	}

	operationObject, err := ConvertOperationToOperationObject(operation)
	if err != nil {
		logger.Log.Info("Failed to get convert operation to operation object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get convert operation to operation object."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Operation set deleted.", "operation_set": operationSetObject, "operation": operationObject})
}

func APIGetActions(context *gin.Context) {
	actions := []models.Action{}
	var err error

	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + "Failed to verify user ID.")
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		context.Abort()
		return
	}

	experiencedString, okay := context.GetQuery("experienced")
	if !okay || strings.ToLower(experiencedString) != "true" {
		actions, err = database.GetEnabledActionsVisibleToUser(userID)
		if err != nil {
			logger.Log.Info("Failed to get actions. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get actions."})
			context.Abort()
			return
		}
	} else {
		actions, err = database.GetActionsDoneUsingUserID(userID)
		if err != nil {
			logger.Log.Info("Failed to get actions done by user. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get actions done by user."})
			context.Abort()
			return
		}
	}

	context.JSON(http.StatusOK, gin.H{"message": "Actions retrieved.", "actions": actions})
}

func APICreateAction(context *gin.Context) {
	// Initialize variables
	var actionCreationRequest models.ActionCreationRequest
	var action models.Action

	principal, err := middlewares.Authenticate(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify user ID."})
		context.Abort()
		return
	}
	userID := principal.UserID

	// Parse creation request
	err = bindJSON(context, &actionCreationRequest)
	if err != nil {
		logger.Log.Info("Failed to parse creation request. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse creation request."})
		context.Abort()
		return
	}

	caserEng := cases.Title(language.English)
	caserNor := cases.Title(language.Norwegian)

	action.BodyPart = caserEng.String(actionCreationRequest.BodyPart)
	action.Name = caserEng.String(actionCreationRequest.Name)
	action.NorwegianName = caserNor.String(actionCreationRequest.NorwegianName)

	action.Type = actionCreationRequest.Type
	action.Description = actionCreationRequest.Description
	action.ID = uuid.New()

	if action.Type != "lifting" && action.Type != "moving" && action.Type != "timing" {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid exercise type."})
		context.Abort()
		return
	}

	action.Category = actionCreationRequest.Category
	if action.Category == "" {
		action.Category = models.DefaultActionCategory(action.Type)
	} else if !models.ValidActionCategory(action.Category) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid exercise category."})
		context.Abort()
		return
	}

	action.Equipment = actionCreationRequest.Equipment
	if !models.ValidActionEquipment(action.Equipment) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid equipment type."})
		context.Abort()
		return
	}

	action.GearType = actionCreationRequest.GearType
	if action.GearType != "" && !validGearType(action.GearType) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid gear type."})
		context.Abort()
		return
	}

	if action.Name == "" && action.NorwegianName == "" {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Both names can't be empty."})
		context.Abort()
		return
	}

	if !models.ValidActionName(action.Name) || !models.ValidActionName(action.NorwegianName) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid exercise name."})
		context.Abort()
		return
	}

	if len(action.Description) > 255 {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid description length."})
		context.Abort()
		return
	}

	// A new action is private to its creator unless an admin shares it with everyone.
	// Sharing needs the same proof as the admin routes: an admin-scoped token and an
	// account that is still an admin.
	if actionCreationRequest.Shared {
		admin := false
		if auth.ScopeHasAdmin(principal.Scope) {
			user, err := database.GetUserInformation(userID)
			if err != nil {
				logger.Log.Info("Failed to check admin status. Error: " + err.Error())
				context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to check account."})
				context.Abort()
				return
			}
			admin = user.Admin != nil && *user.Admin
		}
		if !admin {
			context.JSON(http.StatusForbidden, gin.H{"error": "Only admins can share an exercise with everyone."})
			context.Abort()
			return
		}
	} else {
		action.UserID = &userID
	}

	// The builder picks actions by name, so a name must stay unambiguous among the actions
	// this user can see.
	taken, err := database.ActionNameTakenForUser(userID, []string{action.Name, action.NorwegianName})
	if err != nil {
		logger.Log.Info("Failed to check action name. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create action."})
		context.Abort()
		return
	} else if taken {
		context.JSON(http.StatusConflict, gin.H{"error": "An exercise with that name already exists."})
		context.Abort()
		return
	}

	action, err = database.CreateActionInDB(action)
	if err != nil {
		logger.Log.Info("Failed to create action. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create action."})
		context.Abort()
		return
	}

	context.JSON(http.StatusCreated, gin.H{"message": "Action created.", "action": action})
}

// computeActionMediaStatistics aggregates a period's matched-session playback rows into
// the soundtrack overlay. Songs drive the track/artist tallies and music listening time.
// Spoken audio is split by type: podcasts group by show (TopPodcast.Count = that show's
// episode count) and audiobooks group by book (Artist holds the author), each with its
// own listening time — so a spoken-audio soundtrack reads as more than one number.
// SpokenTime is kept as the podcast+audiobook total for compatibility. A play's span is
// its TrackLength when known, else the StartedAt→EndedAt gap. Returns nil when there are
// no rows so the caller leaves the block out entirely.
func computeActionMediaStatistics(playback []models.MediaPlaybackObject) *models.ActionMediaStatistics {
	if len(playback) == 0 {
		return nil
	}

	stats := models.ActionMediaStatistics{}
	trackCounts := map[string]*models.MediaCountItem{}
	artistCounts := map[string]*models.MediaCountItem{}
	podcastShows := map[string]*models.MediaCountItem{}
	audiobooks := map[string]*models.MediaCountItem{}
	podcastEpisodes := map[string]bool{}

	for _, row := range playback {
		span := models.Seconds(0)
		if row.TrackLength != nil && *row.TrackLength > 0 {
			span = *row.TrackLength
		} else if row.EndedAt != nil {
			if seconds := models.SecondsFrom(row.EndedAt.Sub(row.StartedAt)); seconds > 0 {
				span = seconds
			}
		}

		artist := ""
		if row.Artist != nil {
			artist = *row.Artist
		}
		album := ""
		if row.Album != nil {
			album = *row.Album
		}
		artwork := ""
		if row.ArtworkURL != nil {
			artwork = *row.ArtworkURL
		}
		// The artist tile prefers the artist's own image over one of their covers.
		artistArtwork := artwork
		if row.ArtistArtworkURL != nil && *row.ArtistArtworkURL != "" {
			artistArtwork = *row.ArtistArtworkURL
		}

		switch row.MediaType {
		case models.MediaTypePodcast:
			stats.SpokenTime += span
			stats.PodcastTime += span
			// Group by show. Plex puts the show in the artist (GrandparentTitle);
			// Audiobookshelf puts it in the album, its artist being the publisher, which
			// is one name across many shows ("NRK"). Fall back to the episode title.
			show := firstNonEmpty(artist, album, row.Title)
			if row.Provider == models.MediaProviderAudiobookshelf {
				show = firstNonEmpty(album, artist, row.Title)
			}
			podcastEpisodes[show+"\x00"+row.Title] = true
			if item := podcastShows[show]; item != nil {
				item.Count += 1
				if item.Artwork == "" {
					item.Artwork = artwork
				}
			} else {
				podcastShows[show] = &models.MediaCountItem{Title: show, Count: 1, Artwork: artwork}
			}
			continue
		case models.MediaTypeAudiobook:
			stats.SpokenTime += span
			stats.AudiobookTime += span
			// Group by book title; the artist is the author.
			if item := audiobooks[row.Title]; item != nil {
				item.Count += 1
				if item.Artwork == "" {
					item.Artwork = artwork
				}
			} else {
				audiobooks[row.Title] = &models.MediaCountItem{Title: row.Title, Artist: artist, Count: 1, Artwork: artwork}
			}
			continue
		}

		// Song.
		stats.Songs += 1
		stats.ListeningTime += span

		trackKey := row.Title + "\x00" + artist
		if item := trackCounts[trackKey]; item != nil {
			item.Count += 1
			if item.Artwork == "" {
				item.Artwork = artwork
			}
		} else {
			trackCounts[trackKey] = &models.MediaCountItem{Title: row.Title, Artist: artist, Count: 1, Artwork: artwork}
		}

		if artist != "" {
			if item := artistCounts[artist]; item != nil {
				item.Count += 1
				if item.Artwork == "" {
					item.Artwork = artistArtwork
				}
			} else {
				artistCounts[artist] = &models.MediaCountItem{Title: artist, Count: 1, Artwork: artistArtwork}
			}
		}
	}

	stats.UniqueArtists = len(artistCounts)
	stats.TopTrack = mostPlayedItem(trackCounts)
	stats.TopArtist = mostPlayedItem(artistCounts)
	stats.PodcastEpisodes = len(podcastEpisodes)
	stats.Audiobooks = len(audiobooks)
	stats.TopPodcast = mostPlayedItem(podcastShows)
	stats.TopAudiobook = mostPlayedItem(audiobooks)

	return &stats
}

// firstNonEmpty returns the first non-empty (after trimming) value, or "" if all blank.
// Used to pick a podcast show label from the artist/album/title fallbacks.
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// mostPlayedItem returns the highest-count tally, breaking ties by Title for a stable
// result. Returns nil for an empty map (e.g. a spoken-audio-only period has no songs).
func mostPlayedItem(items map[string]*models.MediaCountItem) *models.MediaCountItem {
	var best *models.MediaCountItem
	for _, item := range items {
		if best == nil || item.Count > best.Count || (item.Count == best.Count && item.Title < best.Title) {
			best = item
		}
	}
	return best
}

func APISyncStravaOperationSet(context *gin.Context) {
	var operationSetID = context.Param("operation_set_id")

	if !files.ConfigFile.StravaEnabled {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Strava is disabled on the tenant."})
		context.Abort()
		return
	}

	operationSetIDUUID, err := uuid.Parse(operationSetID)
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse ID."})
		context.Abort()
		return
	}

	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + "Failed to verify user ID.")
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		context.Abort()
		return
	}

	operationSet, err := database.GetOperationSetByIDAndUserID(operationSetIDUUID, userID)
	if err != nil {
		abortOperationSetLookup(context, err)
		return
	}

	if operationSet.StravaID == nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Operation set is not connected to a Strava activity."})
		context.Abort()
		return
	}

	user, err := database.GetAllUserInformation(userID)
	if err != nil {
		logger.Log.Info("Failed to get user object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user object."})
		context.Abort()
		return
	}

	token, err := StravaGetAuthorizationForUser(user)
	if err != nil {
		logger.Log.Info("Failed to get authorize user toward Strava. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get authorize user toward Strava."})
		context.Abort()
		return
	}

	activity, err := StravaGetActivity(token, *operationSet.StravaID)
	if err != nil {
		logger.Log.Info("Failed to get activity from Strava. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get activity from Strava."})
		context.Abort()
		return
	}

	err = StravaSyncActivityForUser(activity, user, token, true)
	if err != nil {
		logger.Log.Info("Failed to update exercise with Strava data. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update exercise with Strava data."})
		context.Abort()
		return
	}

	operationSet, err = database.GetOperationSetByIDAndUserID(operationSetIDUUID, userID)
	if err != nil {
		abortOperationSetLookup(context, err)
		return
	}

	operationSetObject, err := ConvertOperationSetToOperationSetObject(operationSet)
	if err != nil {
		logger.Log.Info("Failed to get convert operation set to operation set object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get convert operation set to operation set object."})
		context.Abort()
		return
	}

	operation, err := database.GetOperationByIDAndUserID(operationSet.OperationID, userID)
	if err != nil {
		logger.Log.Info("Failed to get operation. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get operation."})
		context.Abort()
		return
	}

	operationObject, err := ConvertOperationToOperationObject(operation)
	if err != nil {
		logger.Log.Info("Failed to get convert operation to operation object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get convert operation to operation object."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Operation set synced.", "operation_set": operationSetObject, "operation": operationObject})
}

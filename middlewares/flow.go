package middlewares

import (
	"errors"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/models"
)

// Pending flows: a takeover the user must finish before the rest of the app opens up.
// Only one is reported at a time, in this priority order. See docs/takeover.md.
const (
	FlowVerify     = "verify"
	FlowOnboarding = "onboarding"
	FlowDebt       = "debt"
)

// pendingFlowErrors is the 403 error text per flow. The verify text is matched by
// older clients, so it never changes.
var pendingFlowErrors = map[string]string{
	FlowVerify:     "you must verify your account",
	FlowOnboarding: "you must finish setting up your account",
	FlowDebt:       "you must spin the wheel for your debt",
}

// FlowAllowedRoutes lists, per flow, the routes (gin FullPath) a user with that flow
// pending may still call. Everything else under Auth() answers 403 with pending_flow.
// A route a flow page calls must be listed here, or the page locks itself out.
// FlowVerify has no entry: verification runs on open routes, and stays locked on every
// auth route for every token type.
var FlowAllowedRoutes = map[string][]string{
	FlowOnboarding: {
		"/api/auth/tokens/validate",
		"/api/auth/settings",
		"/api/auth/onboarding",
		"/api/auth/onboarding/complete",
		"/api/auth/users/:user_id",
		"/api/auth/seasons/:season_id",
		"/api/auth/goals",
		"/api/auth/activity-goal-settings",
		"/api/auth/users/:user_id/strava",
		"/api/auth/users/:user_id/hevy",
		"/api/auth/notifications/subscribe",
		"/api/auth/users/:user_id/training-profile",
		"/api/auth/hr-zone-systems",
	},
	FlowDebt: {
		"/api/auth/tokens/validate",
		"/api/auth/settings",
		"/api/auth/debts/unchosen",
		"/api/auth/debts/:debt_id",
		"/api/auth/debts/:debt_id/choose",
	},
}

// flowAllows reports whether route may be called while flow is pending.
func flowAllows(flow string, route string) bool {
	for _, allowed := range FlowAllowedRoutes[flow] {
		if allowed == route {
			return true
		}
	}
	return false
}

// takeoverApplies reports whether the takeover locks (other than verify) apply to this
// principal. Only the web app's own sessions are locked: PATs and third-party OAuth
// clients (MCP included) keep working, so an integration never breaks because its owner
// has a wheel to spin.
func takeoverApplies(principal Principal) bool {
	if principal.IsPAT {
		return false
	}
	return principal.ClientID == "" || principal.ClientID == models.FirstPartyClientID
}

// pendingTakeover returns the takeover flow (other than verify) pending for the user, or
// "". Verify is decided by the caller, which already has the user row.
func pendingTakeover(user *models.User) (string, error) {
	if user.OnboardedAt == nil {
		return FlowOnboarding, nil
	}
	_, debtFound, err := database.GetUnchosenDebtForUserByUserID(user.ID)
	if err != nil {
		return "", err
	}
	if debtFound {
		return FlowDebt, nil
	}
	return "", nil
}

// PendingFlowFor returns the takeover flow pending for the caller behind authHeader, or
// "". The token validation endpoint reports it so the frontend can send the user to the
// flow's page. Verify never shows up here: Auth() already answered 403 for it.
func PendingFlowFor(authHeader string) (string, error) {
	principal, err := authenticate(authHeader)
	if err != nil {
		return "", err
	}
	if !takeoverApplies(principal) {
		return "", nil
	}
	user, err := database.GetUserByIDIncludingDisabled(principal.UserID)
	if err != nil {
		return "", err
	}
	if user == nil {
		return "", errors.New("no such user")
	}
	return pendingTakeover(user)
}

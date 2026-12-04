package middlewares

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/aunefyren/treningheten/auth"
	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/files"
	"github.com/aunefyren/treningheten/models"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// seedUnchosenDebt gives the user a debt with no winner chosen yet: the debt takeover.
func seedUnchosenDebt(t *testing.T, loserID uuid.UUID) models.Debt {
	t.Helper()
	debt := models.Debt{Date: time.Now(), SeasonID: uuid.New(), LoserID: loserID, Enabled: true}
	debt.ID = uuid.New()
	if err := database.Instance.Omit("Season", "Loser", "Winner").Create(&debt).Error; err != nil {
		t.Fatalf("failed to seed debt: %v", err)
	}
	return debt
}

func flowRouter() *gin.Engine {
	router := gin.New()
	ok := func(context *gin.Context) { context.String(http.StatusOK, "ok") }
	router.GET("/api/auth/seasons", Auth(false), ok)
	router.GET("/api/auth/debts/:debt_id", Auth(false), ok)
	router.GET("/api/admin/users", Auth(true), ok)
	return router
}

func pendingFlowOf(t *testing.T, body []byte) string {
	t.Helper()
	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("body %q is not JSON: %v", body, err)
	}
	flow, _ := decoded["pending_flow"].(string)
	return flow
}

func TestDebtTakeoverLocksWebSessionsOnly(t *testing.T) {
	withAuthDB(t)
	router := flowRouter()

	loser := makeAuthUser(t, "loser@flow.test", authUser{admin: true, enabled: true, verified: true})
	seedUnchosenDebt(t, loser.ID)

	webJWT := func(clientID string) string {
		token, _, err := auth.GenerateAccessToken(loser.ID, true, auth.ScopeForUser(true), clientID)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	pat := patFor(t, loser, models.ScopeAPIRead, time.Now().Add(time.Hour), false)

	tests := []struct {
		name, path, token string
		want              int
		wantFlow          string
	}{
		{"web session, normal route", "/api/auth/seasons", webJWT(models.FirstPartyClientID), http.StatusForbidden, FlowDebt},
		{"legacy web session, normal route", "/api/auth/seasons", webJWT(""), http.StatusForbidden, FlowDebt},
		{"web session, admin route", "/api/admin/users", webJWT(models.FirstPartyClientID), http.StatusForbidden, FlowDebt},
		{"web session, allowlisted route", "/api/auth/debts/" + uuid.NewString(), webJWT(models.FirstPartyClientID), http.StatusOK, ""},
		{"third-party OAuth client", "/api/auth/seasons", webJWT("mcp-client"), http.StatusOK, ""},
		{"personal access token", "/api/auth/seasons", pat, http.StatusOK, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := send(router, "GET", test.path, test.token, "")
			if recorder.Code != test.want {
				t.Fatalf("status = %d, want %d; body %s", recorder.Code, test.want, recorder.Body)
			}
			if test.wantFlow != "" {
				if got := pendingFlowOf(t, recorder.Body.Bytes()); got != test.wantFlow {
					t.Errorf("pending_flow = %q, want %q", got, test.wantFlow)
				}
			}
		})
	}

	if flow, err := PendingFlowFor("Bearer " + webJWT(models.FirstPartyClientID)); err != nil || flow != FlowDebt {
		t.Errorf("PendingFlowFor(web) = %q, %v; want debt", flow, err)
	}
	if flow, err := PendingFlowFor("Bearer " + pat); err != nil || flow != "" {
		t.Errorf("PendingFlowFor(PAT) = %q, %v; want none", flow, err)
	}
	if _, err := PendingFlowFor("Bearer junk"); err == nil {
		t.Error("PendingFlowFor accepted a junk token")
	}
}

// Verify outranks every other flow, keeps its old error text (older clients match on it)
// and applies to every token type.
func TestVerifyOutranksTakeovers(t *testing.T) {
	withAuthDB(t)
	router := flowRouter()
	files.ConfigFile.SMTPEnabled = true

	user := makeAuthUser(t, "unverified@flow.test", authUser{enabled: true, verified: false})
	seedUnchosenDebt(t, user.ID)

	for name, token := range map[string]string{
		"web session": jwtFor(t, user, auth.ScopeForUser(false)),
		"PAT":         patFor(t, user, models.ScopeAPIRead, time.Now().Add(time.Hour), false),
	} {
		recorder := send(router, "GET", "/api/auth/debts/"+uuid.NewString(), token, "")
		if recorder.Code != http.StatusForbidden || pendingFlowOf(t, recorder.Body.Bytes()) != FlowVerify {
			t.Errorf("%s: %d %s, want 403 pending_flow verify", name, recorder.Code, recorder.Body)
		}
		var decoded map[string]any
		_ = json.Unmarshal(recorder.Body.Bytes(), &decoded)
		if decoded["error"] != "you must verify your account" {
			t.Errorf("%s: error = %v, want the stable verify text", name, decoded["error"])
		}
	}
}

func TestFlowFailsClosedWithoutADatabase(t *testing.T) {
	withAuthDB(t)
	user := makeAuthUser(t, "closed@flow.test", authUser{enabled: true, verified: true})
	if _, err := pendingTakeover(&user); err != nil {
		t.Fatalf("pendingTakeover: %v", err)
	}
	sqlDB, _ := database.Instance.DB()
	_ = sqlDB.Close()
	if _, err := pendingTakeover(&user); err == nil {
		t.Error("pendingTakeover succeeded without a database")
	}
}

// Onboarding outranks a debt (a new member can't have one yet, but the order is the rule),
// locks web sessions only, and lifts once onboarded_at is set.
func TestOnboardingTakeover(t *testing.T) {
	withAuthDB(t)
	router := flowRouter()
	router.GET("/api/auth/onboarding", Auth(false), func(context *gin.Context) { context.String(http.StatusOK, "ok") })

	user := makeAuthUser(t, "new@flow.test", authUser{enabled: true, verified: true})
	database.Instance.Model(&models.User{}).Where("id = ?", user.ID).Update("onboarded_at", nil)
	seedUnchosenDebt(t, user.ID)

	web := jwtFor(t, user, auth.ScopeForUser(false))
	webSession, _, _ := auth.GenerateAccessToken(user.ID, false, auth.ScopeForUser(false), models.FirstPartyClientID)
	pat := patFor(t, user, models.ScopeAPIRead, time.Now().Add(time.Hour), false)

	recorder := send(router, "GET", "/api/auth/seasons", webSession, "")
	if recorder.Code != http.StatusForbidden || pendingFlowOf(t, recorder.Body.Bytes()) != FlowOnboarding {
		t.Errorf("web session: %d %s, want 403 pending_flow onboarding", recorder.Code, recorder.Body)
	}
	if got := send(router, "GET", "/api/auth/onboarding", webSession, "").Code; got != http.StatusOK {
		t.Errorf("allowlisted onboarding route: %d, want 200", got)
	}
	// jwtFor mints for a third-party client ("test"), which is exempt; so is a PAT.
	if got := send(router, "GET", "/api/auth/seasons", web, "").Code; got != http.StatusOK {
		t.Errorf("third-party client: %d, want 200", got)
	}
	if got := send(router, "GET", "/api/auth/seasons", pat, "").Code; got != http.StatusOK {
		t.Errorf("PAT: %d, want 200", got)
	}

	// Onboarded, the debt is next in line.
	database.Instance.Model(&models.User{}).Where("id = ?", user.ID).Update("onboarded_at", time.Now())
	if flow, err := PendingFlowFor("Bearer " + webSession); err != nil || flow != FlowDebt {
		t.Errorf("after onboarding: %q, %v; want debt", flow, err)
	}
}

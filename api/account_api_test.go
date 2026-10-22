package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/grouter/grouter/config"
	"github.com/grouter/grouter/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestManagementApiKeyScope(t *testing.T) {
	dsn := os.Getenv("GROUTER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set GROUTER_TEST_DATABASE_URL for PostgreSQL integration coverage")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	schema := fmt.Sprintf("account_api_test_%d", time.Now().UnixNano())
	if err := db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	scoped, err := gorm.Open(postgres.Open(dsn+" search_path="+schema), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	scopedSQL, _ := scoped.DB()
	defer scopedSQL.Close()
	oldDB, oldConfig := model.DB, config.C
	model.DB = scoped
	config.C.Admin.Token = "integration-admin-secret"
	config.C.Security.EncryptionKey = "integration-encryption-secret"
	t.Cleanup(func() { model.DB = oldDB; config.C = oldConfig })
	if err := scoped.AutoMigrate(&model.UserGroup{}, &model.UserGroupModel{}, &model.User{}, &model.UserSession{}, &model.Wallet{}, &model.ApiKey{}, &model.WalletTransaction{}, &model.CallLog{}, &model.RedemptionCode{}, &model.Setting{}); err != nil {
		t.Fatal(err)
	}
	router := SetupRouter()
	call := func(method, path, body, bearer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+bearer)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	check := func(w *httptest.ResponseRecorder, want int) {
		t.Helper()
		if w.Code != want {
			t.Fatalf("status %d, want %d: %s", w.Code, want, w.Body.String())
		}
	}
	var created struct {
		Data struct {
			ID    int    `json:"id"`
			Key   string `json:"key"`
			Scope string `json:"scope"`
		} `json:"data"`
	}
	decode := func(w *httptest.ResponseRecorder) {
		t.Helper()
		if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
			t.Fatal(err)
		}
	}

	w := call("POST", "/api/admin/users", `{"username":"alice","password":"test-password"}`, "integration-admin-secret")
	check(w, 201)
	decode(w)
	userID := created.Data.ID
	check(call("POST", fmt.Sprintf("/api/admin/users/%d/apikeys", userID), `{"name":"ops","scope":"root"}`, "integration-admin-secret"), 400)
	w = call("POST", fmt.Sprintf("/api/admin/users/%d/apikeys", userID), `{"name":"ops","scope":"management"}`, "integration-admin-secret")
	check(w, 201)
	decode(w)
	management := created.Data.Key
	if created.Data.Scope != model.ApiKeyScopeManagement {
		t.Fatalf("scope %q, want management", created.Data.Scope)
	}

	// a management key runs the account API, even at zero balance
	check(call("GET", "/api/wallet", "", management), 200)
	check(call("GET", "/api/logs", "", management), 200)
	w = call("POST", "/api/apikeys", `{"name":"app"}`, management)
	check(w, 200)
	decode(w)
	inference := created.Data.Key
	if created.Data.Scope != model.ApiKeyScopeInference {
		t.Fatalf("default scope %q, want inference", created.Data.Scope)
	}
	check(call("GET", "/api/apikeys", "", management), 200)

	// but cannot call models, sign in as a session, or reach admin endpoints
	check(call("POST", "/api/v1/chat/completions", `{"model":"x","messages":[]}`, management), 403)
	check(call("GET", "/api/auth/me", "", management), 401)
	check(call("GET", "/api/providers", "", management), 401)

	// and an inference key cannot use the account API
	check(call("GET", "/api/wallet", "", inference), 403)
	check(call("POST", "/api/apikeys", `{"name":"escalate"}`, inference), 403)
	check(call("GET", "/api/wallet", "", "sk-not-a-real-key"), 401)
}

package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/config"
	"github.com/grouter/grouter/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestAdminTokenAuthentication(t *testing.T) {
	old := config.C
	t.Cleanup(func() { config.C = old })
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		configured, header string
		want               int
	}{
		{"", "", 401}, {"", "Bearer token", 401}, {"secret", "", 401},
		{"secret", "secret", 401}, {"secret", "Bearer wrong", 401},
		{"secret", "Bearer sk-product-key", 401}, {"secret", "Bearer gr-session-test", 401},
		{"secret", "Bearer secret extra", 401}, {"secret", "Bearer secret", 204}, {"secret", "bearer secret", 204},
	} {
		config.C.Admin.Token = tc.configured
		r := gin.New()
		r.GET("/test", AdminTokenAuth(), func(c *gin.Context) { c.Status(204) })
		req := httptest.NewRequest("GET", "/test", nil)
		req.Header.Set("Authorization", tc.header)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatalf("authentication status %d, want %d", w.Code, tc.want)
		}
	}
}

// Use a dedicated PostgreSQL database; each run has an isolated schema.
func TestAdminManagementIntegration(t *testing.T) {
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
	schema := fmt.Sprintf("admin_test_%d", time.Now().UnixNano())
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
	if err := scoped.AutoMigrate(&model.UserGroup{}, &model.UserGroupModel{}, &model.User{}, &model.UserSession{}, &model.Wallet{}, &model.ApiKey{}, &model.WalletTransaction{}, &model.CallLog{}, &model.Setting{}, &model.Provider{}, &model.ProviderModel{}, &model.ModelRoute{}, &model.ModelRouteMember{}); err != nil {
		t.Fatal(err)
	}
	router := SetupRouter()
	call := func(method, path, body, key string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer integration-admin-secret")
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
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
	w := call("POST", "/api/admin/users", `{"username":"alice","password":"test-password"}`, "")
	check(w, 201)
	var user struct {
		Data model.User `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &user); err != nil {
		t.Fatal(err)
	}
	id := user.Data.ID
	if user.Data.CreatedVia != model.UserCreatedViaAPI || user.Data.CreatedByApiKeyID != nil {
		t.Fatalf("static-token user origin: %+v", user.Data)
	}
	lookup := call("GET", "/api/admin/users?username=alice", "", "")
	check(lookup, 200)
	var found struct {
		Data []model.User `json:"data"`
	}
	if err := json.Unmarshal(lookup.Body.Bytes(), &found); err != nil {
		t.Fatal(err)
	}
	if len(found.Data) != 1 || found.Data[0].ID != id {
		t.Fatal("exact username lookup did not return the matching user")
	}

	if id <= 0 || user.Data.IsAdmin || strings.Contains(w.Body.String(), "test-password") {
		t.Fatal("invalid created user")
	}
	check(call("POST", "/api/admin/users", `{"username":"alice","password":"test-password"}`, ""), 409)
	w = call("POST", "/api/admin/users", `{"username":"bob","password":"test-password"}`, "")
	check(w, 201)
	var otherUser struct {
		Data model.User `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &otherUser); err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/api/admin/users/%d", id)
	check(call("POST", "/api/admin/users/999999/apikeys", `{"name":"missing"}`, ""), 404)
	check(call("POST", base+"/apikeys", `{"name":"bad","key":"weak"}`, ""), 400)
	check(call("POST", base+"/apikeys", `{"name":"legacy","key":"sk_`+strings.Repeat("z", 43)+`"}`, ""), 201)
	customKey := "sk-" + strings.Repeat("a", 48)
	w = call("POST", base+"/apikeys", `{"name":"imported","key":"`+customKey+`"}`, "")
	check(w, 201)
	var key struct {
		Data model.ApiKey `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &key)
	if key.Data.UserID != id || key.Data.Key != customKey {
		t.Fatal("wrong key owner or value")
	}
	check(call("POST", base+"/apikeys", `{"name":"duplicate","key":"`+customKey+`"}`, ""), 409)
	check(call("POST", base+"/apikeys", `{"name":"generated"}`, ""), 201)
	// Concurrent imports across different owners must produce exactly one key.
	importCodes := make(chan int, 6)
	var imports sync.WaitGroup
	for i := 0; i < 6; i++ {
		imports.Add(1)
		go func(i int) {
			defer imports.Done()
			owner := id
			if i%2 == 1 {
				owner = otherUser.Data.ID
			}
			path := fmt.Sprintf("/api/admin/users/%d/apikeys", owner)
			importCodes <- call("POST", path, `{"name":"concurrent","key":"sk-`+strings.Repeat("b", 48)+`"}`, "").Code
		}(i)
	}
	imports.Wait()
	close(importCodes)
	created := 0
	for code := range importCodes {
		if code == 201 {
			created++
		} else if code != 409 {
			t.Fatalf("concurrent key import returned %d", code)
		}
	}
	if created != 1 {
		t.Fatalf("same key imported %d times", created)
	}

	check(call("GET", base+"/apikeys", "", ""), 200)
	keyPath := fmt.Sprintf("%s/apikeys/%d", base, key.Data.ID)
	check(call("PUT", keyPath, `{"status":0,"limit_micro_usd":123,"clear_expiration":true}`, ""), 200)
	if _, err := model.AuthenticateApiKey(customKey); err == nil {
		t.Fatal("disabled key authenticated")
	}
	check(call("PUT", keyPath, `{"status":1}`, ""), 200)
	check(call("PUT", keyPath, `{"status":2}`, ""), 400)
	check(call("DELETE", fmt.Sprintf("/api/admin/users/%d/apikeys/%d", otherUser.Data.ID, key.Data.ID), "", ""), 404)
	check(call("POST", base+"/credit", `{"amount_micro_usd":1000000}`, ""), 400)
	check(call("POST", base+"/credit", `{"amount_micro_usd":-1}`, "invalid"), 400)
	var wg sync.WaitGroup
	codes := make(chan int, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes <- call("POST", base+"/credit", `{"amount_micro_usd":1000000,"note":"order-1"}`, "order-1").Code
		}()
	}
	wg.Wait()
	close(codes)
	for code := range codes {
		if code != 200 {
			t.Fatalf("concurrent credit returned %d", code)
		}
	}
	wallet, err := model.GetWalletByUserID(id)
	if err != nil || wallet.BalanceMicroUSD != 1000000 {
		t.Fatalf("duplicate credit or error: %+v %v", wallet, err)
	}
	var count int64
	scoped.Model(&model.WalletTransaction{}).Where("user_id = ?", id).Count(&count)
	if count != 1 {
		t.Fatalf("ledger entries = %d", count)
	}
	check(call("POST", base+"/credit", `{"amount_micro_usd":2000000,"note":"order-1"}`, "order-1"), 409)
	check(call("POST", base+"/credit", `{"amount_micro_usd":1000000,"note":"different"}`, "order-1"), 409)
	check(call("POST", base+"/credit", fmt.Sprintf(`{"amount_micro_usd":%d}`, int64(math.MaxInt64)), "overflow"), 400)
	check(call("GET", base+"/wallet", "", ""), 200)
	// Different request IDs add independently without lost updates.
	codes = make(chan int, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes <- call("POST", base+"/credit", `{"amount_micro_usd":1}`, fmt.Sprintf("order-%d", i+10)).Code
		}(i)
	}
	wg.Wait()
	close(codes)
	for code := range codes {
		if code != 200 {
			t.Fatalf("independent credit returned %d", code)
		}
	}
	wallet, _ = model.GetWalletByUserID(id)
	if wallet.BalanceMicroUSD != 1000008 {
		t.Fatalf("lost update: %d", wallet.BalanceMicroUSD)
	}
	// A ledger failure must roll the balance back.
	scoped.Exec("ALTER TABLE wallet_transactions ADD CONSTRAINT reject_test_note CHECK (note <> 'fail-ledger')")
	check(call("POST", base+"/credit", `{"amount_micro_usd":5,"note":"fail-ledger"}`, "rollback"), 500)
	wallet, _ = model.GetWalletByUserID(id)
	if wallet.BalanceMicroUSD != 1000008 {
		t.Fatal("partial credit committed")
	}

	scoped.Exec("ALTER TABLE wallet_transactions DROP CONSTRAINT reject_test_note")
	check(call("POST", base+"/credit", `{"amount_micro_usd":5,"note":"fail-ledger"}`, "rollback"), 200)
	wallet, _ = model.GetWalletByUserID(id)
	if wallet.BalanceMicroUSD != 1000013 {
		t.Fatal("failed transaction consumed its idempotency key")
	}

	// Reading and updating the user
	check(call("GET", base, "", ""), 200)
	check(call("PATCH", base, `{}`, ""), 400)
	check(call("PATCH", base, `{"status":5}`, ""), 400)
	check(call("PATCH", base, `{"user_group_id":999999}`, ""), 400)
	group := &model.UserGroup{Name: "vip", MarkupBPS: 15000}
	if err := model.SaveUserGroup(group, nil); err != nil {
		t.Fatal(err)
	}
	w = call("PATCH", base, fmt.Sprintf(`{"user_group_id":%d}`, group.ID), "")
	check(w, 200)
	var updated struct {
		Data model.User `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &updated)
	if updated.Data.UserGroupID == nil || *updated.Data.UserGroupID != group.ID {
		t.Fatalf("group not updated: %s", w.Body.String())
	}
	// Disabling a user stops their API keys; enabling restores them
	check(call("PATCH", base, `{"status":0}`, ""), 200)
	if _, err := model.AuthenticateApiKey(customKey); err == nil {
		t.Fatal("a disabled user's key authenticated")
	}
	check(call("PATCH", base, `{"status":1}`, ""), 200)
	if _, err := model.AuthenticateApiKey(customKey); err != nil {
		t.Fatalf("re-enabled user's key rejected: %v", err)
	}

	// Logs, usage and the model catalog, scoped to the user
	entry := &model.CallLog{ApiKeyID: key.Data.ID, Model: "chat-model", Status: "success", PromptTokens: 10, CompletionTokens: 4, ChargedMicroUSD: 7}
	if err := scoped.Create(entry).Error; err != nil {
		t.Fatal(err)
	}
	w = call("GET", base+"/logs?limit=500", "", "")
	check(w, 200)
	var logs struct {
		Data  []model.CallLog `json:"data"`
		Total int64           `json:"total"`
	}
	json.Unmarshal(w.Body.Bytes(), &logs)
	if logs.Total != 1 || len(logs.Data) != 1 || logs.Data[0].ID != entry.ID {
		t.Fatalf("unexpected user logs: %s", w.Body.String())
	}
	for query, want := range map[string]int64{
		"model=chat-model": 1, "model=other": 0,
		fmt.Sprintf("api_key_id=%d", key.Data.ID): 1, "api_key_id=999999": 0,
		"since=2000-01-01T00:00:00Z": 1, "until=2000-01-01T00:00:00Z": 0,
	} {
		w = call("GET", base+"/logs?"+query, "", "")
		check(w, 200)
		json.Unmarshal(w.Body.Bytes(), &logs)
		if logs.Total != want {
			t.Fatalf("logs?%s total = %d, want %d", query, logs.Total, want)
		}
	}
	check(call("GET", base+"/logs?since=yesterday", "", ""), 400)
	facets, err := model.GetCallLogFacets(id)
	if err != nil || len(facets.Models) != 1 || facets.Models[0] != "chat-model" || len(facets.ApiKeys) != 1 || facets.ApiKeys[0].ID != key.Data.ID {
		t.Fatalf("facets = %+v, %v", facets, err)
	}
	check(call("GET", fmt.Sprintf("%s/logs/%d", base, entry.ID), "", ""), 200)
	check(call("GET", fmt.Sprintf("/api/admin/users/%d/logs/%d", otherUser.Data.ID, entry.ID), "", ""), 404)
	w = call("GET", base+"/usage?days=7", "", "")
	check(w, 200)
	var usage struct {
		Data struct {
			Requests        int64              `json:"requests"`
			ChargedMicroUSD int64              `json:"charged_micro_usd"`
			Models          []model.ModelUsage `json:"models"`
		} `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &usage)
	if usage.Data.Requests != 1 || usage.Data.ChargedMicroUSD != 7 || len(usage.Data.Models) != 1 || usage.Data.Models[0].PromptTokens != 10 {
		t.Fatalf("unexpected usage: %s", w.Body.String())
	}
	check(call("GET", base+"/models", "", ""), 200)

	// Admin-scope keys open the management API for active administrators only
	check(call("POST", base+"/apikeys", `{"name":"escalate","scope":"admin"}`, ""), 400)
	withKey := func(path, key string) int {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w.Code
	}
	adminUser, err := model.CreateUser("ops", "test-password", nil)
	if err != nil {
		t.Fatal(err)
	}
	scoped.Model(adminUser).Update("is_admin", true)
	adminKey := &model.ApiKey{UserID: adminUser.ID, Name: "shipany", Key: model.GenerateApiKey(), Scope: model.ApiKeyScopeAdmin}
	inferenceKey := &model.ApiKey{UserID: adminUser.ID, Name: "calls", Key: model.GenerateApiKey(), Scope: model.ApiKeyScopeInference}
	for _, k := range []*model.ApiKey{adminKey, inferenceKey} {
		if err := model.CreateApiKey(k); err != nil {
			t.Fatal(err)
		}
	}
	if got := withKey("/api/admin/users", adminKey.Key); got != 200 {
		t.Fatalf("admin key rejected: %d", got)
	}
	req := httptest.NewRequest("POST", "/api/admin/users", bytes.NewBufferString(`{"username":"from-site","password":"test-password"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+adminKey.Key)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	check(w, 201)
	var fromSite struct {
		Data model.User `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &fromSite)
	if fromSite.Data.CreatedVia != model.UserCreatedViaAPI || fromSite.Data.CreatedByApiKeyID == nil || *fromSite.Data.CreatedByApiKeyID != adminKey.ID ||
		fromSite.Data.CreatedByUserID == nil || *fromSite.Data.CreatedByUserID != adminUser.ID {
		t.Fatalf("admin-key user origin: %+v", fromSite.Data)
	}
	listed, err := model.ListUsers()
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range listed {
		if u.ID == fromSite.Data.ID && (u.CreatedByUsername != "ops" || u.CreatedByApiKeyName != "shipany") {
			t.Fatalf("listed origin names: %+v", u)
		}
	}
	if got := withKey("/api/admin/users", inferenceKey.Key); got != 401 {
		t.Fatalf("inference key reached the management API: %d", got)
	}
	if _, err := model.ValidateApiKey(adminKey.Key); err == nil {
		t.Fatal("an admin key must not call models")
	}
	scoped.Model(adminUser).Update("is_admin", false)
	if got := withKey("/api/admin/users", adminKey.Key); got != 401 {
		t.Fatalf("a demoted owner's admin key still works: %d", got)
	}

	// The management API never creates administrators, and the last
	// administrator cannot be demoted
	check(call("POST", "/api/admin/users", `{"username":"sneaky","password":"test-password","is_admin":true}`, ""), 403)
	if err := model.SetUserAdmin(adminUser.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := model.SetUserAdmin(adminUser.ID, false); !errors.Is(err, model.ErrLastAdmin) {
		t.Fatalf("demoting the last administrator: %v", err)
	}
	if err := model.SetUserAdmin(id, true); err != nil {
		t.Fatal(err)
	}
	if err := model.SetUserAdmin(adminUser.ID, false); err != nil {
		t.Fatalf("demoting one of two administrators: %v", err)
	}

	check(call("DELETE", keyPath, "", ""), http.StatusNoContent)
	if _, err := model.AuthenticateApiKey(customKey); err == nil {
		t.Fatal("deleted key authenticated")
	}
}

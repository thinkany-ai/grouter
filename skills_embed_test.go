package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestEmbeddedSkillIsServed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	serveIntegrationSkills(router)

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/skills/grouter/SKILL.md", nil)
	router.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "name: grouter") {
		t.Fatalf("unexpected skill body: %q", recorder.Body.String())
	}
}

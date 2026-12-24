package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestHalfATLSConfigurationIsRefused(t *testing.T) {
	a := New("token")
	assert.NoError(t, a.checkTLS())
	a.TLSCert = "/cert.pem"
	assert.Error(t, a.checkTLS())
	a.TLSKey = "/key.pem"
	assert.NoError(t, a.checkTLS())
	a.TLSCert = ""
	assert.Error(t, a.checkTLS())
}

func TestSecurityHeaders(t *testing.T) {
	handler := securityHeaders(http.NotFoundHandler())

	page := httptest.NewRecorder()
	handler.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.Contains(t, page.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'")
	assert.Equal(t, "DENY", page.Header().Get("X-Frame-Options"))
	assert.Equal(t, "no-store", page.Header().Get("Cache-Control"))

	static := httptest.NewRecorder()
	handler.ServeHTTP(static, httptest.NewRequest(http.MethodGet, "/static/app.js", nil))
	assert.Empty(t, static.Header().Get("Cache-Control"))
}

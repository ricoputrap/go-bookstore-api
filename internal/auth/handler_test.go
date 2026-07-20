package auth_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/ricoputrapradana/go-rest-gin/internal/auth"
)

// newTestRouter wires the auth endpoints plus one protected probe route,
// so middleware behavior is tested exactly as other modules will use it.
func newTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	svc, _, _ := newService()

	r := gin.New()
	api := r.Group("/api/v1")
	auth.RegisterRoutes(api, svc)
	api.GET("/protected", auth.RequireAuth(svc), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"user_id": auth.UserID(c)})
	})
	return r
}

func do(t *testing.T, r *gin.Engine, method, path, body, bearer string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func registerAndLogin(t *testing.T, r *gin.Engine) (accessToken, refreshToken string) {
	t.Helper()
	w := do(t, r, http.MethodPost, "/api/v1/auth/register",
		`{"username":"alice","password":"s3cret-password"}`, "")
	if w.Code != http.StatusCreated {
		t.Fatalf("register = %d: %s", w.Code, w.Body.String())
	}
	w = do(t, r, http.MethodPost, "/api/v1/auth/login",
		`{"username":"alice","password":"s3cret-password"}`, "")
	if w.Code != http.StatusOK {
		t.Fatalf("login = %d: %s", w.Code, w.Body.String())
	}
	var body struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("login response: %v", err)
	}
	return body.AccessToken, body.RefreshToken
}

func TestPOSTRegister_Valid_Returns201WithoutPasswordEcho(t *testing.T) {
	r := newTestRouter(t)

	w := do(t, r, http.MethodPost, "/api/v1/auth/register",
		`{"username":"alice","password":"s3cret-password"}`, "")

	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "s3cret") || strings.Contains(w.Body.String(), "hash") {
		t.Errorf("response must not echo password or hash: %s", w.Body.String())
	}
}

func TestPOSTRegister_DuplicateUsername_Returns409(t *testing.T) {
	r := newTestRouter(t)
	body := `{"username":"alice","password":"s3cret-password"}`
	do(t, r, http.MethodPost, "/api/v1/auth/register", body, "")

	w := do(t, r, http.MethodPost, "/api/v1/auth/register", body, "")

	if w.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", w.Code)
	}
}

func TestPOSTLogin_WrongPassword_Returns401(t *testing.T) {
	r := newTestRouter(t)
	do(t, r, http.MethodPost, "/api/v1/auth/register",
		`{"username":"alice","password":"s3cret-password"}`, "")

	w := do(t, r, http.MethodPost, "/api/v1/auth/login",
		`{"username":"alice","password":"wrong"}`, "")

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
}

func TestProtectedRoute_RequiresValidBearerToken(t *testing.T) {
	r := newTestRouter(t)
	access, _ := registerAndLogin(t, r)

	cases := []struct {
		name   string
		bearer string
		want   int
	}{
		{"no token", "", http.StatusUnauthorized},
		{"garbage token", "not-a-jwt", http.StatusUnauthorized},
		{"valid token", access, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := do(t, r, http.MethodGet, "/api/v1/protected", "", tc.bearer)
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d; body: %s", w.Code, tc.want, w.Body.String())
			}
		})
	}
}

func TestPOSTRefresh_RotatesTokens(t *testing.T) {
	r := newTestRouter(t)
	_, refresh := registerAndLogin(t, r)

	w := do(t, r, http.MethodPost, "/api/v1/auth/refresh",
		fmt.Sprintf(`{"refresh_token":%q}`, refresh), "")
	if w.Code != http.StatusOK {
		t.Fatalf("refresh = %d: %s", w.Code, w.Body.String())
	}

	// The used token is dead now.
	w = do(t, r, http.MethodPost, "/api/v1/auth/refresh",
		fmt.Sprintf(`{"refresh_token":%q}`, refresh), "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("reused refresh = %d, want 401", w.Code)
	}
}

func TestPOSTLogout_Returns204AndKillsSession(t *testing.T) {
	r := newTestRouter(t)
	_, refresh := registerAndLogin(t, r)

	w := do(t, r, http.MethodPost, "/api/v1/auth/logout",
		fmt.Sprintf(`{"refresh_token":%q}`, refresh), "")
	if w.Code != http.StatusNoContent {
		t.Fatalf("logout = %d, want 204", w.Code)
	}

	w = do(t, r, http.MethodPost, "/api/v1/auth/refresh",
		fmt.Sprintf(`{"refresh_token":%q}`, refresh), "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("refresh after logout = %d, want 401", w.Code)
	}
}

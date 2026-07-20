package auth

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// userIDKey is where the middleware stores the authenticated user's ID in
// the gin context. Unexported: access goes through UserID().
const userIDKey = "auth.user_id"

// RequireAuth returns middleware that rejects requests lacking a valid
// Bearer access token. Verification is stateless (signature + expiry), so
// this adds no database call to protected requests.
func RequireAuth(svc *Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		token, ok := strings.CutPrefix(header, "Bearer ")
		if !ok || token == "" {
			abortUnauthorized(c, "missing bearer token")
			return
		}

		userID, err := svc.VerifyAccess(token)
		if err != nil {
			abortUnauthorized(c, ErrInvalidToken.Error())
			return
		}

		c.Set(userIDKey, userID)
		c.Next()
	}
}

// UserID returns the authenticated user's ID set by RequireAuth. It is
// empty on unprotected routes.
func UserID(c *gin.Context) string {
	return c.GetString(userIDKey)
}

func abortUnauthorized(c *gin.Context, msg string) {
	// WWW-Authenticate tells well-behaved clients how to authenticate
	// (RFC 6750 for Bearer tokens).
	c.Header("WWW-Authenticate", `Bearer realm="api"`)
	c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": msg})
}

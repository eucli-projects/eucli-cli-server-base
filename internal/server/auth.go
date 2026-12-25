package server

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

const bearerPrefix = "Bearer "

// VerifyBearerHeader performs constant-time validation of an Authorization Bearer header.
func VerifyBearerHeader(expectedKey, authHeader string) bool {
	if expectedKey == "" || !strings.HasPrefix(authHeader, bearerPrefix) {
		return false
	}
	provided := authHeader[len(bearerPrefix):]
	if len(provided) != len(expectedKey) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(expectedKey)) == 1
}

func requireBearer(expectedKey string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !VerifyBearerHeader(expectedKey, r.Header.Get("Authorization")) {
			writeJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "缺少有效 Bearer 鉴权密钥")
			return
		}
		next.ServeHTTP(w, r)
	})
}

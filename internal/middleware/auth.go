package middleware

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/luqmanul/principal-payment-adapter/internal/domain"
	"github.com/luqmanul/principal-payment-adapter/internal/repositories"
)

type contextKey string

const outletContextKey contextKey = "authenticated_outlet"

// OutletFromContext retrieves the authenticated Outlet from the request context.
func OutletFromContext(ctx context.Context) (*domain.Outlet, bool) {
	o, ok := ctx.Value(outletContextKey).(*domain.Outlet)
	return o, ok
}

// BearerAuth validates the Authorization: Bearer <token> header against the outlets table.
func BearerAuth(outletRepo repositories.OutletRepository) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				writeUnauthorized(w)
				return
			}

			parts := strings.SplitN(authHeader, " ", 2)
			if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || strings.TrimSpace(parts[1]) == "" {
				writeUnauthorized(w)
				return
			}

			token := strings.TrimSpace(parts[1])
			outlet, err := outletRepo.GetByToken(r.Context(), token)
			if err != nil {
				writeUnauthorized(w)
				return
			}

			ctx := context.WithValue(r.Context(), outletContextKey, outlet)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func writeUnauthorized(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{
			"code":    domain.ErrUnauthorized.Code,
			"message": domain.ErrUnauthorized.Message,
		},
	})
}

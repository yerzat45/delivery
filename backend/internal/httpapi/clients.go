package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/yerzat45/delivery/backend/internal/auth"
)

// clientsAPI — список клиентов для диспетчера. Заказы клиента — GET /api/orders?client_id=.
type clientsAPI struct {
	auth *auth.Service
}

func (a *clientsAPI) list(w http.ResponseWriter, r *http.Request) {
	list, err := a.auth.Clients(r.Context())
	if err != nil {
		slog.Error("list clients", "err", err)
		writeError(w, http.StatusInternalServerError, "Внутренняя ошибка, попробуйте позже", nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

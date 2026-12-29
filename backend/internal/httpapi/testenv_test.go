package httpapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yerzat45/delivery/backend/internal/auth"
	"github.com/yerzat45/delivery/backend/internal/db"
)

// testEnv — настоящая БД (TEST_DATABASE_URL), сервис входа и диспетчер с токеном.
type testEnv struct {
	t     *testing.T
	pool  *pgxpool.Pool
	auth  *auth.Service
	token string // токен диспетчера
}

const testSecret = "test-secret-test-secret-test-secret!"

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	svc, err := auth.NewService(pool, []byte(testSecret), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	login := fmt.Sprintf("test-dispatcher-%d", time.Now().UnixNano())
	if _, err := svc.EnsureDispatcher(ctx, login, "dispatcher-password", "Тест"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM users WHERE login = $1`, login) })
	_, token, _, err := svc.Login(ctx, login, "dispatcher-password")
	if err != nil {
		t.Fatal(err)
	}
	return &testEnv{t: t, pool: pool, auth: svc, token: token}
}

func (e *testEnv) router(d Deps) http.Handler {
	d.Auth = e.auth
	return NewRouter(e.pool, d)
}

// req — запрос от имени диспетчера.
func (e *testEnv) req(method, path string, body io.Reader) *http.Request {
	return withToken(httptest.NewRequest(method, path, body), e.token)
}

func withToken(r *http.Request, token string) *http.Request {
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return r
}

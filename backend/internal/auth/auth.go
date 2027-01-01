// Package auth — вход по логину и паролю, JWT и проверка ролей.
//
// Токен — JWT HS256 с id пользователя и ролью. На каждом запросе пользователь заново читается
// из БД, поэтому отключённый курьер или пользователь теряет доступ сразу, а не когда истечёт токен.
package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

const (
	RoleDispatcher = "dispatcher"
	RoleCourier    = "courier"
	RoleClient     = "client"

	// MinPasswordLen — минимальная длина пароля.
	MinPasswordLen = 8
	bcryptCost     = 12
)

var (
	ErrInvalidCredentials = errors.New("invalid login or password")
	ErrUnauthorized       = errors.New("unauthorized")
	ErrWeakPassword       = errors.New("password is too short")
	ErrLoginTaken         = errors.New("login is already used")
	ErrCourierNotFound    = errors.New("courier not found")
	ErrInvalidPhone       = errors.New("invalid phone")
)

// User — вошедший пользователь.
type User struct {
	ID        int64  `json:"id"`
	Login     string `json:"login"`
	Role      string `json:"role"`
	FullName  string `json:"full_name"`
	CourierID *int64 `json:"courier_id"`
}

type Service struct {
	pool   *pgxpool.Pool
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

// NewService: secret — ключ подписи JWT (не короче 32 байт), ttl — срок жизни токена.
func NewService(pool *pgxpool.Pool, secret []byte, ttl time.Duration) (*Service, error) {
	if len(secret) < 32 {
		return nil, errors.New("JWT secret must be at least 32 bytes")
	}
	if ttl <= 0 {
		ttl = 12 * time.Hour
	}
	return &Service{pool: pool, secret: secret, ttl: ttl, now: time.Now}, nil
}

func HashPassword(password string) (string, error) {
	if utf8.RuneCountInString(password) < MinPasswordLen {
		return "", ErrWeakPassword
	}
	if len(password) > 72 { // предел bcrypt
		return "", errors.New("password is too long")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	return string(h), err
}

// dummyHash сравнивается, когда логина нет, чтобы время ответа не выдавало существующие логины.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("dummy-password-for-timing"), bcryptCost)

// activeUserSQL — пользователь, который может войти: включён сам и, для курьера, включён его курьер.
const activeUserSQL = `SELECT u.id, u.login, u.role, COALESCE(c.full_name, u.full_name), u.courier_id, u.password_hash
	FROM users u LEFT JOIN couriers c ON c.id = u.courier_id
	WHERE u.is_active AND (u.role <> 'courier' OR c.is_active)`

func scanUser(row pgx.Row) (User, string, error) {
	var u User
	var hash string
	err := row.Scan(&u.ID, &u.Login, &u.Role, &u.FullName, &u.CourierID, &hash)
	return u, hash, err
}

// Login проверяет логин и пароль и выдаёт токен. Курьер входит по телефону (users.login) или по логину
// (couriers.login); если логин курьера совпал с чьим-то users.login, выигрывает users.login.
func (s *Service) Login(ctx context.Context, login, password string) (User, string, time.Time, error) {
	login = NormalizeLogin(login)
	u, hash, err := scanUser(s.pool.QueryRow(ctx, activeUserSQL+` AND (u.login = $1 OR c.login = $1)
		ORDER BY (u.login = $1) DESC LIMIT 1`, login))
	if errors.Is(err, pgx.ErrNoRows) {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return User{}, "", time.Time{}, ErrInvalidCredentials
	}
	if err != nil {
		return User{}, "", time.Time{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return User{}, "", time.Time{}, ErrInvalidCredentials
	}
	token, exp, err := s.Issue(u)
	return u, token, exp, err
}

type claims struct {
	Role string `json:"role"`
	jwt.RegisteredClaims
}

// Issue выдаёт токен пользователю.
func (s *Service) Issue(u User) (string, time.Time, error) {
	now := s.now()
	exp := now.Add(s.ttl)
	t := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		Role: u.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   strconv.FormatInt(u.ID, 10),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
			Issuer:    "tms",
		},
	})
	signed, err := t.SignedString(s.secret)
	return signed, exp, err
}

// Verify проверяет токен и возвращает действующего пользователя из БД.
func (s *Service) Verify(ctx context.Context, token string) (User, error) {
	var c claims
	_, err := jwt.ParseWithClaims(token, &c, func(*jwt.Token) (any, error) { return s.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer("tms"),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(s.now),
	)
	if err != nil {
		return User{}, ErrUnauthorized
	}
	id, err := strconv.ParseInt(c.Subject, 10, 64)
	if err != nil {
		return User{}, ErrUnauthorized
	}
	u, _, err := scanUser(s.pool.QueryRow(ctx, activeUserSQL+` AND u.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUnauthorized
	}
	if err != nil {
		return User{}, err
	}
	if u.Role != c.Role {
		return User{}, ErrUnauthorized // роль поменялась после выдачи токена
	}
	return u, nil
}

// NormalizeLogin: телефон приводится к виду +77001234567 (так он хранится в users.login),
// остальное — к нижнему регистру без пробелов по краям.
func NormalizeLogin(login string) string {
	login = strings.TrimSpace(login)
	digits := 0
	for _, r := range login {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case strings.ContainsRune("+ -()", r):
		default:
			return strings.ToLower(login)
		}
	}
	if digits < 10 || digits > 15 {
		return strings.ToLower(login)
	}
	var b strings.Builder
	for _, r := range login {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if len(d) == 11 && d[0] == '8' {
		d = "7" + d[1:]
	}
	return "+" + d
}

// EnsureDispatcher создаёт диспетчера с таким логином, если его ещё нет. Существующего не меняет.
func (s *Service) EnsureDispatcher(ctx context.Context, login, password, fullName string) (bool, error) {
	hash, err := HashPassword(password)
	if err != nil {
		return false, err
	}
	tag, err := s.pool.Exec(ctx, `INSERT INTO users (login, password_hash, role, full_name)
		VALUES ($1, $2, 'dispatcher', $3) ON CONFLICT (login) DO NOTHING`, NormalizeLogin(login), hash, fullName)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// SetCourierPassword создаёт или обновляет учётную запись курьера: users.login — его телефон,
// логин из couriers.login проверяется при входе отдельно.
func (s *Service) SetCourierPassword(ctx context.Context, courierID int64, password string) error {
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	var phone string
	err = s.pool.QueryRow(ctx, `SELECT phone FROM couriers WHERE id = $1`, courierID).Scan(&phone)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrCourierNotFound
	}
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO users (login, password_hash, role, courier_id) VALUES ($1, $2, 'courier', $3)
		ON CONFLICT (courier_id) DO UPDATE SET password_hash = EXCLUDED.password_hash,
			login = EXCLUDED.login, is_active = TRUE, updated_at = now()`, phone, hash, courierID)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrLoginTaken
	}
	return err
}

// RegisterClient создаёт учётную запись клиента: логин — телефон (+77001234567).
// Телефон, уже занятый любой учётной записью (в том числе курьера), — ErrLoginTaken.
func (s *Service) RegisterClient(ctx context.Context, phone, password, fullName string) (User, error) {
	login := NormalizeLogin(phone)
	if !strings.HasPrefix(login, "+") {
		return User{}, ErrInvalidPhone
	}
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, err
	}
	u := User{Login: login, Role: RoleClient, FullName: fullName}
	err = s.pool.QueryRow(ctx, `INSERT INTO users (login, password_hash, role, full_name)
		VALUES ($1, $2, 'client', $3) RETURNING id`, login, hash, fullName).Scan(&u.ID)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return User{}, ErrLoginTaken
	}
	return u, err
}

// CourierAccounts — id курьеров, у которых есть действующая учётная запись.
func (s *Service) CourierAccounts(ctx context.Context) (map[int64]bool, error) {
	rows, err := s.pool.Query(ctx, `SELECT courier_id FROM users WHERE courier_id IS NOT NULL AND is_active`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

type ctxKey struct{}

// FromContext — пользователь, вошедший в этом запросе.
func FromContext(ctx context.Context) (User, bool) {
	u, ok := ctx.Value(ctxKey{}).(User)
	return u, ok
}

// WithUser кладёт пользователя в контекст (для тестов и middleware).
func WithUser(ctx context.Context, u User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

// Middleware требует действующий токен "Authorization: Bearer <JWT>" и одну из ролей.
// onError пишет ответ об ошибке (401 или 403).
func (s *Service) Middleware(onError func(w http.ResponseWriter, code int), roles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := r.Header.Get("Authorization")
			token, ok := strings.CutPrefix(h, "Bearer ")
			if !ok || token == "" {
				onError(w, http.StatusUnauthorized)
				return
			}
			u, err := s.Verify(r.Context(), token)
			if err != nil {
				if !errors.Is(err, ErrUnauthorized) {
					onError(w, http.StatusInternalServerError)
					return
				}
				onError(w, http.StatusUnauthorized)
				return
			}
			allowed := len(roles) == 0
			for _, role := range roles {
				allowed = allowed || u.Role == role
			}
			if !allowed {
				onError(w, http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), u)))
		})
	}
}

// String — для логов.
func (u User) String() string { return fmt.Sprintf("%s#%d(%s)", u.Role, u.ID, u.Login) }

// ClientSummary — клиент в списке диспетчера: учётная запись и сводка по его заказам.
type ClientSummary struct {
	ID          int64      `json:"id"`
	Phone       string     `json:"phone"`
	FullName    string     `json:"full_name"`
	IsActive    bool       `json:"is_active"`
	CreatedAt   time.Time  `json:"created_at"`
	OrdersCount int        `json:"orders_count"`
	LastOrderAt *time.Time `json:"last_order_at"`
}

// Clients — клиенты, новые первыми, с числом заказов и датой последнего.
func (s *Service) Clients(ctx context.Context) ([]ClientSummary, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.login, u.full_name, u.is_active, u.created_at,
		       count(o.id), max(o.created_at)
		FROM users u
		LEFT JOIN orders o ON o.client_id = u.id
		WHERE u.role = 'client'
		GROUP BY u.id
		ORDER BY u.created_at DESC, u.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ClientSummary{}
	for rows.Next() {
		var c ClientSummary
		if err := rows.Scan(&c.ID, &c.Phone, &c.FullName, &c.IsActive, &c.CreatedAt, &c.OrdersCount, &c.LastOrderAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

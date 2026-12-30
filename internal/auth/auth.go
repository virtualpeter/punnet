package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"punnet/internal/store"
)

const (
	RoleAdmin    = "admin"
	RoleReadonly = "readonly"
	CookieName   = "punnet_at"
)

type User struct {
	Username     string `json:"username"`
	PasswordHash string `json:"password_hash"`
	Role         string `json:"role"`
	Disabled     bool   `json:"disabled,omitempty"`
}

type File struct {
	Users []User `json:"users"`
}

type Claims struct {
	Username string    `json:"username"`
	Role     string    `json:"role"`
	Expires  time.Time `json:"expires"`
}

type Service struct {
	key []byte
	ttl time.Duration
}

func UsersPath(home string) string {
	return filepath.Join(home, "users.json")
}

func LoadUsers(home string) (*File, error) {
	if home == "" {
		return &File{}, nil
	}
	db, err := store.Open(home)
	if err != nil {
		return nil, err
	}
	rows, err := db.SQL.Query(`SELECT username, password_hash, role, disabled FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	f := &File{}
	for rows.Next() {
		var (
			user     User
			disabled int
		)
		if err := rows.Scan(&user.Username, &user.PasswordHash, &user.Role, &disabled); err != nil {
			return nil, err
		}
		user.Disabled = store.IntBool(disabled)
		f.Users = append(f.Users, user)
	}
	return f, rows.Err()
}

func (f *File) Save(home string) error {
	if home == "" {
		return nil
	}
	db, err := store.Open(home)
	if err != nil {
		return err
	}
	tx, err := db.SQL.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM users`); err != nil {
		return err
	}
	for _, user := range f.Users {
		if _, err := tx.Exec(`INSERT INTO users (username, password_hash, role, disabled) VALUES (?, ?, ?, ?)`,
			user.Username, user.PasswordHash, user.Role, store.BoolInt(user.Disabled)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (f *File) Get(username string) (User, bool) {
	for _, u := range f.Users {
		if u.Username == username {
			return u, true
		}
	}
	return User{}, false
}

func (f *File) Upsert(u User) {
	for i := range f.Users {
		if f.Users[i].Username == u.Username {
			f.Users[i] = u
			return
		}
	}
	f.Users = append(f.Users, u)
}

func (f *File) Delete(username string) bool {
	for i := range f.Users {
		if f.Users[i].Username == username {
			f.Users = append(f.Users[:i], f.Users[i+1:]...)
			return true
		}
	}
	return false
}

func HashPassword(password string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(h), nil
}

func CheckPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func ValidRole(role string) bool {
	return role == RoleAdmin || role == RoleReadonly
}

func SigningKeyPath(home string) string {
	return filepath.Join(home, "signing.key")
}

// LoadOrCreateSigningKey returns the persisted HMAC key, creating one if needed.
func LoadOrCreateSigningKey(home string) (string, error) {
	path := SigningKeyPath(home)
	data, err := os.ReadFile(path)
	if err == nil {
		key := strings.TrimSpace(string(data))
		if len(key) >= 32 {
			return key, nil
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	key := hex.EncodeToString(b)
	if err := os.MkdirAll(home, 0o755); err != nil {
		return "", err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(key+"\n"), 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	return key, nil
}

func NewService(signingKey string, ttl time.Duration) (*Service, error) {
	if signingKey == "" {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		signingKey = hex.EncodeToString(b)
	}
	if len(signingKey) < 32 {
		return nil, fmt.Errorf("signing key must be at least 32 bytes")
	}
	if ttl <= 0 {
		ttl = 12 * time.Hour
	}
	return &Service{key: []byte(signingKey), ttl: ttl}, nil
}

func (s *Service) TTL() time.Duration { return s.ttl }

func (s *Service) Mint(username, role string) (string, time.Time, error) {
	exp := time.Now().UTC().Add(s.ttl)
	claims := Claims{Username: username, Role: role, Expires: exp}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", time.Time{}, err
	}
	body := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(body))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return body + "." + sig, exp, nil
}

func (s *Service) Parse(token string) (Claims, error) {
	body, sig, ok := strings.Cut(token, ".")
	if !ok {
		return Claims{}, fmt.Errorf("invalid token")
	}
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(body))
	want := mac.Sum(nil)
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(want, got) {
		return Claims{}, fmt.Errorf("invalid token")
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return Claims{}, fmt.Errorf("invalid token")
	}
	var claims Claims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return Claims{}, err
	}
	if time.Now().UTC().After(claims.Expires) {
		return Claims{}, fmt.Errorf("token expired")
	}
	if claims.Username == "" || !ValidRole(claims.Role) {
		return Claims{}, fmt.Errorf("invalid token")
	}
	return claims, nil
}

func (c Claims) IsAdmin() bool { return c.Role == RoleAdmin }

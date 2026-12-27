package notifications

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const fcmScope = "https://www.googleapis.com/auth/firebase.messaging"

type serviceAccountKey struct {
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
	ProjectID   string `json:"project_id"`
}

// ServiceAccountTokenSource mints and caches Google OAuth2 bearer tokens from a Firebase service account JSON
// using pure Go stdlib RS256 JWT assertions (no external SDK dependency).
type ServiceAccountTokenSource struct {
	clientEmail string
	privateKey  *rsa.PrivateKey
	tokenURI    string
	projectID   string
	client      *http.Client
	now         func() time.Time

	mu          sync.Mutex
	cachedToken string
	expiresAt   time.Time
}

// NewServiceAccountTokenSource parses raw JSON bytes from a Google Cloud service account key.
func NewServiceAccountTokenSource(jsonBytes []byte) (*ServiceAccountTokenSource, error) {
	var sa serviceAccountKey
	if err := json.Unmarshal(jsonBytes, &sa); err != nil {
		return nil, fmt.Errorf("parse service account json: %w", err)
	}
	if strings.TrimSpace(sa.ClientEmail) == "" || strings.TrimSpace(sa.PrivateKey) == "" {
		return nil, errors.New("service account json missing client_email or private_key")
	}
	block, _ := pem.Decode([]byte(sa.PrivateKey))
	if block == nil {
		return nil, errors.New("invalid PEM private_key in service account json")
	}
	var rsaKey *rsa.PrivateKey
	if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		var ok bool
		rsaKey, ok = k.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("service account private_key is not RSA")
		}
	} else if k, err2 := x509.ParsePKCS1PrivateKey(block.Bytes); err2 == nil {
		rsaKey = k
	} else {
		return nil, fmt.Errorf("parse service account private_key: %w", err)
	}

	tokenURI := strings.TrimSpace(sa.TokenURI)
	if tokenURI == "" {
		tokenURI = "https://oauth2.googleapis.com/token"
	}
	return &ServiceAccountTokenSource{
		clientEmail: strings.TrimSpace(sa.ClientEmail),
		privateKey:  rsaKey,
		tokenURI:    tokenURI,
		projectID:   strings.TrimSpace(sa.ProjectID),
		client:      &http.Client{Timeout: 8 * time.Second},
		now:         func() time.Time { return time.Now().UTC() },
	}, nil
}

// NewServiceAccountTokenSourceFromFile loads a Google service account JSON key from disk.
func NewServiceAccountTokenSourceFromFile(path string) (*ServiceAccountTokenSource, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read service account file: %w", err)
	}
	return NewServiceAccountTokenSource(data)
}

// ProjectID returns the Firebase project ID declared in the service account JSON, if present.
func (s *ServiceAccountTokenSource) ProjectID() string {
	return s.projectID
}

// Token returns a valid OAuth2 access token, refreshing proactively 2 minutes before expiration.
func (s *ServiceAccountTokenSource) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	if s.cachedToken != "" && s.now().Add(2*time.Minute).Before(s.expiresAt) {
		tok := s.cachedToken
		s.mu.Unlock()
		return tok, nil
	}
	s.mu.Unlock()

	assertion, err := s.signJWT()
	if err != nil {
		return "", err
	}

	form := url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"},
		"assertion":  {assertion},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.tokenURI, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := s.client
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("oauth2 token exchange: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("oauth2 token endpoint returned status %d", resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("decode oauth2 token response: %w", err)
	}
	if out.AccessToken == "" {
		return "", errors.New("oauth2 token endpoint returned empty access_token")
	}
	if out.ExpiresIn <= 0 {
		out.ExpiresIn = 3600
	}

	s.mu.Lock()
	s.cachedToken = out.AccessToken
	s.expiresAt = s.now().Add(time.Duration(out.ExpiresIn) * time.Second)
	s.mu.Unlock()
	return out.AccessToken, nil
}

func (s *ServiceAccountTokenSource) signJWT() (string, error) {
	now := s.now().Unix()
	headerJSON, _ := json.Marshal(map[string]string{
		"alg": "RS256",
		"typ": "JWT",
	})
	claimsJSON, _ := json.Marshal(map[string]any{
		"iss":   s.clientEmail,
		"scope": fcmScope,
		"aud":   s.tokenURI,
		"iat":   now,
		"exp":   now + 3600,
	})
	enc := base64.RawURLEncoding
	unsigned := enc.EncodeToString(headerJSON) + "." + enc.EncodeToString(claimsJSON)
	digest := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, s.privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign oauth2 jwt: %w", err)
	}
	return unsigned + "." + enc.EncodeToString(sig), nil
}

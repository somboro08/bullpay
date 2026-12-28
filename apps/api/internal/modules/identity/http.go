package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/bullpay/api/internal/platform/apperr"
	"github.com/bullpay/api/internal/platform/httpx"
)

// Actor is the authenticated user of a request.
type Actor struct {
	Session Session
	User    User
}

// Actor authenticates the bearer token of a request.
func (s *Service) Actor(r *http.Request) (Actor, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return Actor{}, apperr.ErrUnauthorized
	}
	sess, u, err := s.Authenticate(r.Context(), token)
	return Actor{sess, u}, err
}

// Routes registers the authentication and profile endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	type body struct {
		Phone        string `json:"phone"`
		Code         string `json:"code"`
		RefreshToken string `json:"refresh_token"`
		FirstName    string `json:"first_name"`
		LastName     string `json:"last_name"`
		Email        string `json:"email"`
		PIN          string `json:"pin"`
		Platform     string `json:"platform"`
		PushToken    string `json:"push_token"`
		PublicKeyPEM string `json:"public_key_pem"`
	}
	public := func(pattern string, fn func(r *http.Request, b body) (any, error)) {
		mux.HandleFunc(pattern, httpx.Handle(func(w http.ResponseWriter, r *http.Request) (int, any, error) {
			var b body
			if err := httpx.Decode(w, r, &b); err != nil {
				return 0, nil, err
			}
			out, err := fn(r, b)
			return http.StatusOK, out, err
		}))
	}
	private := func(pattern string, fn func(r *http.Request, a Actor, b body) (any, error)) {
		public(pattern, func(r *http.Request, b body) (any, error) {
			a, err := s.Actor(r)
			if err != nil {
				return nil, err
			}
			return fn(r, a, b)
		})
	}
	ok := map[string]bool{"ok": true}

	mux.HandleFunc("GET /v1/auth/channels", func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]bool{"sms": s.SMS != nil, "email": s.Mail != nil})
	})
	public("POST /v1/auth/otp/request", func(r *http.Request, b body) (any, error) {
		code, err := s.RequestOTP(r.Context(), b.Phone, b.Email)
		out := map[string]any{"sent": true, "retry_in_seconds": int(otpCooldown.Seconds())}
		if code != "" {
			out["dev_code"] = code
		}
		return out, err
	})
	public("POST /v1/auth/otp/verify", func(r *http.Request, b body) (any, error) {
		tokens, profile, err := s.VerifyOTP(r.Context(), b.Phone, b.Code)
		return map[string]any{"tokens": tokens, "user": profile}, err
	})
	public("POST /v1/auth/refresh", func(r *http.Request, b body) (any, error) {
		return s.Refresh(r.Context(), b.RefreshToken)
	})
	private("POST /v1/auth/logout", func(r *http.Request, a Actor, _ body) (any, error) {
		return ok, s.Revoke(r.Context(), a.User.ID, a.Session.ID)
	})
	private("GET /v1/me", func(_ *http.Request, a Actor, _ body) (any, error) {
		return a.User.profile(), nil
	})
	private("PUT /v1/me", func(r *http.Request, a Actor, b body) (any, error) {
		return s.UpdateProfile(r.Context(), a.User.ID, b.FirstName, b.LastName, b.Email)
	})
	private("DELETE /v1/me", func(r *http.Request, a Actor, b body) (any, error) {
		return ok, s.DeleteAccount(r.Context(), a.User.ID, b.PIN)
	})
	private("PUT /v1/me/pin", func(r *http.Request, a Actor, b body) (any, error) {
		return ok, s.SetPIN(r.Context(), a.Session, b.PIN)
	})
	private("POST /v1/me/pin/verify", func(r *http.Request, a Actor, b body) (any, error) {
		return ok, s.VerifyPIN(r.Context(), a.User.ID, b.PIN)
	})
	private("POST /v1/me/devices", func(r *http.Request, a Actor, b body) (any, error) {
		return ok, s.RegisterDevice(r.Context(), a.Session, b.Platform, b.PushToken, b.PublicKeyPEM, b.PIN)
	})
	private("GET /v1/me/sessions", func(r *http.Request, a Actor, _ body) (any, error) {
		all, err := s.Sessions(r.Context(), a.User.ID)
		type view struct {
			ID        string    `json:"id"`
			CreatedAt time.Time `json:"created_at"`
			Current   bool      `json:"current"`
		}
		out := []view{}
		for _, x := range all {
			out = append(out, view{x.ID, x.CreatedAt, x.ID == a.Session.ID})
		}
		return map[string]any{"items": out}, err
	})
	private("DELETE /v1/me/sessions/{id}", func(r *http.Request, a Actor, _ body) (any, error) {
		return ok, s.Revoke(r.Context(), a.User.ID, r.PathValue("id"))
	})
}

// LogSMS prints codes to the log. Development only.
type LogSMS struct{}

// Send implements SMSSender.
func (LogSMS) Send(_ context.Context, phone, message string) error {
	slog.Info("development SMS", "to", phone, "message", message)
	return nil
}

// WebhookSMS posts {"to","message"} to an HTTP gateway chosen by the operator.
type WebhookSMS struct{ URL, Token string }

// Send implements SMSSender.
func (w WebhookSMS) Send(ctx context.Context, phone, message string) error {
	raw, err := json.Marshal(map[string]string{"to": phone, "message": message})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if w.Token != "" {
		req.Header.Set("Authorization", "Bearer "+w.Token)
	}
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	_ = res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("sms gateway returned %d", res.StatusCode)
	}
	return nil
}

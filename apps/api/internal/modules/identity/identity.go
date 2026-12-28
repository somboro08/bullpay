// Package identity owns users, OTP sign-in, the BullPay PIN, sessions and devices.
package identity

import (
	"context"
	"crypto/ecdsa"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/bullpay/api/internal/platform/apperr"
	"github.com/bullpay/api/internal/platform/ids"
	"github.com/bullpay/api/internal/platform/phone"
	"github.com/bullpay/api/internal/platform/store"
)

const (
	users    = "users"
	phones   = "user_phones"
	otps     = "otps"
	sessions = "sessions"
	devices  = "devices"

	otpTTL         = 5 * time.Minute
	otpCooldown    = 30 * time.Second
	otpPerHour     = 5
	maxTries       = 5
	lockFor        = 15 * time.Minute
	accessTTL      = 15 * time.Minute
	refreshTTL     = 60 * 24 * time.Hour
	freshOTPWindow = 10 * time.Minute

	usedRefreshKept = 200 // two days of rotations every 15 minutes
)

// Errors returned by the module.
var (
	ErrOTP     = apperr.New(http.StatusUnauthorized, "otp_invalid", "code incorrect ou expiré")
	ErrOTPRate = apperr.New(http.StatusTooManyRequests, "otp_rate", "patientez avant de demander un nouveau code")
	ErrPIN     = apperr.New(http.StatusUnauthorized, "pin_invalid", "PIN incorrect")
	ErrLocked  = apperr.New(http.StatusLocked, "pin_locked", "trop d'essais, réessayez dans 15 minutes")
	ErrNoPIN   = apperr.New(http.StatusConflict, "pin_missing", "créez d'abord votre PIN BullPay")
	ErrNeedOTP = apperr.New(http.StatusForbidden, "otp_required", "vérifiez à nouveau votre numéro pour changer le PIN")
	ErrProof   = apperr.New(http.StatusUnauthorized, "proof_required", "PIN ou signature biométrique requis")
	ErrNoSMS   = apperr.New(http.StatusServiceUnavailable, "sms_unavailable", "le code par SMS n'est pas encore disponible : utilisez l'e-mail")
	ErrNoEmail = apperr.New(http.StatusServiceUnavailable, "email_unavailable", "le code par e-mail n'est pas disponible")
)

// User is the stored account.
type User struct {
	ID, Phone, FirstName, LastName, Email string
	LoginEmail                            string // proven by a sign-in code, never edited
	PINSalt, PINHash                      string
	PINFailures                           int
	PINLockedUntil                        time.Time
	CreatedAt                             time.Time
}

// Profile is the public view of a user.
type Profile struct {
	ID        string `json:"id"`
	Phone     string `json:"phone"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Email     string `json:"email"`
	HasPIN    bool   `json:"has_pin"`
}

func (u User) profile() Profile {
	return Profile{u.ID, u.Phone, u.FirstName, u.LastName, u.Email, u.PINHash != ""}
}

type otp struct {
	CodeHash            string
	ExpiresAt, SentAt   time.Time
	WindowStart         time.Time
	Email               string // set when the code went by e-mail
	SentInWindow, Tries int
}

// Session is one signed-in installation. Only token hashes are stored.
type Session struct {
	ID, UserID, AccessHash, RefreshHash             string
	AccessExpires, RefreshExpires, OTPAt, CreatedAt time.Time
	UsedRefresh                                     []string
}

// Device is a registered phone, with an optional hardware public key.
type Device struct {
	ID, UserID, SessionID, Platform, PushToken, PublicKeyPEM string
	UpdatedAt                                                time.Time
}

// Tokens are returned once to the client.
type Tokens struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// SMSSender delivers one-time codes.
type SMSSender interface {
	Send(ctx context.Context, phone, message string) error
}

// Mailer delivers one-time codes by e-mail.
type Mailer interface {
	Send(ctx context.Context, to, subject, text string) error
}

// Service implements the identity rules.
type Service struct {
	DB            store.DB
	SMS           SMSSender // nil when no gateway is configured
	Mail          Mailer    // nil when e-mail sign-in is off
	Secret        string    // pepper for OTP and PIN hashes
	Now           func() time.Time
	PINIterations int
	ExposeOTP     bool // development only
}

// NewService builds a Service with production defaults.
func NewService(db store.DB, sms SMSSender, secret string) *Service {
	return &Service{DB: db, SMS: sms, Secret: secret, Now: time.Now, PINIterations: 600_000}
}

func (s *Service) mac(parts ...string) string {
	m := hmac.New(sha256.New, []byte(s.Secret))
	m.Write([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(m.Sum(nil))
}

// RequestOTP sends a code by SMS, or by e-mail when an address is given. The
// answer is the same whether or not the account exists.
//
// An e-mail code does not prove who owns the phone number. An existing account
// therefore only receives codes at the address it was created with.
func (s *Service) RequestOTP(ctx context.Context, rawPhone, email string) (devCode string, err error) {
	number, err := phone.Normalize(rawPhone)
	if err != nil {
		return "", err
	}
	email = strings.ToLower(strings.TrimSpace(email))
	switch {
	case email == "" && s.SMS == nil:
		return "", ErrNoSMS
	case email != "" && s.Mail == nil:
		return "", ErrNoEmail
	case email != "" && !validEmail(email):
		return "", apperr.Invalid("adresse e-mail invalide")
	}
	code, now, deliver := ids.Digits(6), s.Now(), true
	err = s.DB.Update(ctx, func(tx store.Tx) error {
		var o otp
		if err := tx.Get(otps, number, &o); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		if now.Sub(o.WindowStart) >= time.Hour {
			o.WindowStart, o.SentInWindow = now, 0
		}
		if now.Sub(o.SentAt) < otpCooldown || o.SentInWindow >= otpPerHour {
			return ErrOTPRate
		}
		if email != "" {
			var id string
			var u User
			switch err := tx.Get(phones, number, &id); {
			case errors.Is(err, store.ErrNotFound):
			case err != nil:
				return err
			default:
				if err := tx.Get(users, id, &u); err != nil {
					return err
				}
				deliver = u.LoginEmail == email
			}
		}
		o.SentAt, o.SentInWindow = now, o.SentInWindow+1
		if deliver {
			o.CodeHash, o.ExpiresAt, o.Tries, o.Email = s.mac("otp", number, code), now.Add(otpTTL), 0, email
		}
		return tx.Put(otps, number, "", o)
	})
	if err != nil || !deliver {
		return "", err
	}
	message := "BullPay : votre code est " + code
	if email != "" {
		if err := s.Mail.Send(ctx, email, "Votre code BullPay : "+code,
			message+"\n\nIl est valable 5 minutes. Ne le partagez avec personne."); err != nil {
			slog.Error("sign-in e-mail failed", "err", err)
			return "", apperr.New(http.StatusBadGateway, "email_failed", "envoi de l'e-mail impossible")
		}
	} else if err := s.SMS.Send(ctx, number, message); err != nil {
		return "", apperr.New(http.StatusBadGateway, "sms_failed", "envoi du SMS impossible")
	}
	if s.ExposeOTP {
		return code, nil
	}
	return "", nil
}

func validEmail(email string) bool {
	a, err := mail.ParseAddress(email)
	return err == nil && a.Address == email && len(email) <= 200
}

// VerifyOTP signs the user in, creating the account on first use.
func (s *Service) VerifyOTP(ctx context.Context, rawPhone, code string) (Tokens, Profile, error) {
	number, err := phone.Normalize(rawPhone)
	if err != nil {
		return Tokens{}, Profile{}, err
	}
	var (
		tokens Tokens
		u      User
		ok     bool
	)
	now := s.Now()
	// The transaction commits on a wrong code so the attempt counter is kept.
	err = s.DB.Update(ctx, func(tx store.Tx) error {
		var o otp
		if err := tx.Get(otps, number, &o); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil
			}
			return err
		}
		if o.CodeHash == "" || !now.Before(o.ExpiresAt) || o.Tries >= maxTries {
			return nil
		}
		if subtle.ConstantTimeCompare([]byte(o.CodeHash), []byte(s.mac("otp", number, code))) != 1 {
			o.Tries++
			return tx.Put(otps, number, "", o)
		}
		ok, o.CodeHash = true, ""
		if err := tx.Put(otps, number, "", o); err != nil {
			return err
		}
		var id string
		switch err := tx.Get(phones, number, &id); {
		case errors.Is(err, store.ErrNotFound):
			u = User{ID: ids.New("usr"), Phone: number, CreatedAt: now, Email: o.Email, LoginEmail: o.Email}
			if err := tx.Put(phones, number, "", u.ID); err != nil {
				return err
			}
			if err := tx.Put(users, u.ID, "", u); err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			if err := tx.Get(users, id, &u); err != nil {
				return err
			}
			if o.Email != "" && o.Email != u.LoginEmail {
				ok = false
				return nil
			}
		}
		sess := Session{ID: ids.Hex(12), UserID: u.ID, OTPAt: now, CreatedAt: now}
		tokens = s.issue(&sess)
		return tx.Put(sessions, sess.ID, u.ID, sess)
	})
	if err != nil {
		return Tokens{}, Profile{}, err
	}
	if !ok {
		return Tokens{}, Profile{}, ErrOTP
	}
	return tokens, u.profile(), nil
}

// issue rotates both tokens. A token is "<session id>.<random secret>".
func (s *Service) issue(sess *Session) Tokens {
	now := s.Now()
	access, refresh := sess.ID+"."+ids.Hex(32), sess.ID+"."+ids.Hex(32)
	if sess.RefreshHash != "" {
		sess.UsedRefresh = append(sess.UsedRefresh, sess.RefreshHash)
		if len(sess.UsedRefresh) > usedRefreshKept {
			sess.UsedRefresh = sess.UsedRefresh[len(sess.UsedRefresh)-usedRefreshKept:]
		}
	}
	sess.AccessHash, sess.RefreshHash = ids.Hash(access), ids.Hash(refresh)
	sess.AccessExpires, sess.RefreshExpires = now.Add(accessTTL), now.Add(refreshTTL)
	return Tokens{AccessToken: access, RefreshToken: refresh, ExpiresAt: sess.AccessExpires}
}

// Refresh rotates the tokens. Replaying an old refresh token revokes the session.
func (s *Service) Refresh(ctx context.Context, token string) (Tokens, error) {
	sid, _, _ := strings.Cut(token, ".")
	var out Tokens
	err := s.DB.Update(ctx, func(tx store.Tx) error {
		var sess Session
		if err := tx.Get(sessions, sid, &sess); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil
			}
			return err
		}
		hash := ids.Hash(token)
		if slices.Contains(sess.UsedRefresh, hash) {
			return s.revoke(tx, sess)
		}
		if hash != sess.RefreshHash || !s.Now().Before(sess.RefreshExpires) {
			return nil
		}
		out = s.issue(&sess)
		return tx.Put(sessions, sess.ID, sess.UserID, sess)
	})
	if err == nil && out.AccessToken == "" {
		err = apperr.ErrUnauthorized
	}
	return out, err
}

// Authenticate resolves a bearer access token.
func (s *Service) Authenticate(ctx context.Context, token string) (Session, User, error) {
	sid, _, _ := strings.Cut(token, ".")
	var (
		sess Session
		u    User
	)
	err := s.DB.View(ctx, func(tx store.Tx) error {
		if err := tx.Get(sessions, sid, &sess); err != nil {
			return err
		}
		if ids.Hash(token) != sess.AccessHash || !s.Now().Before(sess.AccessExpires) {
			return apperr.ErrUnauthorized
		}
		return tx.Get(users, sess.UserID, &u)
	})
	if errors.Is(err, store.ErrNotFound) {
		err = apperr.ErrUnauthorized
	}
	return sess, u, err
}

func (s *Service) revoke(tx store.Tx, sess Session) error {
	all, err := store.All[Device](tx, devices, sess.UserID)
	if err != nil {
		return err
	}
	for _, d := range all {
		if d.SessionID == sess.ID {
			if err := tx.Delete(devices, d.ID); err != nil {
				return err
			}
		}
	}
	return tx.Delete(sessions, sess.ID)
}

// Sessions lists the sessions of a user.
func (s *Service) Sessions(ctx context.Context, userID string) (out []Session, err error) {
	err = s.DB.View(ctx, func(tx store.Tx) error {
		out, err = store.All[Session](tx, sessions, userID)
		return err
	})
	return out, err
}

// Revoke closes one session of a user and forgets its device.
func (s *Service) Revoke(ctx context.Context, userID, sessionID string) error {
	return s.DB.Update(ctx, func(tx store.Tx) error {
		var sess Session
		if err := tx.Get(sessions, sessionID, &sess); err != nil || sess.UserID != userID {
			return apperr.ErrNotFound
		}
		return s.revoke(tx, sess)
	})
}

// UpdateProfile sets the name and optional e-mail.
func (s *Service) UpdateProfile(ctx context.Context, userID, first, last, email string) (Profile, error) {
	first, last, email = strings.TrimSpace(first), strings.TrimSpace(last), strings.TrimSpace(email)
	if first == "" || last == "" || len(first) > 80 || len(last) > 80 {
		return Profile{}, apperr.Invalid("nom et prénom obligatoires")
	}
	if email != "" {
		if a, err := mail.ParseAddress(email); err != nil || a.Address != email {
			return Profile{}, apperr.Invalid("adresse e-mail invalide")
		}
	}
	var u User
	err := s.DB.Update(ctx, func(tx store.Tx) error {
		if err := tx.Get(users, userID, &u); err != nil {
			return err
		}
		u.FirstName, u.LastName, u.Email = first, last, email
		return tx.Put(users, u.ID, "", u)
	})
	return u.profile(), err
}

func (s *Service) pinHash(userID, salt, pin string) (string, error) {
	k, err := pbkdf2.Key(sha256.New, s.mac("pin", userID, pin), []byte(salt), s.PINIterations, 32)
	return hex.EncodeToString(k), err
}

func weakPIN(pin string) bool {
	if len(pin) != 6 || strings.Trim(pin, "0123456789") != "" {
		return true
	}
	return strings.Count(pin, pin[:1]) == 6 || strings.Contains("01234567890 09876543210", pin)
}

// SetPIN creates the PIN. Changing it requires a recent OTP sign-in and closes
// every other session and hardware key.
func (s *Service) SetPIN(ctx context.Context, sess Session, pin string) error {
	if weakPIN(pin) {
		return apperr.Invalid("choisissez 6 chiffres qui ne se suivent pas et ne sont pas tous identiques")
	}
	salt := ids.Hex(16)
	hash, err := s.pinHash(sess.UserID, salt, pin)
	if err != nil {
		return err
	}
	return s.DB.Update(ctx, func(tx store.Tx) error {
		var u User
		if err := tx.Get(users, sess.UserID, &u); err != nil {
			return err
		}
		if u.PINHash != "" {
			if s.Now().Sub(sess.OTPAt) > freshOTPWindow {
				return ErrNeedOTP
			}
			others, err := store.All[Session](tx, sessions, u.ID)
			if err != nil {
				return err
			}
			for _, o := range others {
				if o.ID != sess.ID {
					if err := s.revoke(tx, o); err != nil {
						return err
					}
				}
			}
			keys, err := store.All[Device](tx, devices, u.ID)
			if err != nil {
				return err
			}
			for _, d := range keys {
				d.PublicKeyPEM = ""
				if err := tx.Put(devices, d.ID, u.ID, d); err != nil {
					return err
				}
			}
		}
		u.PINSalt, u.PINHash, u.PINFailures, u.PINLockedUntil = salt, hash, 0, time.Time{}
		return tx.Put(users, u.ID, "", u)
	})
}

// VerifyPIN checks the PIN and locks it after repeated failures. The slow hash
// runs outside the write transaction so that it cannot stall other requests.
func (s *Service) VerifyPIN(ctx context.Context, userID, pin string) error {
	seen, err := store.Load[User](ctx, s.DB, users, userID)
	if err != nil {
		return err
	}
	if seen.PINHash == "" {
		return ErrNoPIN
	}
	if s.Now().Before(seen.PINLockedUntil) {
		return ErrLocked
	}
	hash, err := s.pinHash(seen.ID, seen.PINSalt, pin)
	if err != nil {
		return err
	}
	var result error
	err = s.DB.Update(ctx, func(tx store.Tx) error {
		var u User
		if err := tx.Get(users, userID, &u); err != nil {
			return err
		}
		switch {
		case s.Now().Before(u.PINLockedUntil): // locked by a concurrent attempt
			result = ErrLocked
			return nil
		case u.PINSalt != seen.PINSalt: // changed meanwhile
			result = ErrPIN
			return nil
		}
		if subtle.ConstantTimeCompare([]byte(hash), []byte(u.PINHash)) == 1 {
			u.PINFailures = 0
		} else {
			result = ErrPIN
			if u.PINFailures++; u.PINFailures >= maxTries {
				u.PINFailures, u.PINLockedUntil, result = 0, s.Now().Add(lockFor), ErrLocked
			}
		}
		return tx.Put(users, u.ID, "", u)
	})
	if err != nil {
		return err
	}
	return result
}

func parseKey(pemText string) (*ecdsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(pemText))
	if block == nil {
		return nil, apperr.Invalid("clé publique invalide")
	}
	k, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, apperr.Invalid("clé publique invalide")
	}
	ec, ok := k.(*ecdsa.PublicKey)
	if !ok {
		return nil, apperr.Invalid("clé ECDSA attendue")
	}
	return ec, nil
}

// RegisterDevice stores the push token of a session. Enrolling a hardware key
// requires the PIN, so a stolen token cannot add its own key.
func (s *Service) RegisterDevice(ctx context.Context, sess Session, platform, pushToken, publicKeyPEM, pin string) error {
	platform, pushToken = strings.ToLower(strings.TrimSpace(platform)), strings.TrimSpace(pushToken)
	if (platform != "android" && platform != "ios") || len(pushToken) > 4096 ||
		(pushToken == "" && strings.TrimSpace(publicKeyPEM) == "") {
		return apperr.Invalid("platform (android|ios) et push_token ou clé publique obligatoires")
	}
	publicKeyPEM = strings.TrimSpace(publicKeyPEM)
	if publicKeyPEM != "" {
		if _, err := parseKey(publicKeyPEM); err != nil {
			return err
		}
		if err := s.VerifyPIN(ctx, sess.UserID, pin); err != nil {
			return err
		}
	}
	return s.DB.Update(ctx, func(tx store.Tx) error {
		all, err := store.All[Device](tx, devices, "")
		if err != nil {
			return err
		}
		d := Device{ID: sess.ID, UserID: sess.UserID, SessionID: sess.ID}
		for _, other := range all {
			switch {
			case other.ID == d.ID:
				d.PublicKeyPEM = other.PublicKeyPEM
				if pushToken == "" {
					pushToken = other.PushToken
				}
			case pushToken != "" && other.PushToken == pushToken: // the phone changed hands or session
				if err := tx.Delete(devices, other.ID); err != nil {
					return err
				}
			}
		}
		d.Platform, d.PushToken, d.UpdatedAt = platform, pushToken, s.Now()
		if publicKeyPEM != "" {
			d.PublicKeyPEM = publicKeyPEM
		}
		return tx.Put(devices, d.ID, d.UserID, d)
	})
}

// DevicesByPhone lists push targets for a phone number.
func (s *Service) DevicesByPhone(ctx context.Context, phone string) (out []Device, err error) {
	err = s.DB.View(ctx, func(tx store.Tx) error {
		var id string
		if err := tx.Get(phones, phone, &id); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil
			}
			return err
		}
		out, err = store.All[Device](tx, devices, id)
		return err
	})
	return out, err
}

// Authorize proves the user's presence for a sensitive action: either the PIN,
// or a biometric-gated signature of message by the key of this session's device.
func (s *Service) Authorize(ctx context.Context, sess Session, message, pin, signature string) (method string, err error) {
	if signature != "" {
		d, err := store.Load[Device](ctx, s.DB, devices, sess.ID)
		if err != nil || d.PublicKeyPEM == "" {
			return "", ErrProof
		}
		key, err := parseKey(d.PublicKeyPEM)
		if err != nil {
			return "", ErrProof
		}
		sig, err := base64.StdEncoding.DecodeString(signature)
		digest := sha256.Sum256([]byte(message))
		if err != nil || !ecdsa.VerifyASN1(key, digest[:], sig) {
			return "", ErrProof
		}
		return "biometric", nil
	}
	if pin == "" {
		return "", ErrProof
	}
	return "pin", s.VerifyPIN(ctx, sess.UserID, pin)
}

// DeleteAccount erases the personal data. Financial records keep their own copy.
func (s *Service) DeleteAccount(ctx context.Context, userID, pin string) error {
	if err := s.VerifyPIN(ctx, userID, pin); err != nil {
		return err
	}
	return s.DB.Update(ctx, func(tx store.Tx) error {
		var u User
		if err := tx.Get(users, userID, &u); err != nil {
			return err
		}
		all, err := store.All[Session](tx, sessions, userID)
		if err != nil {
			return err
		}
		ds, err := store.All[Device](tx, devices, userID)
		if err != nil {
			return err
		}
		for _, x := range all {
			if err := tx.Delete(sessions, x.ID); err != nil {
				return err
			}
		}
		for _, d := range ds {
			if err := tx.Delete(devices, d.ID); err != nil {
				return err
			}
		}
		if err := tx.Delete(phones, u.Phone); err != nil {
			return err
		}
		return tx.Delete(users, u.ID)
	})
}

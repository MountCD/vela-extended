package account

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/netip"
	"strings"
	"time"

	"go.xchunk.org/vela/internal/auth/model"
)

func sessionHash(token string) []byte {
	hash := sha256.Sum256([]byte(token))
	return hash[:]
}

// Session carries metadata for a setup or full session.
type Session = model.Session

// SignInInput carries a password submission and its trusted client address.
type SignInInput struct {
	Username, Password, UserAgent string
	IP                            netip.Addr
}

// SignInFailure carries a known account ID for the security audit log.
type SignInFailure struct{ AccountID string }

func (e SignInFailure) Error() string { return ErrInvalidCredentials.Error() }

// Unwrap returns the common invalid-credentials error.
func (e SignInFailure) Unwrap() error { return ErrInvalidCredentials }

// SignIn issues an opaque session after password verification and a guarded write.
func (s *Service) SignIn(ctx context.Context, in SignInInput) (Session, string, error) {
	username := in.Username
	if !validUsername.MatchString(username) {
		username = ""
	}
	finish, err := s.reservePassword(in.IP, username)
	if err != nil {
		return Session{}, "", err
	}
	defer finish(false)
	var credentials model.Credentials
	if username != "" {
		var err error
		credentials, err = s.repo.Credentials(ctx, username)
		if err != nil {
			return Session{}, "", err
		}
	}
	user := credentials.User
	encoded := credentials.PasswordHash
	if user.Disabled || (user.TemporaryExpiresAt != nil && !s.now().Before(*user.TemporaryExpiresAt)) {
		encoded = ""
	}
	ok, outdated, err := (Hasher{}).Verify(ctx, in.Password, encoded)
	if err != nil {
		return Session{}, "", err
	}
	if !ok || user.ID == "" {
		finish(true)
		return Session{}, "", SignInFailure{AccountID: user.ID}
	}
	var replacement string
	if outdated {
		replacement, err = (Hasher{}).Hash(ctx, in.Password)
		if err != nil {
			return Session{}, "", err
		}
	}
	token := randomToken()
	var session Session
	err = s.repo.StartSession(ctx, func() model.LoginWrite {
		now := s.now().UTC().Truncate(time.Millisecond)
		session = s.newFullSession(user.ID, browserName(in.UserAgent), now)
		if user.TemporaryExpiresAt != nil {
			session.Kind = "setup"
			session.ExpiresAt = now.Add(10 * time.Minute)
			if user.TemporaryExpiresAt.Before(session.ExpiresAt) {
				session.ExpiresAt = *user.TemporaryExpiresAt
			}
		}
		return model.LoginWrite{
			Session: session, Username: user.Username, Generation: credentials.Generation,
			TokenHash: sessionHash(token), RehashedPassword: replacement,
		}
	})
	if err != nil {
		if errors.Is(err, ErrInvalidCredentials) {
			finish(true)
			return Session{}, "", SignInFailure{AccountID: user.ID}
		}
		return Session{}, "", err
	}
	return session, token, nil
}

func browserName(agent string) string {
	return strings.ToValidUTF8(agent[:min(len(agent), 200)], "")
}

func (s *Service) newFullSession(userID, agent string, now time.Time) Session {
	return Session{
		ID: newID(now), UserID: userID, Kind: "full", AMR: "pwd",
		UserAgent: agent, AuthTime: now, CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(s.lifetime).Truncate(time.Millisecond),
	}
}

// Resolve returns only an active full session and updates its hourly activity.
func (s *Service) Resolve(ctx context.Context, token string) (User, Session, error) {
	credentials, session, err := s.repo.SessionCredentials(ctx, sessionHash(token), "full", s.now, s.idle, true)
	return credentials.User, session, err
}

// ResolveSetup returns only a valid setup session.
func (s *Service) ResolveSetup(ctx context.Context, token string) (User, Session, error) {
	credentials, session, err := s.repo.SessionCredentials(ctx, sessionHash(token), "setup", s.now, s.idle, false)
	return credentials.User, session, err
}

// SignOut revokes a single session by token.
func (s *Service) SignOut(ctx context.Context, token string) error {
	return s.repo.DeleteSession(ctx, sessionHash(token))
}

// Sessions lists live full sessions owned by the account.
func (s *Service) Sessions(ctx context.Context, userID string) ([]Session, error) {
	return s.repo.ListSessions(ctx, userID, s.now(), s.idle)
}

// RevokeSession revokes a session scoped to its owner.
func (s *Service) RevokeSession(ctx context.Context, userID, sessionID string) error {
	return s.repo.RevokeSession(ctx, userID, sessionID)
}

// RevokeOthers signs out all other sessions owned by the account.
func (s *Service) RevokeOthers(ctx context.Context, userID, keepSessionID string) error {
	return s.repo.RevokeOthers(ctx, userID, keepSessionID, s.now, s.idle)
}

// ErrUnknownSession indicates that the requested session is unavailable to the account.
var ErrUnknownSession = model.ErrUnknownSession

// InspectSession checks a full session without updating its activity.
func (s *Service) InspectSession(ctx context.Context, token string) (User, Session, error) {
	credentials, session, err := s.repo.SessionCredentials(ctx, sessionHash(token), "full", s.now, s.idle, false)
	return credentials.User, session, err
}

// RevokeBrowserSessions revokes one owned session or, with an empty ID, all
// other sessions. The browser token must still be valid at the point of write.
func (s *Service) RevokeBrowserSessions(ctx context.Context, token, sessionID string) error {
	return s.repo.RevokeBrowserSessions(ctx, sessionHash(token), sessionID, s.now, s.idle)
}

// RevokeAll invalidates all sessions and in-flight logins for a user.
func (s *Service) RevokeAll(ctx context.Context, username string) (User, error) {
	return s.repo.ChangeAccount(ctx, username, model.AccountChange{}, s.now)
}

// SetDisabled changes login eligibility and revokes existing sessions.
func (s *Service) SetDisabled(ctx context.Context, username string, disabled bool) (User, error) {
	return s.repo.ChangeAccount(ctx, username, model.AccountChange{Disabled: &disabled}, s.now)
}

// ResetPassword invalidates the old password and all sessions atomically.
func (s *Service) ResetPassword(ctx context.Context, username string) (User, string, error) {
	password := randomToken()
	hash, err := (Hasher{}).Hash(ctx, password)
	if err != nil {
		return User{}, "", err
	}
	change := model.AccountChange{Password: &model.TemporaryPassword{
		PasswordHash: hash, ExpiresAt: s.now().Add(24 * time.Hour),
	}}
	user, err := s.repo.ChangeAccount(ctx, username, change, s.now)
	if err != nil {
		return User{}, "", err
	}
	return user, password, nil
}

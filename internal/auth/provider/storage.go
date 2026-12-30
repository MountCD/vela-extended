package provider

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/oklog/ulid/v2"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"go.xchunk.org/vela/internal/auth/account"
	"go.xchunk.org/vela/internal/auth/model"
)

type grantRepository interface {
	AuthRequestByID(context.Context, string) (model.AuthRequest, error)
	GrantSession(context.Context, string, time.Time, time.Duration) (model.User, model.Session, error)
	SaveBoundCode(context.Context, string, []byte, []byte, func() time.Time, time.Duration) error
	ConsumeAuthCode(context.Context, []byte, func() time.Time, time.Duration) (string, error)
	IssueAuthAccessToken(context.Context, string, string, func() time.Time, time.Duration) (time.Time, error)
	ResolveAccessToken(context.Context, string, string, func() time.Time, time.Duration) (model.User, error)
	RevokeAccessToken(context.Context, string, string) (bool, error)
	Ping(context.Context) error
}

type storage struct {
	*Keys
	repo     grantRepository
	requests *account.AuthRequests
	client   client
	idle     time.Duration
	logger   *slog.Logger
}

var _ op.Storage = (*storage)(nil)
var _ op.CanSetUserinfoFromRequest = (*storage)(nil)

type bindingKey struct{}

func browserBinding(ctx context.Context) string {
	value, _ := ctx.Value(bindingKey{}).(string)
	return value
}

type authGrant struct {
	request model.AuthRequest
	user    model.User
	session model.Session
}

func (a authGrant) GetID() string          { return a.request.ID }
func (a authGrant) GetACR() string         { return "" }
func (a authGrant) GetAMR() []string       { return []string{a.session.AMR} }
func (a authGrant) GetAudience() []string  { return []string{a.request.ClientID} }
func (a authGrant) GetAuthTime() time.Time { return a.session.AuthTime }
func (a authGrant) GetClientID() string    { return a.request.ClientID }
func (a authGrant) GetCodeChallenge() *oidc.CodeChallenge {
	return &oidc.CodeChallenge{Challenge: a.request.CodeChallenge, Method: oidc.CodeChallengeMethodS256}
}
func (a authGrant) GetNonce() string                   { return a.request.Nonce }
func (a authGrant) GetRedirectURI() string             { return a.request.RedirectURI }
func (a authGrant) GetResponseType() oidc.ResponseType { return oidc.ResponseTypeCode }
func (a authGrant) GetResponseMode() oidc.ResponseMode { return oidc.ResponseModeQuery }
func (a authGrant) GetScopes() []string                { return strings.Fields(a.request.Scopes) }
func (a authGrant) GetState() string                   { return a.request.State }
func (a authGrant) GetSubject() string                 { return a.user.ID }
func (a authGrant) Done() bool                         { return a.session.ID != "" }

func (s *storage) CreateAuthRequest(ctx context.Context, in *oidc.AuthRequest, _ string) (op.AuthRequest, error) {
	if slices.Contains(in.Prompt, "none") {
		return nil, oidc.ErrLoginRequired()
	}
	challenge, err := base64.RawURLEncoding.Strict().DecodeString(in.CodeChallenge)
	if err != nil || len(in.CodeChallenge) != 43 || len(challenge) != sha256.Size || in.CodeChallengeMethod != oidc.CodeChallengeMethodS256 ||
		in.State == "" || len(in.State) > 512 || in.Nonce == "" || len(in.Nonce) > 512 ||
		(in.ResponseMode != "" && in.ResponseMode != oidc.ResponseModeQuery) ||
		!slices.Contains(in.Scopes, oidc.ScopeOpenID) || len(supportedScopes(in.Scopes)) != len(in.Scopes) {
		return nil, oidc.ErrInvalidRequest()
	}
	request, err := s.requests.Create(ctx, model.AuthRequest{
		ClientID: in.ClientID, RedirectURI: in.RedirectURI, Scopes: strings.Join(in.Scopes, " "), State: in.State, Nonce: in.Nonce,
		CodeChallenge: in.CodeChallenge, ForceLogin: slices.Contains(in.Prompt, "login") || in.MaxAge != nil && *in.MaxAge == 0,
	}, browserBinding(ctx))
	if err != nil {
		return nil, err
	}
	return authGrant{request: request}, nil
}

func (s *storage) completeGrant(ctx context.Context, request model.AuthRequest) (authGrant, error) {
	user, session, err := s.repo.GrantSession(ctx, request.ID, s.now(), s.idle)
	if err != nil {
		return authGrant{}, err
	}
	return authGrant{request: request, user: user, session: session}, nil
}

func (s *storage) AuthRequestByID(ctx context.Context, id string) (op.AuthRequest, error) {
	binding := browserBinding(ctx)
	if !account.ValidBinding(binding) {
		return nil, model.ErrExpiredRequest
	}
	request, err := s.repo.AuthRequestByID(ctx, id)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256([]byte(binding))
	if subtle.ConstantTimeCompare(request.BindingHash, digest[:]) != 1 || request.ExpiresAt <= s.now().UnixMilli() || request.CodeHash != nil {
		return nil, model.ErrExpiredRequest
	}
	if request.SessionID == nil {
		return authGrant{request: request}, nil
	}
	return s.completeGrant(ctx, request)
}

func (s *storage) AuthRequestByCode(ctx context.Context, code string) (op.AuthRequest, error) {
	digest := sha256.Sum256([]byte(code))
	id, err := s.repo.ConsumeAuthCode(ctx, digest[:], s.now, s.idle)
	var repeated model.ReusedCode
	if errors.As(err, &repeated) {
		if s.logger != nil {
			if repeated.AccountID != "" {
				s.logger.InfoContext(ctx, "code_reused", "account_id", repeated.AccountID)
			} else {
				s.logger.InfoContext(ctx, "code_reused")
			}
		}
		return nil, model.ErrExpiredRequest
	}
	if err != nil {
		return nil, err
	}
	request, err := s.repo.AuthRequestByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.completeGrant(ctx, request)
}

func (s *storage) SaveAuthCode(ctx context.Context, id, code string) error {
	binding := browserBinding(ctx)
	if !account.ValidBinding(binding) {
		return model.ErrExpiredRequest
	}
	browser := sha256.Sum256([]byte(binding))
	digest := sha256.Sum256([]byte(code))
	return s.repo.SaveBoundCode(ctx, id, browser[:], digest[:], s.now, s.idle)
}

func (*storage) DeleteAuthRequest(context.Context, string) error        { return nil }
func (*storage) TerminateSession(context.Context, string, string) error { return nil }

func (s *storage) CreateAccessToken(ctx context.Context, request op.TokenRequest) (string, time.Time, error) {
	grant, ok := request.(authGrant)
	if !ok {
		return "", time.Time{}, oidc.ErrInvalidGrant()
	}
	id := strings.ToLower(ulid.MustNew(ulid.Timestamp(s.now()), rand.Reader).String())
	expiry, err := s.repo.IssueAuthAccessToken(ctx, grant.GetID(), id, s.now, s.idle)
	return id, expiry, err
}

func (*storage) CreateAccessAndRefreshTokens(context.Context, op.TokenRequest, string) (string, string, time.Time, error) {
	return "", "", time.Time{}, oidc.ErrUnsupportedGrantType()
}
func (*storage) TokenRequestByRefreshToken(context.Context, string) (op.RefreshTokenRequest, error) {
	return nil, oidc.ErrUnsupportedGrantType()
}
func (*storage) GetRefreshTokenInfo(context.Context, string, string) (string, string, error) {
	return "", "", op.ErrInvalidRefreshToken
}

func (s *storage) RevokeToken(ctx context.Context, id, subject, _ string) *oidc.Error {
	revoked, err := s.repo.RevokeAccessToken(ctx, id, subject)
	if err != nil {
		return oidc.ErrServerError()
	}
	if revoked && s.logger != nil {
		s.logger.InfoContext(ctx, "session_revoked", "account_id", subject)
	}
	return nil
}
func (s *storage) GetClientByClientID(_ context.Context, id string) (op.Client, error) {
	if id != s.client.id {
		return nil, errors.New("unknown client")
	}
	return s.client, nil
}
func (s *storage) AuthorizeClientIDSecret(_ context.Context, id, secret string) error {
	if id != s.client.id {
		return errors.New("invalid client credentials")
	}
	return s.client.checkSecret(secret)
}

func (*storage) SetUserinfoFromScopes(context.Context, *oidc.UserInfo, string, string, []string) error {
	return nil
}
func (*storage) SetUserinfoFromRequest(_ context.Context, info *oidc.UserInfo, request op.IDTokenRequest, _ []string) error {
	grant, ok := request.(authGrant)
	if !ok {
		return oidc.ErrInvalidGrant()
	}
	info.Subject = grant.user.ID
	info.PreferredUsername = grant.user.Username
	return nil
}
func (s *storage) SetUserinfoFromToken(ctx context.Context, info *oidc.UserInfo, id, subject, _ string) error {
	user, err := s.repo.ResolveAccessToken(ctx, id, subject, s.now, s.idle)
	if err != nil {
		return err
	}
	info.Subject = user.ID
	info.PreferredUsername = user.Username
	return nil
}

func (*storage) SetIntrospectionFromToken(context.Context, *oidc.IntrospectionResponse, string, string, string) error {
	return errors.New("not supported")
}
func (*storage) GetPrivateClaimsFromScopes(context.Context, string, string, []string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (*storage) GetKeyByIDAndClientID(context.Context, string, string) (*jose.JSONWebKey, error) {
	return nil, errors.New("not supported")
}
func (*storage) ValidateJWTProfileScopes(context.Context, string, []string) ([]string, error) {
	return nil, errors.New("not supported")
}
func (s *storage) Health(ctx context.Context) error { return s.repo.Ping(ctx) }

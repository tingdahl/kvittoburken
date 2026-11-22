// Package invitations implements single-use company invitation links backed by goutils/invitations.
package invitations

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bokforing/companies"
	"bokforing/users"

	goutilsauth "github.com/tingdahl/goutils/auth"
	"github.com/tingdahl/goutils/config"
	goutilsinv "github.com/tingdahl/goutils/invitations"
	"github.com/tingdahl/goutils/storage"
	"github.com/tingdahl/goutils/storage/docstore"
)

// Re-exported error definitions from goutils/invitations.
var (
	ErrInvalidLink        = goutilsinv.ErrInvalidLink
	ErrInvitationUsed     = goutilsinv.ErrInvitationUsed
	ErrAlreadyMember      = goutilsinv.ErrAlreadyMember
	ErrInvitationNotFound = goutilsinv.ErrInvitationNotFound
	ErrTooManyInvitations = goutilsinv.ErrTooManyInvitations
)

// Re-exported constants from goutils/invitations.
const (
	MaxPendingInvitations = goutilsinv.DefaultMaxPendingInvitations

	ParamInvite        = goutilsinv.ParamInvite
	ParamInviteResult  = goutilsinv.ParamInviteResult
	ParamInviteTarget  = goutilsinv.ParamInviteTarget
	ParamInviteCompany = goutilsinv.ParamInviteCompany

	InviteResultAccepted = goutilsinv.InviteResultAccepted
	InviteResultUsed     = goutilsinv.InviteResultUsed
	InviteResultInvalid  = goutilsinv.InviteResultInvalid
	InviteResultExpired  = goutilsinv.InviteResultExpired
)

// Re-exported types from goutils/invitations.
type View = goutilsinv.InvitationView
type Info = goutilsinv.InvitationInfo
type Result = goutilsinv.InvitationResult

// Init initializes the invitations package with the given storage client.
func Init(store storage.StorageClient, prefix string, opts ...docstore.RepositoryOption) error {
	return goutilsinv.Init(store, prefix, opts...)
}

// ResetForTesting resets the package state for testing.
func ResetForTesting() {
	goutilsinv.ResetForTesting()
}

// Service creates, lists, revokes and accepts company invitations.
type Service struct {
	TokenManager *goutilsauth.InvitationTokenManager
	Users        *users.UsersClient
}

// NewService creates an invitation service.
func NewService(tm *goutilsauth.InvitationTokenManager, uc *users.UsersClient) *Service {
	return &Service{TokenManager: tm, Users: uc}
}

// Create records a new invitation for the company and returns it with a signed link.
func (s *Service) Create(ctx context.Context, companyID int64, email, createdByUserID string, role users.Role) (*View, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	if existing := s.Users.GetUserByEmail(email); existing != nil {
		for _, right := range existing.CompanyRights {
			if right.CompanyID == companyID {
				return nil, ErrAlreadyMember
			}
		}
	}

	client, err := goutilsinv.GetInvitationsClient(ctx, companyID)
	if err != nil {
		return nil, err
	}

	inv, err := client.Create(ctx, email, createdByUserID, int32(role), goutilsinv.DefaultInvitationLifetime)
	if err != nil {
		return nil, err
	}
	return s.view(companyID, inv)
}

// List returns the company's pending invitations, each with a freshly signed link.
func (s *Service) List(ctx context.Context, companyID int64) ([]*View, error) {
	client, err := goutilsinv.GetInvitationsClient(ctx, companyID)
	if err != nil {
		return nil, err
	}

	list, err := client.List(ctx)
	if err != nil {
		return nil, err
	}
	views := make([]*View, 0, len(list))
	for _, inv := range list {
		v, err := s.view(companyID, inv)
		if err != nil {
			return nil, err
		}
		views = append(views, v)
	}
	return views, nil
}

// Revoke deletes a pending invitation; all links for it stop working immediately.
func (s *Service) Revoke(ctx context.Context, companyID int64, invitationID string) error {
	client, err := goutilsinv.GetInvitationsClient(ctx, companyID)
	if err != nil {
		return err
	}
	if err := client.Revoke(ctx, invitationID); err != nil {
		if errors.Is(err, goutilsinv.ErrInvitationNotFound) {
			return ErrInvitationUsed
		}
		return err
	}
	return nil
}

// Inspect validates a link and returns public information about the pending invitation.
func (s *Service) Inspect(ctx context.Context, token string) (*Info, error) {
	claims, inv, err := s.lookup(ctx, token)
	if err != nil {
		return nil, err
	}
	name := fmt.Sprintf("Företag %d", claims.TenantID)
	if c := companies.GetCompany(claims.TenantID); c != nil && c.Data.Name != "" {
		name = c.Data.Name
	}
	return &Info{
		TargetID:        claims.TenantID,
		TenantID:        claims.TenantID,
		TargetName:      name,
		TenantName:      name,
		InvitedEmail:    inv.Email,
		ExpiresAtUnixMs: inv.ExpiresAtUnixMs,
	}, nil
}

// Accept consumes the invitation referenced by the link and grants the invited role to userID.
func (s *Service) Accept(ctx context.Context, token, userID string) (*Result, error) {
	claims, err := s.verify(token)
	if err != nil {
		return nil, err
	}
	if s.Users.GetUserByID(userID) == nil {
		return nil, errors.New("user not found")
	}

	client, err := goutilsinv.GetInvitationsClient(ctx, claims.TenantID)
	if err != nil {
		return nil, err
	}

	inv, err := client.Consume(ctx, claims.ID)
	if err != nil {
		if errors.Is(err, goutilsinv.ErrInvitationNotFound) {
			return nil, ErrInvitationUsed
		}
		return nil, err
	}

	role := users.Role(inv.Role)
	if err := s.Users.SetCompanyRole(ctx, userID, claims.TenantID, role); err != nil {
		return nil, fmt.Errorf("invitation consumed but granting role failed: %w", err)
	}

	name := fmt.Sprintf("Företag %d", claims.TenantID)
	if c := companies.GetCompany(claims.TenantID); c != nil && c.Data.Name != "" {
		name = c.Data.Name
	}
	return &Result{
		TargetID:   claims.TenantID,
		TenantID:   claims.TenantID,
		TargetName: name,
		TenantName: name,
	}, nil
}

func (s *Service) verify(token string) (*goutilsauth.InvitationClaims, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, ErrInvalidLink
	}
	if s.TokenManager == nil {
		return nil, errors.New("invitation token manager not configured")
	}
	claims, err := s.TokenManager.VerifyInvitationToken(token)
	if err != nil || claims == nil || claims.ID == "" || claims.TenantID <= 0 {
		return nil, ErrInvalidLink
	}
	return claims, nil
}

func (s *Service) lookup(ctx context.Context, token string) (*goutilsauth.InvitationClaims, *goutilsinv.InvitationProto, error) {
	claims, err := s.verify(token)
	if err != nil {
		return nil, nil, err
	}
	client, err := goutilsinv.GetInvitationsClient(ctx, claims.TenantID)
	if err != nil {
		return nil, nil, ErrInvitationUsed
	}
	inv, err := client.Get(ctx, claims.ID)
	if err != nil {
		return nil, nil, ErrInvitationUsed
	}
	return claims, inv, nil
}

func (s *Service) view(companyID int64, inv *goutilsinv.InvitationProto) (*View, error) {
	if s.TokenManager == nil {
		return nil, errors.New("invitation token manager not configured")
	}
	token, err := s.TokenManager.MintInvitationToken(inv.Id, companyID, time.UnixMilli(inv.ExpiresAtUnixMs))
	if err != nil {
		return nil, fmt.Errorf("failed to sign invitation link: %w", err)
	}
	return &View{
		ID:              inv.Id,
		Email:           inv.Email,
		CreatedByUserID: inv.CreatedByUserId,
		CreatedAtUnixMs: inv.CreatedAtUnixMs,
		ExpiresAtUnixMs: inv.ExpiresAtUnixMs,
		TargetID:        companyID,
		Role:            inv.Role,
		InviteToken:     token,
		InviteURL:       LinkURL(token),
	}, nil
}

// LinkURL builds the application URL for an invitation token.
func LinkURL(token string) string {
	appURL := strings.TrimRight(config.Config().GetConfigString("APP_URL"), "/")
	return goutilsinv.BuildInviteURL(appURL, "", token)
}

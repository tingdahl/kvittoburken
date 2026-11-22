package notifications

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"

	"github.com/tingdahl/goutils/config"
	"github.com/tingdahl/goutils/email"
)

// DefaultFrom returns the sender address configured in EMAIL_FROM.
func DefaultFrom() email.Address {
	fromStr := strings.TrimSpace(config.Config().GetConfigString("EMAIL_FROM"))
	parsed, err := mail.ParseAddress(fromStr)
	if err != nil || parsed == nil || parsed.Address == "" {
		return email.NewAddress(fromStr, "Kvittoburken")
	}
	return email.NewAddress(parsed.Address, parsed.Name)
}

func getAppURL() string {
	return strings.TrimRight(config.Config().GetConfigString("APP_URL"), "/")
}

// SendCompanyInvitationEmail sends an invitation email to a newly invited user.
// Returns nil if EMAIL_FROM or email history storage is not configured.
func SendCompanyInvitationEmail(ctx context.Context, companyID int64, companyName, inviterName, inviterEmail, inviteeEmail, roleName, inviteID, inviteURL string) error {
	if companyID <= 0 || strings.TrimSpace(inviteeEmail) == "" || strings.TrimSpace(inviteURL) == "" {
		return nil
	}
	from := DefaultFrom()
	if strings.TrimSpace(from.Email) == "" {
		return nil
	}
	hc, err := email.GetHistoryClient(ctx, companyID)
	if err != nil {
		return fmt.Errorf("notifications: failed to get history client: %w", err)
	}

	appURL := getAppURL()
	data := map[string]any{
		"AppURL":       appURL,
		"CompanyName":  companyName,
		"InviterName":  inviterName,
		"InviterEmail": inviterEmail,
		"RoleName":     roleName,
		"InviteURL":    inviteURL,
	}

	rec := email.NewAddress(inviteeEmail, "")
	dedupKey := fmt.Sprintf("company_invitation_%d_%s", companyID, inviteID)

	_, err = hc.SendTemplate(ctx, email.SendTemplateRequest{
		TemplateID:       TemplateCompanyInvitation,
		From:             &from,
		Recipient:        rec,
		Data:             data,
		DeduplicationKey: dedupKey,
	})
	if err != nil && !errors.Is(err, email.ErrAlreadySent) && !errors.Is(err, email.ErrCurrentlyClaimed) {
		return err
	}
	return nil
}

package notifications

import (
	"github.com/tingdahl/goutils/email"
)

const (
	// TemplateCompanyInvitation is the template ID for company_invitation.md.
	TemplateCompanyInvitation = "company_invitation"
)

// RegisterGeneratedTemplates registers all precompiled email templates into goutils/email registry.
func RegisterGeneratedTemplates() {
	email.MustRegisterTemplate(email.TemplateDef{
		ID:      TemplateCompanyInvitation,
		Subject: `Inbjudan till {{.CompanyName}} på Kvittoburken`,
		HTML: `<!DOCTYPE html>
<html lang="sv">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <meta name="color-scheme" content="light dark">
  <meta name="supported-color-schemes" content="light dark">
  <title>Kvittoburken</title>
  <style>
    :root {
      color-scheme: light dark;
      supported-color-schemes: light dark;
    }
    body {
      margin: 0;
      padding: 0;
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Helvetica, Arial, sans-serif;
      font-size: 16px;
      line-height: 1.6;
      color: #3f3f46;
      background-color: #f4f4f5;
      -webkit-font-smoothing: antialiased;
    }
    .wrapper {
      width: 100%;
      background-color: #f4f4f5;
      padding: 36px 16px;
    }
    .content-box {
      max-width: 580px;
      margin: 0 auto;
      background-color: #ffffff;
      border: 1px solid #e4e4e7;
      border-radius: 12px;
    }
    .content-cell {
      padding: 36px 32px;
    }
    .header {
      margin-bottom: 24px;
      padding-bottom: 16px;
      border-bottom: 1px solid #e4e4e7;
    }
    .brand {
      font-size: 20px;
      font-weight: 700;
      color: #09090b;
      text-decoration: none;
    }
    .brand-accent {
      color: #3b82f6;
    }
    h1 {
      font-size: 22px;
      font-weight: 700;
      color: #09090b;
      margin-top: 0;
      margin-bottom: 16px;
      line-height: 1.3;
    }
    p {
      margin-top: 0;
      margin-bottom: 16px;
      color: #3f3f46;
    }
    .footer {
      max-width: 580px;
      margin: 20px auto 0;
      text-align: center;
      font-size: 13px;
      color: #71717a;
    }
  </style>
</head>
<body>
  <div class="wrapper">
    <table class="content-box" role="presentation" width="100%" cellspacing="0" cellpadding="0">
      <tr>
        <td class="content-cell">
          <div class="header">
            <a href="{{.AppURL}}" class="brand">Kvitto<span class="brand-accent">burken</span></a>
          </div>
          <h1>Du har blivit inbjuden till Kvittoburken</h1>
<p>Hej,</p>
<p>{{if .InviterName}}<strong>{{.InviterName}}</strong>{{else}}En administratör{{end}} har bjudit in dig till företaget <strong>{{.CompanyName}}</strong> på Kvittoburken med rollen <strong>{{.RoleName}}</strong>.</p>
<p>För att acceptera inbjudan och ansluta ditt konto, klicka på länken nedan:</p>
<p><a href="{{.InviteURL}}" class="btn" style="display: inline-block; background-color: #2563eb; color: #ffffff; text-decoration: none; padding: 12px 24px; border-radius: 6px; font-weight: 600;">Acceptera inbjudan</a></p>
<p><em>Obs: Denna engångslänk är giltig i 7 dagar.</em></p>
<p>Om du inte förväntade dig denna inbjudan kan du bortse från detta mejl.</p>
        </td>
      </tr>
    </table>
    <div class="footer">
      &copy; Kvittoburken
    </div>
  </div>
</body>
</html>`,
		Text: `Du har blivit inbjuden till Kvittoburken

Hej,

{{if .InviterName}}{{.InviterName}}{{else}}En administratör{{end}} har bjudit in dig till företaget {{.CompanyName}} på Kvittoburken med rollen {{.RoleName}}.

För att acceptera inbjudan och ansluta ditt konto, klicka på länken nedan:

Acceptera inbjudan: {{.InviteURL}}

Obs: Denna engångslänk är giltig i 7 dagar.

Om du inte förväntade dig denna inbjudan kan du bortse från detta mejl.`,
	})
}

---
id: company_invitation
subject: "Inbjudan till {{.CompanyName}} på Kvittoburken"
---
# Du har blivit inbjuden till Kvittoburken

Hej,

{{if .InviterName}}**{{.InviterName}}**{{else}}En administratör{{end}} har bjudit in dig till företaget **{{.CompanyName}}** på Kvittoburken med rollen **{{.RoleName}}**.

För att acceptera inbjudan och ansluta ditt konto, klicka på länken nedan:

<a href="{{.InviteURL}}" class="btn">Acceptera inbjudan</a>

*Obs: Denna engångslänk är giltig i 7 dagar.*

Om du inte förväntade dig denna inbjudan kan du bortse från detta mejl.

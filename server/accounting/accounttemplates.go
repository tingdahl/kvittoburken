package accounting

import "bokforing/accounting/bastemplates"

// TemplateAccount represents a single account template from the BAS kontoplan.
type TemplateAccount = bastemplates.TemplateAccount

// BASKontoplan is a comprehensive list of standard accounts in the Swedish BAS kontoplan.
var BASKontoplan = bastemplates.BASKontoplan

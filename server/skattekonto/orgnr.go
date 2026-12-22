package skattekonto

import (
	"strings"
	"unicode"
)

// NormalizeCorporationOrgNr validates a Swedish corporation organisationsnummer
// and returns it in the 12-digit "16NNNNNNNNNN" format expected by Skatteverket's omfragad parameter.
func NormalizeCorporationOrgNr(legalID string) (string, error) {
	var b strings.Builder
	b.Grow(len(legalID))
	for _, r := range legalID {
		if unicode.IsSpace(r) || r == '-' {
			continue
		}
		if r < '0' || r > '9' {
			return "", ErrInvalidOrgNr
		}
		b.WriteRune(r)
	}

	digits := b.String()
	var tenDigits string
	switch len(digits) {
	case 10:
		tenDigits = digits
	case 12:
		if !strings.HasPrefix(digits, "16") {
			return "", ErrInvalidOrgNr
		}
		tenDigits = digits[2:]
	default:
		return "", ErrInvalidOrgNr
	}

	if !passesLuhn(tenDigits) {
		return "", ErrInvalidOrgNr
	}

	return "16" + tenDigits, nil
}

func passesLuhn(digits string) bool {
	sum := 0
	for i := 0; i < len(digits); i++ {
		d := int(digits[i] - '0')
		if i%2 == 0 {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return sum%10 == 0
}

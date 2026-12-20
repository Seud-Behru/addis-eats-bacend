package validator

import "regexp"

// Ethiopian mobile: 09 or 07, then eight digits.
//
//	accepted: 0911223344, 0712345678
//	refused:  911223344 (no leading 0), 09112233445 (11 digits),
//	          +251911223344 and "0911 22 33 44" (normalise BEFORE validating)
//
// MustCompile at package level: compiled once at startup, not on every request.
var PhoneRx = regexp.MustCompile(`^0[79][0-9]{8}$`)

package querying

import "strings"

// csvFormulaChars are the leading characters spreadsheets interpret as the
// start of a formula (OWASP CSV Injection).
const csvFormulaChars = "=+-@"

// SanitizeCSVCell neutralizes spreadsheet formula injection in an
// attacker-influenced text value: a value that starts with a formula
// character, optionally preceded by whitespace, is prefixed with a single
// quote so spreadsheets treat it as literal text. It is applied to string
// values only — numbers rendered from numeric types are not affected.
func SanitizeCSVCell(s string) string {
	if s == "" {
		return s
	}
	if strings.ContainsAny(s[:1], "=+-@\t\r") {
		return "'" + s
	}
	trimmed := strings.TrimLeft(s, " \t\r\n")
	if trimmed != "" && strings.ContainsAny(trimmed[:1], csvFormulaChars) {
		return "'" + s
	}
	return s
}

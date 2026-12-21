package semantic

import (
	"strings"
	"testing"
)

// FuzzExpression feeds arbitrary text to the derived-measure DSL parser. It
// must never panic, must refuse every sequence that could read as SQL, and
// whatever it accepts must be a tree of numbers and identifier references
// only — so a formula can never carry SQL into a compiled query.
func FuzzExpression(f *testing.F) {
	for _, seed := range []string{
		"total_cents_sum / row_count", "(a + b) * 2", "-a", "1.5 * x", "a + b + c",
		"a; DROP TABLE orders; --", "a' OR '1'='1", "a || b", "a /* b */", "a ` b", "a \" b", "a \\ b",
		"", " ", "(", "()", "1 +", "+", "*", "1 2", "a.b", "статус", "0.1.2", "99999999999999999999999999999999999999999",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, formula string) {
		if len(formula) > 1<<16 {
			t.Skip("oversized")
		}
		node, err := ParseExpression(formula)
		if err != nil {
			return
		}
		if node == nil {
			t.Fatalf("%q parsed to a nil tree", formula)
		}
		for _, banned := range []string{"--", "/*", "*/", ";", "||", "`", "\\", "'", "\""} {
			if strings.Contains(formula, banned) {
				t.Fatalf("%q contains %q and must not parse", formula, banned)
			}
		}
		// Everything the tree references is a bare identifier.
		for _, name := range CollectIdents(node) {
			if name == "" || strings.ContainsAny(name, ".#'\"`()[];") {
				t.Fatalf("%q yielded identifier %q", formula, name)
			}
			for i, r := range name {
				letter := r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
				digit := r >= '0' && r <= '9'
				if !letter && (i == 0 || !digit) {
					t.Fatalf("%q yielded identifier %q", formula, name)
				}
			}
		}
		assertLeavesAreNumbersOrIdents(t, node)
	})
}

func assertLeavesAreNumbersOrIdents(t *testing.T, node ExprNode) {
	t.Helper()
	switch n := node.(type) {
	case ExprNumber, ExprIdent:
	case ExprUnary:
		assertLeavesAreNumbersOrIdents(t, n.Operand)
	case ExprBinary:
		assertLeavesAreNumbersOrIdents(t, n.Left)
		assertLeavesAreNumbersOrIdents(t, n.Right)
	default:
		t.Fatalf("unexpected node %T", node)
	}
}

package formatter_test

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/formatter"
)

// randomBody is a DO block of nested blocks, IFs, loops and CASEs with comments; messy gives its
// lines random indentation and blank lines.
func randomBody(seed int, messy bool) string {
	r := rand.New(rand.NewSource(int64(seed)))
	var b strings.Builder
	ws := func() string {
		w := []string{"", "", "  ", "    ", "\t", "      "}[r.Intn(6)]
		if !messy {
			return ""
		}
		return w
	}
	nl := func() string { return []string{"\n", "\n", "\n", "\n", "\n\n"}[r.Intn(5)] }
	emit := func(s string) {
		if r.Intn(10) == 0 {
			b.WriteString(ws() + []string{"-- c", "/* c\n   d */", "-- begin"}[r.Intn(3)] + "\n")
		}
		b.WriteString(ws() + s + nl())
	}
	var stmt func(d int)
	var block func(d int)
	stmt = func(d int) {
		k := r.Intn(9)
		if d > 3 {
			k = r.Intn(3)
		}
		switch k {
		case 0:
			emit("null;")
		case 1:
			emit("update t\n" + ws() + "set a = 1\n" + ws() + "where b = 2;")
		case 2:
			emit("x := 2;")
		case 3:
			emit("if x > 0 then")
			stmt(d + 1)
			if r.Intn(2) == 0 {
				emit("else")
				stmt(d + 1)
			}
			emit("end if;")
		case 4:
			emit("for i in 1..2 loop")
			stmt(d + 1)
			emit("end loop;")
		case 5:
			emit("case x")
			emit("when 1 then")
			stmt(d + 1)
			emit("else")
			stmt(d + 1)
			emit("end case;")
		case 6:
			emit("raise exception 'a\n  b';")
		default:
			block(d + 1)
		}
	}
	block = func(d int) {
		if r.Intn(8) == 0 {
			emit("<<l>>")
		}
		if r.Intn(3) == 0 {
			emit("declare")
			emit("y int;")
		}
		emit("begin")
		for i := r.Intn(3); i >= 0; i-- {
			stmt(d)
		}
		if r.Intn(3) == 0 {
			emit([]string{"exception", "exception when others then"}[r.Intn(2)])
			if !strings.HasSuffix(strings.TrimSpace(b.String()), "then") {
				emit("when others then")
			}
			stmt(d)
		}
		emit("end;")
	}
	b.WriteString("do $$\n")
	block(0)
	b.WriteString("$$;\n")
	return b.String()
}

// Formatting nested PL/pgSQL blocks twice gives the same as once, whatever the input looks like.
func TestRandomNestedBlocksAreStable(t *testing.T) {
	var cfgs []*config.Config
	for _, name := range []string{"ai", "modern", "postgresql"} {
		for _, mode := range []config.BodyIndentMode{"", config.BodyIndentIndent, config.BodyIndentNone} {
			c, err := config.Load("../templates/" + name + ".yaml")
			if err != nil {
				t.Fatal(err)
			}
			if mode != "" {
				c.Layout.DollarQuote.PLpgSQL.BeginBody.Indent = mode
				c.Layout.DollarQuote.PLpgSQL.BeginBody.BlankLineBefore = config.BlankLineAdd
				c.Layout.DollarQuote.PLpgSQL.Declare.Indent = config.BodyIndentIndent
			}
			cfgs = append(cfgs, c)
		}
	}
	seeds := 150
	if testing.Short() {
		seeds = 25
	}
	for seed := range seeds {
		src := randomBody(seed, seed%2 == 0)
		for i, c := range cfgs {
			first, err := formatter.Format(src, c)
			if err != nil {
				t.Fatalf("seed %d, config %d: %v\n%s", seed, i, err, src)
			}
			if second, err := formatter.Format(first, c); err != nil || second != first {
				t.Fatalf("seed %d, config %d is not stable (%v)\n%s", seed, i, err, src)
			}
		}
	}
}

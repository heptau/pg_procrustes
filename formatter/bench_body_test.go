package formatter_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/formatter"
)

// A long body took quadratic time: every statement searched the whole body before it again.
func BenchmarkLongPLpgSQLBody(b *testing.B) {
	c, err := config.Load("../templates/postgresql.yaml")
	if err != nil {
		b.Fatal(err)
	}
	var sb strings.Builder
	sb.WriteString("do $$ begin\n")
	for i := 0; i < 4000; i++ {
		fmt.Fprintf(&sb, "if x then perform f(%d); end if;\n", i)
	}
	sb.WriteString("end $$;\n")
	for i := 0; i < b.N; i++ {
		if _, err := formatter.Format(sb.String(), c); err != nil {
			b.Fatal(err)
		}
	}
}

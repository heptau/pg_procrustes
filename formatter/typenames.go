package formatter

import (
	"strings"

	pg_query "github.com/pganalyze/pg_query_go/v6"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Data types are told from keywords and names by the parse tree: a TypeName node says that the name
// at its location is a type (`a name`, `x::regclass`), where `name` in `select name from t` is a
// column. The scanner cannot tell: `name` is a keyword (unreserved), `regclass` is an identifier.
//
// Only the names of the types PostgreSQL ships (builtinTypeNames, with dataTypeNames) are taken as
// data types; the types of the user (enums, domains, extension types) keep their spelling, as
// before, because data_types.case would shout `order_status` as `ORDER_STATUS`.

// typeLoc is the position of a TypeName node: where its name starts.
type typeLoc struct{ loc int }

// builtinTypeNames are the built-in types that are no keywords of the scanner's type list
// (dataTypeNames has the others).
var builtinTypeNames = map[string]bool{
	"name": true, "regclass": true, "regproc": true, "regprocedure": true, "regoper": true,
	"regoperator": true, "regtype": true, "regrole": true, "regnamespace": true, "regconfig": true,
	"regdictionary": true, "regcollation": true, "xid": true, "xid8": true, "cid": true, "tid": true,
	"pg_lsn": true, "pg_snapshot": true, "txid_snapshot": true, "jsonpath": true, "bpchar": true,
	"int2vector": true, "oidvector": true,
	"int4range": true, "int8range": true, "numrange": true, "tsrange": true, "tstzrange": true, "daterange": true,
	"int4multirange": true, "int8multirange": true, "nummultirange": true, "tsmultirange": true,
	"tstzmultirange": true, "datemultirange": true, "anymultirange": true,
	"anycompatible": true, "anycompatiblearray": true, "anycompatiblenonarray": true,
	"anycompatiblerange": true, "anycompatiblemultirange": true,
	"language_handler": true, "fdw_handler": true, "index_am_handler": true, "tsm_handler": true,
	"table_am_handler": true, "event_trigger": true, "internal": true,
	"pg_node_tree": true, "pg_ndistinct": true, "pg_dependencies": true, "pg_mcv_list": true,
	"pg_ddl_command": true,
}

// collectTypeNames records every TypeName node of the tree (the generic walk does not reach the
// type of a cast or a column in every node it handles itself).
func collectTypeNames(m protoreflect.Message, pos *astPositions) {
	if tn, ok := m.Interface().(*pg_query.TypeName); ok {
		if !tn.PctType && tn.Location >= 0 && len(tn.Names) > 0 {
			pos.typeLocs = append(pos.typeLocs, typeLoc{loc: int(tn.Location)})
		}
	}
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.IsMap():
		case fd.IsList():
			if fd.Message() != nil {
				l := v.List()
				for i := 0; i < l.Len(); i++ {
					collectTypeNames(l.Get(i).Message(), pos)
				}
			}
		case fd.Message() != nil:
			collectTypeNames(v.Message(), pos)
		}
		return true
	})
}

// isOptionValue reports whether tokens[i] is the value of an option (name = value), which the grammar
// reads as a type name whatever it is: WITH (fastupdate = off).
func isOptionValue(tokens []rawToken, i int) bool {
	return i >= 2 && tokens[i-1].text == "=" && !nameOptions[strings.ToLower(tokens[i-2].text)]
}

// resolveTypes turns the TypeName locations into the tokens that name a built-in type.
func (p *astPositions) resolveTypes(tokens []rawToken) {
	if len(p.typeLocs) == 0 {
		return
	}
	byStart := make(map[int]int, len(tokens))
	for i, t := range tokens {
		byStart[t.start] = i
	}
	for _, tl := range p.typeLocs {
		i, ok := byStart[tl.loc]
		if !ok {
			continue
		}
		// schema.name: the type is the last name of the chain, and only pg_catalog's are built in
		if i+2 < len(tokens) && tokens[i+1].text == "." {
			if !strings.EqualFold(tokens[i].text, "pg_catalog") {
				continue
			}
			for i+2 < len(tokens) && tokens[i+1].text == "." {
				i += 2
			}
		}
		low := strings.ToLower(tokens[i].text)
		if low == "setof" && i+1 < len(tokens) {
			i++
			low = strings.ToLower(tokens[i].text)
		}
		if !builtinTypeNames[low] && !dataTypeNames[low] {
			if tokens[i].kind == pg_query.KeywordKind_UNRESERVED_KEYWORD && low != "double" && !isOptionValue(tokens, i) {
				p.names[tokens[i].start] = true // (a type of the user that is spelled like a keyword: cube)
			}
			continue
		}
		if p.types == nil {
			p.types = map[int]bool{}
		}
		p.types[tokens[i].start] = true
	}
}

// resolveDeclareTypes marks the built-in types of the declarations of a PL/pgSQL body
// (`DECLARE x name; y constant regclass := …;`): the declaration section is no SQL, so the tree has
// no TypeName for them. The type is the word after the variable (and CONSTANT), up to a dot (a
// schema, or t.c%TYPE).
func resolveDeclareTypes(tokens []rawToken, pos *astPositions) {
	isComment := func(t rawToken) bool {
		return strings.HasPrefix(t.text, "--") || strings.HasPrefix(t.text, "/*")
	}
	next := func(i int) int { // the next token that is no comment
		for i++; i < len(tokens) && isComment(tokens[i]); i++ {
		}
		return i
	}
	declaring, itemStart := false, false
	for i := 0; i < len(tokens); i++ {
		if isComment(tokens[i]) {
			continue
		}
		switch w := strings.ToLower(tokens[i].text); {
		case w == "declare":
			declaring, itemStart = true, true
			continue
		case w == "begin":
			declaring, itemStart = false, false
			continue
		case w == ";":
			itemStart = declaring
			continue
		}
		if !declaring || !itemStart {
			continue
		}
		itemStart = false
		j := next(i) // the word after the variable
		if j >= len(tokens) {
			return
		}
		if strings.EqualFold(tokens[j].text, "constant") {
			j = next(j)
		}
		if j >= len(tokens) {
			return
		}
		if k := next(j); k < len(tokens) && tokens[k].text == "." {
			continue // a schema-qualified name or t.c%TYPE
		}
		low := strings.ToLower(tokens[j].text)
		if builtinTypeNames[low] || dataTypeNames[low] {
			if pos.types == nil {
				pos.types = map[int]bool{}
			}
			pos.types[tokens[j].start] = true
		} else if tokens[j].kind == pg_query.KeywordKind_UNRESERVED_KEYWORD && low != "double" && low != "alias" && low != "cursor" &&
			low != "no" && low != "scroll" && low != "insensitive" {
			pos.names[tokens[j].start] = true
		}
	}
}

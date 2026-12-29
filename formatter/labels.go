package formatter

import "strings"

// labelFunctions are the constructs of the grammar in which AS (and NAME in xmlelement and xmlpi) is
// followed by a name of an element, attribute or path variable.
var labelFunctions = map[string]bool{
	"xmlelement": true, "xmlforest": true, "xmlattributes": true, "xmlnamespaces": true, "xmltable": true,
	"json_table": true, "json_exists": true, "json_query": true, "json_value": true,
}

// markXMLJSONLabels registers the names of XML and JSON constructs as columns: they are no
// data types however they are spelled (PASSING i AS int), and their AS is part of the syntax
// (aliases.as: remove must keep it, aliases.as: add has nothing to add).
func markXMLJSONLabels(tokens []rawToken, pos *astPositions) {
	var open []string // the word in front of every open parenthesis
	prev := [2]string{}
	for _, tok := range tokens {
		if isCommentText(tok.text) {
			continue
		}
		word := strings.ToLower(tok.text)
		switch word {
		case "(":
			open = append(open, prev[1])
		case ")":
			if len(open) > 0 {
				open = open[:len(open)-1]
			}
		}
		isLabel := prev[1] == "as" && inLabelContext(open) ||
			prev[1] == "name" && prev[0] == "(" && len(open) > 0 && (open[len(open)-1] == "xmlelement" || open[len(open)-1] == "xmlpi")
		if isLabel {
			delete(pos.aliases, tok.start)
			if !strings.HasPrefix(tok.text, `"`) { // (a quoted name keeps its quotes and spelling)
				pos.columns[tok.start] = true
			}
		}
		prev = [2]string{prev[1], word}
	}
}

// inLabelContext reports whether an AS inside these parentheses names something: the nearest of
// them that says so is one of labelFunctions, not a CAST (whose AS is followed by a type).
func inLabelContext(open []string) bool {
	for i := len(open) - 1; i >= 0; i-- {
		switch {
		case open[i] == "cast" || open[i] == "treat" || open[i] == "xmlserialize":
			return false
		case labelFunctions[open[i]]:
			return true
		}
	}
	return false
}

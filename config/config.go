// Package config defines configuration structures, defaults, loading, and validation for pg_procrustes.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type CaseRule string

const (
	CaseUpper CaseRule = "upper"
	CaseLower CaseRule = "lower"
	// CaseCapitalize upper-cases the first letter of every word and lower-cases the
	// rest (order_items → Order_items, character varying → Character Varying).
	CaseCapitalize CaseRule = "capitalize"
	CasePreserve   CaseRule = "preserve"
)

// SyntaxErrorMode controls what happens when the input is not valid PostgreSQL.
type SyntaxErrorMode string

const (
	// SyntaxErrorFail refuses to format input that does not parse: no output, an
	// error that names every offending statement (default).
	SyntaxErrorFail SyntaxErrorMode = "fail"
	// SyntaxErrorSkip formats the statements that parse and leaves the ones that do
	// not exactly as written, reporting them as warnings.
	SyntaxErrorSkip SyntaxErrorMode = "skip"
	// SyntaxErrorIgnore applies the token-level rules to everything without checking
	// the syntax. The semantic guarantees only hold for valid SQL.
	SyntaxErrorIgnore SyntaxErrorMode = "ignore"
)

// OutputCheckMode controls the check that formatting did not change what the SQL means.
type OutputCheckMode string

const (
	// OutputCheckFail compares the parse tree of the result with that of the input (PostgreSQL's own
	// parser) and refuses to produce a result whose tree differs: nothing is written, an error names
	// the statement and what changed (default).
	OutputCheckFail OutputCheckMode = "fail"
	// OutputCheckSkip compares per statement: a statement whose result would have another tree is
	// left exactly as written and reported as a warning; the others are formatted.
	OutputCheckSkip OutputCheckMode = "skip"
	// OutputCheckOff does not compare.
	OutputCheckOff OutputCheckMode = "off"
)

// TypeForm controls canonical form of data type names.
type TypeForm string

const (
	// TypeFormPreserve leaves the type name unchanged.
	TypeFormPreserve TypeForm = "preserve"
	// TypeFormLong expands to the full SQL standard name: "character varying", "double precision", …
	TypeFormLong TypeForm = "long"
	// TypeFormShort collapses to the shortest alias: "varchar", "float8", "int", …
	TypeFormShort TypeForm = "short"
	// TypeFormLongNoSpace uses the long single-word form where possible, short where the long form
	// would contain a space: "integer", "bigint", "varchar" (not "character varying"), "timestamptz".
	TypeFormLongNoSpace TypeForm = "long_no_space"
)

// AliasAs controls the AS keyword before column/expression aliases.
type AliasAs string

const (
	AliasAsAdd      AliasAs = "add"      // always insert AS when missing
	AliasAsPreserve AliasAs = "preserve" // leave as-is
	AliasAsRemove   AliasAs = "remove"   // always remove AS
)

// TrailingWS controls trailing whitespace at the end of lines.
type TrailingWS string

const (
	TrailingWSStrip    TrailingWS = "strip"
	TrailingWSPreserve TrailingWS = "preserve"
)

// SemicolonMode controls trailing semicolons on statements.
type SemicolonMode string

const (
	SemicolonPreserve SemicolonMode = "preserve"
	SemicolonAdd      SemicolonMode = "add"
	SemicolonRemove   SemicolonMode = "remove"
)

// InequalityOp normalises the inequality operator.
type InequalityOp string

const (
	InequalityPreserve InequalityOp = "preserve"
	InequalityANSI     InequalityOp = "ansi" // <>
	InequalityC        InequalityOp = "c"    // !=
)

// PLpgSQLAssignment normalises the assignment operator of PL/pgSQL statements
// (x := 1 / x = 1) and of DECLARE defaults (v int := 0 / v int = 0).
type PLpgSQLAssignment string

const (
	AssignPreserve    PLpgSQLAssignment = "preserve"
	AssignColonEquals PLpgSQLAssignment = "colon_equals" // :=
	AssignEquals      PLpgSQLAssignment = "equals"       // =
)

// JoinForm controls whether JOIN keywords are written in short or long form.
type JoinForm string

const (
	JoinFormPreserve JoinForm = "preserve"
	JoinFormShort    JoinForm = "short" // JOIN, LEFT JOIN, RIGHT JOIN, FULL JOIN
	JoinFormLong     JoinForm = "long"  // INNER JOIN, LEFT OUTER JOIN, RIGHT OUTER JOIN, FULL OUTER JOIN
)

// OperatorSpacingMode controls spaces around symbolic binary operators.
type OperatorSpacingMode string

const (
	OperatorSpacingPreserve  OperatorSpacingMode = "preserve"
	OperatorSpacingNormalize OperatorSpacingMode = "normalize" // exactly one space on each side
	OperatorSpacingCompact   OperatorSpacingMode = "compact"   // no spaces around operators
)

// BlankLinesMode limits consecutive blank lines between statements.
type BlankLinesMode string

const (
	BlankLinesPreserve BlankLinesMode = "preserve"
	BlankLinesMax3     BlankLinesMode = "max_3"
	BlankLinesMax2     BlankLinesMode = "max_2"
	BlankLinesMax1     BlankLinesMode = "max_1"
)

// ParenSpacingMode controls spaces immediately inside parentheses.
type ParenSpacingMode string

const (
	ParenSpacingPreserve ParenSpacingMode = "preserve"
	ParenSpacingAdd      ParenSpacingMode = "add"
	ParenSpacingRemove   ParenSpacingMode = "remove"
)

// QuotedIdentMode controls removal of unnecessary double-quote wrappers.
type QuotedIdentMode string

const (
	QuotedIdentPreserve   QuotedIdentMode = "preserve"
	QuotedIdentRemoveSafe QuotedIdentMode = "remove_safe" // remove when safe (no spaces, all lowercase, not a reserved keyword)
)

// LineEndingMode controls the line endings of the output.
type LineEndingMode string

const (
	LineEndingPreserve LineEndingMode = "preserve" // keep the input's style (CRLF if it is mostly CRLF)
	LineEndingLF       LineEndingMode = "lf"       // \n
	LineEndingCRLF     LineEndingMode = "crlf"     // \r\n
)

// CommentSpaceMode controls the space after the -- of line comments.
type CommentSpaceMode string

const (
	CommentSpacePreserve CommentSpaceMode = "preserve"
	CommentSpaceAdd      CommentSpaceMode = "add" // --note → -- note
)

// CommentAlignMode controls the alignment of trailing line comments.
type CommentAlignMode string

const (
	CommentAlignPreserve CommentAlignMode = "preserve"
	CommentAlignAlign    CommentAlignMode = "align" // trailing -- comments of consecutive lines start in one column
	CommentAlignNone     CommentAlignMode = "none"  // exactly one space before every trailing -- comment
)

// CommentsCfg configures line comments.
type CommentsCfg struct {
	SpaceAfterMarker CommentSpaceMode `yaml:"space_after_marker"` // preserve | add
	AlignTrailing    CommentAlignMode `yaml:"align_trailing"`     // preserve | align | none
}

// StatementBreakMode controls statements that share a line (select 1; select 2;).
type StatementBreakMode string

const (
	StatementBreakPreserve StatementBreakMode = "preserve" // leave them where they are (default)
	StatementBreakAlways   StatementBreakMode = "always"   // every statement starts on its own line
)

// TrailingNewlineMode controls the trailing newline at end of output.
type TrailingNewlineMode string

const (
	TrailingNewlinePreserve TrailingNewlineMode = "preserve"
	TrailingNewlineAdd      TrailingNewlineMode = "add"
	TrailingNewlineStrip    TrailingNewlineMode = "strip"
)

// ArithmeticSpacingMode controls spaces around binary arithmetic operators
// (+ - * / % ^). Unary signs and wildcard asterisks are never touched.
type ArithmeticSpacingMode string

const (
	ArithmeticSpacingPreserve  ArithmeticSpacingMode = "preserve"  // leave spacing as written (default)
	ArithmeticSpacingNormalize ArithmeticSpacingMode = "normalize" // exactly one space on each side
	ArithmeticSpacingCompact   ArithmeticSpacingMode = "compact"   // no spaces around operators
)

// CommaSpacingMode controls spaces around commas.
type CommaSpacingMode string

const (
	CommaSpacingPreserve  CommaSpacingMode = "preserve"
	CommaSpacingNormalize CommaSpacingMode = "normalize" // space after comma, none before
	CommaSpacingCompact   CommaSpacingMode = "compact"   // no spaces around commas
)

// OrderAscMode controls explicit ASC in ORDER BY clauses.
type OrderAscMode string

const (
	OrderAscPreserve OrderAscMode = "preserve"
	OrderAscAdd      OrderAscMode = "add"
	OrderAscRemove   OrderAscMode = "remove"
)

// CastSpacingMode controls the blanks around the cast operator ::.
type CastSpacingMode string

const (
	CastSpacingPreserve CastSpacingMode = "preserve"
	CastSpacingRemove   CastSpacingMode = "remove" // x :: int → x::int
)

// PLpgSQLIntoMode controls where the INTO of a PL/pgSQL SELECT stands.
type PLpgSQLIntoMode string

const (
	PLpgSQLIntoPreserve  PLpgSQLIntoMode = "preserve"
	PLpgSQLIntoAfterList PLpgSQLIntoMode = "after_list" // SELECT INTO x * FROM t → SELECT * INTO x FROM t
)

// CastStyleMode controls CAST(x AS t) vs x::t form.
type CastStyleMode string

const (
	CastStylePreserve CastStyleMode = "preserve"
	CastStyleOperator CastStyleMode = "operator"
)

// NotInMode controls NOT IN vs <> ALL form.
type NotInMode string

const (
	NotInPreserve     NotInMode = "preserve"
	NotInNotIn        NotInMode = "not_in"
	NotInNotEqualsAll NotInMode = "not_equals_all"
)

// InlineSpacingMode controls normalization of horizontal whitespace between
// tokens on the same line. This only affects runs of spaces/tabs between
// tokens; it does not touch newlines, indentation, or inline comments.
type InlineSpacingMode string

const (
	InlineSpacingPreserve  InlineSpacingMode = "preserve"  // leave as-is (default)
	InlineSpacingNormalize InlineSpacingMode = "normalize" // collapse 2+ spaces to one
)

// SchemaQualMode controls schema qualification of object names.
type SchemaQualMode string

const (
	SchemaQualPreserve     SchemaQualMode = "preserve"
	SchemaQualRemovePublic SchemaQualMode = "remove_public" // remove "public." prefix
)

type BreakMode string

const (
	BreakPreserve BreakMode = "preserve"
	BreakNever    BreakMode = "never"
	BreakAlways   BreakMode = "always"
	BreakAuto     BreakMode = "auto"
)

// FirstItemMode controls where the first content item is placed when breaking.
type FirstItemMode string

const (
	// FirstItemBreak puts the first item on a new indented line (default).
	FirstItemBreak FirstItemMode = "break"
	// FirstItemInline keeps the first item on the same line as the clause keyword.
	FirstItemInline FirstItemMode = "inline"
)

type AlignMode string

const (
	AlignSame     AlignMode = "same"
	AlignIndent   AlignMode = "indent"
	AlignRight    AlignMode = "right"    // clauses.align only: "river" — keywords right-aligned, content hangs after them
	AlignPreserve AlignMode = "preserve" // content.align only: keep the indent the input uses
)

type IndentTypeVal string

const (
	IndentTypeSpaces IndentTypeVal = "spaces"
	IndentTypeTab    IndentTypeVal = "tab"
)

type IndentNormalizeVal string

const (
	IndentNormalizePreserve IndentNormalizeVal = "preserve"
	IndentNormalizeChange   IndentNormalizeVal = "change"
)

type IndentRemainderVal string

const (
	IndentRemainderKeep   IndentRemainderVal = "keep"
	IndentRemainderAdd    IndentRemainderVal = "add"
	IndentRemainderRemove IndentRemainderVal = "remove"
	IndentRemainderRound  IndentRemainderVal = "round"
)

type UnionBlankLine string

const (
	UnionBlankLinePreserve UnionBlankLine = "preserve"
	UnionBlankLineNone     UnionBlankLine = "none"
	UnionBlankLineBefore   UnionBlankLine = "before"
	UnionBlankLineAfter    UnionBlankLine = "after"
	UnionBlankLineBoth     UnionBlankLine = "both"
)

type ClauseRule struct {
	Break BreakMode `yaml:"break"`
	Align AlignMode `yaml:"align"`
}

type ContentRule struct {
	Break     BreakMode     `yaml:"break"`
	Align     AlignMode     `yaml:"align"`
	FirstItem FirstItemMode `yaml:"first_item"`
}

type IndentCfg struct {
	Size      int                `yaml:"size"`
	Type      IndentTypeVal      `yaml:"type"`
	Normalize IndentNormalizeVal `yaml:"normalize"`
	Remainder IndentRemainderVal `yaml:"remainder"`
}

type ClausesCfg struct {
	Break      BreakMode  `yaml:"break"`
	Align      AlignMode  `yaml:"align"`
	Into       ClauseRule `yaml:"into"`
	From       ClauseRule `yaml:"from"`
	Join       ClauseRule `yaml:"join"`
	Where      ClauseRule `yaml:"where"`
	GroupBy    ClauseRule `yaml:"group_by"`
	Having     ClauseRule `yaml:"having"`
	Window     ClauseRule `yaml:"window"` // WINDOW name AS (…) definitions
	OrderBy    ClauseRule `yaml:"order_by"`
	Limit      ClauseRule `yaml:"limit"`
	Offset     ClauseRule `yaml:"offset"`
	Values     ClauseRule `yaml:"values"`
	OnConflict ClauseRule `yaml:"on_conflict"`
	Set        ClauseRule `yaml:"set"`
	Using      ClauseRule `yaml:"using"`
	Returning  ClauseRule `yaml:"returning"`
	With       ClauseRule `yaml:"with"`
	Exception  ClauseRule `yaml:"exception"`
	Merge      ClauseRule `yaml:"merge"`    // MERGE INTO target
	MergeOn    ClauseRule `yaml:"merge_on"` // ON condition of a MERGE
	When       ClauseRule `yaml:"when"`     // WHEN [NOT] MATCHED … THEN action
}

type ContentCfg struct {
	Break         BreakMode     `yaml:"break"`
	Align         AlignMode     `yaml:"align"`
	FirstItem     FirstItemMode `yaml:"first_item"`
	SelectList    ContentRule   `yaml:"select_list"`
	WhereConds    ContentRule   `yaml:"where_conds"`
	HavingConds   ContentRule   `yaml:"having_conds"`
	JoinOn        ContentRule   `yaml:"join_on"`
	GroupList     ContentRule   `yaml:"group_list"`
	OrderList     ContentRule   `yaml:"order_list"`
	WindowList    ContentRule   `yaml:"window_list"` // WINDOW definitions (comma-split)
	SetList       ContentRule   `yaml:"set_list"`
	InsertColumns ContentRule   `yaml:"insert_columns"`
	ValuesList    ContentRule   `yaml:"values_list"`
	ReturningList ContentRule   `yaml:"returning_list"`
	WithList      ContentRule   `yaml:"with_list"`
	MergeOn       ContentRule   `yaml:"merge_on"`     // MERGE ON conditions (AND/OR split)
	WhenActions   ContentRule   `yaml:"when_actions"` // MERGE WHEN … THEN: break before the action

	CommaPosition           CommaPosition           `yaml:"comma_position"`            // end | start
	LogicalOperatorPosition LogicalOperatorPosition `yaml:"logical_operator_position"` // start | end
	JoinOnPosition          JoinOnPosition          `yaml:"join_on_position"`          // inline | newline

	// AlignAliases pads SELECT expressions so every AS lines up; AlignSet pads SET
	// targets so every = lines up. Both only act on lists the layout puts one item
	// per line (first_item: newline) and leave multi-line items alone.
	AlignAliases AlignItemsMode `yaml:"align_aliases"` // preserve | align | none
	AlignSet     AlignItemsMode `yaml:"align_set"`     // preserve | align | none

	// WrapExpressions breaks list items longer than line_length at the commas of their
	// first parenthesised group (function arguments, IN lists, rows).
	WrapExpressions WrapMode `yaml:"wrap_expressions"` // preserve | wrap
}

// WrapMode controls whether over-long items are wrapped.
type WrapMode string

const (
	WrapPreserve WrapMode = "preserve" // never wrap (default)
	WrapWrap     WrapMode = "wrap"     // wrap items longer than line_length
)

// AlignItemsMode controls padding inside the items of a broken list.
type AlignItemsMode string

const (
	AlignItemsPreserve AlignItemsMode = "preserve" // leave the spacing as written (default)
	AlignItemsAlign    AlignItemsMode = "align"    // pad so the AS / = of every item line up
	AlignItemsNone     AlignItemsMode = "none"     // remove padding: exactly one space before AS / =
)

// NamedClauseRule pairs a per-clause rule with its config path.
type NamedClauseRule struct {
	Name string
	Rule ClauseRule
}

// ClauseRules lists every per-clause override of layout.clauses.
func (c ClausesCfg) ClauseRules() []NamedClauseRule {
	return []NamedClauseRule{
		{"into", c.Into}, {"from", c.From}, {"join", c.Join}, {"where", c.Where},
		{"group_by", c.GroupBy}, {"having", c.Having}, {"window", c.Window}, {"order_by", c.OrderBy},
		{"limit", c.Limit}, {"offset", c.Offset}, {"values", c.Values},
		{"on_conflict", c.OnConflict}, {"set", c.Set}, {"using", c.Using},
		{"returning", c.Returning}, {"with", c.With}, {"exception", c.Exception},
		{"merge", c.Merge}, {"merge_on", c.MergeOn}, {"when", c.When},
	}
}

// NamedContentRule pairs a per-section rule with its config path.
type NamedContentRule struct {
	Name string
	Rule ContentRule
}

// ContentRules lists every per-section override of layout.content.
func (c ContentCfg) ContentRules() []NamedContentRule {
	return []NamedContentRule{
		{"select_list", c.SelectList}, {"where_conds", c.WhereConds},
		{"having_conds", c.HavingConds}, {"join_on", c.JoinOn},
		{"group_list", c.GroupList}, {"order_list", c.OrderList}, {"window_list", c.WindowList},
		{"set_list", c.SetList}, {"insert_columns", c.InsertColumns},
		{"values_list", c.ValuesList}, {"returning_list", c.ReturningList},
		{"with_list", c.WithList}, {"merge_on", c.MergeOn},
		{"when_actions", c.WhenActions},
	}
}

// CommaPosition controls where the comma goes when a list is broken over several lines.
type CommaPosition string

const (
	CommaPreserve CommaPosition = "preserve" // keep what the list uses (default; trailing commas when it has no leading ones)
	CommaEnd      CommaPosition = "end"      // a, b, c — comma ends the line
	CommaStart    CommaPosition = "start"    // , b — comma opens the line, items stay aligned
)

// LogicalOperatorPosition controls where AND / OR go when conditions are broken over lines.
type LogicalOperatorPosition string

const (
	LogicalOperatorPreserve LogicalOperatorPosition = "preserve" // keep what the conditions use (default; operator first when none ends a line)
	LogicalOperatorStart    LogicalOperatorPosition = "start"    // AND b — operator opens the line
	LogicalOperatorEnd      LogicalOperatorPosition = "end"      // a AND — operator ends the line
)

// JoinOnPosition controls where ON goes when a JOIN's content is broken over lines.
type JoinOnPosition string

const (
	JoinOnPreserve JoinOnPosition = "preserve" // keep what the JOIN uses (default; inline when ON never starts a line)
	JoinOnInline   JoinOnPosition = "inline"   // JOIN t ON a = b — ON stays after the table
	JoinOnNewline  JoinOnPosition = "newline"  // ON a = b on its own indented line below JOIN t
	JoinOnAuto     JoinOnPosition = "auto"     // like inline while the line is short enough, else newline (engine: canonical)
)

// ColumnAlignMode controls how column definitions of a broken CREATE TABLE are aligned.
type ColumnAlignMode string

const (
	ColumnAlignPreserve ColumnAlignMode = "preserve" // leave the spacing inside each definition as written (default)
	ColumnAlignNone     ColumnAlignMode = "none"     // single spaces, no alignment
	ColumnAlignTypes    ColumnAlignMode = "types"    // pad names so the types line up
	ColumnAlignAll      ColumnAlignMode = "all"      // pad names and types so the constraints line up too
)

// CreateTableCfg configures CREATE TABLE (…) column lists.
type CreateTableCfg struct {
	Break BreakMode       `yaml:"break"` // preserve | never | always | auto — one definition per line
	Align ColumnAlignMode `yaml:"align"` // preserve | none | types | all
}

// AlterTableCfg configures ALTER TABLE action lists.
type AlterTableCfg struct {
	Break BreakMode `yaml:"break"` // preserve | never | always | auto — one action per line
	// Constraints lays out ADD [CONSTRAINT name] PRIMARY KEY | FOREIGN KEY | UNIQUE | CHECK:
	// preserve | always | auto — the constraint's parts (FOREIGN KEY, REFERENCES, ON DELETE, …)
	// each on an indented line below the action.
	Constraints BreakMode `yaml:"constraints"`
}

// CreateIndexCfg configures CREATE INDEX statements.
type CreateIndexCfg struct {
	Break BreakMode `yaml:"break"` // preserve | never | always | auto — ON, USING, INCLUDE, WITH, WHERE each on a line
}

// CreateTriggerCfg configures CREATE [CONSTRAINT | EVENT] TRIGGER statements.
type CreateTriggerCfg struct {
	Break BreakMode `yaml:"break"` // preserve | never | always | auto — timing/events, ON, FROM, REFERENCING, FOR EACH, WHEN, EXECUTE each on a line
}

// CreatePolicyCfg configures CREATE POLICY statements.
type CreatePolicyCfg struct {
	Break BreakMode `yaml:"break"` // preserve | never | always | auto — ON, AS, FOR, TO, USING, WITH CHECK each on a line
}

// GrantCfg configures GRANT and REVOKE statements.
type GrantCfg struct {
	Break BreakMode `yaml:"break"` // preserve | never | always | auto — ON, TO / FROM, WITH …, GRANTED BY, CASCADE each on a line
}

// CreateTypeCfg configures the parenthesised list of CREATE TYPE (enum labels, composite attributes).
type CreateTypeCfg struct {
	Break BreakMode `yaml:"break"` // preserve | never | always | auto — one label / attribute per line
}

// CreateSequenceCfg configures the options of CREATE / ALTER SEQUENCE.
type CreateSequenceCfg struct {
	Break BreakMode `yaml:"break"` // preserve | never | always | auto — INCREMENT, MINVALUE, START, CACHE, CYCLE, … each on a line
}

// CreatePartitionCfg configures CREATE TABLE … PARTITION OF.
type CreatePartitionCfg struct {
	Break BreakMode `yaml:"break"` // preserve | never | always | auto — PARTITION OF, FOR VALUES, PARTITION BY, WITH, TABLESPACE each on a line
}

// DropCfg configures DROP statements with a list of objects.
type DropCfg struct {
	Break BreakMode `yaml:"break"` // preserve | never | always | auto — one object per line, CASCADE / RESTRICT on a line of its own
}

// CreateDomainCfg configures CREATE DOMAIN.
type CreateDomainCfg struct {
	Break BreakMode `yaml:"break"` // preserve | never | always | auto — DEFAULT, NOT NULL, COLLATE, CONSTRAINT / CHECK each on a line
}

// CreateExtensionCfg configures CREATE EXTENSION.
type CreateExtensionCfg struct {
	Break BreakMode `yaml:"break"` // preserve | never | always | auto — SCHEMA, VERSION, CASCADE each on a line
}

// CreateViewCfg configures the header of CREATE [MATERIALIZED] VIEW.
type CreateViewCfg struct {
	Columns BreakMode `yaml:"columns"` // preserve | never | always | auto — one column name per line
}

// CreateFunctionCfg configures the header of CREATE FUNCTION / PROCEDURE.
type CreateFunctionCfg struct {
	Params  BreakMode `yaml:"params"`  // preserve | never | always | auto — one parameter per line
	Options BreakMode `yaml:"options"` // preserve | never | always | auto — RETURNS, LANGUAGE, … each on a line
}

// DDLConfig configures the layout of DDL statements.
type DDLConfig struct {
	CreateFunction  CreateFunctionCfg  `yaml:"create_function"`
	CreateIndex     CreateIndexCfg     `yaml:"create_index"`
	CreateTable     CreateTableCfg     `yaml:"create_table"`
	AlterTable      AlterTableCfg      `yaml:"alter_table"`
	CreateView      CreateViewCfg      `yaml:"create_view"`
	CreateTrigger   CreateTriggerCfg   `yaml:"create_trigger"`
	CreatePolicy    CreatePolicyCfg    `yaml:"create_policy"`
	Grant           GrantCfg           `yaml:"grant"`
	CreateType      CreateTypeCfg      `yaml:"create_type"`
	CreateSequence  CreateSequenceCfg  `yaml:"create_sequence"`
	CreatePartition CreatePartitionCfg `yaml:"create_partition"`
	Drop            DropCfg            `yaml:"drop"`
	CreateDomain    CreateDomainCfg    `yaml:"create_domain"`
	CreateExtension CreateExtensionCfg `yaml:"create_extension"`
}

// DDLBreakModes lists every break option of layout.ddl by its config key.
func (d DDLConfig) DDLBreakModes() map[string]BreakMode {
	return map[string]BreakMode{
		"layout.ddl.create_table.break":      d.CreateTable.Break,
		"layout.ddl.alter_table.break":       d.AlterTable.Break,
		"layout.ddl.create_index.break":      d.CreateIndex.Break,
		"layout.ddl.create_function.params":  d.CreateFunction.Params,
		"layout.ddl.create_function.options": d.CreateFunction.Options,
		"layout.ddl.create_view.columns":     d.CreateView.Columns,
		"layout.ddl.create_trigger.break":    d.CreateTrigger.Break,
		"layout.ddl.create_policy.break":     d.CreatePolicy.Break,
		"layout.ddl.grant.break":             d.Grant.Break,
		"layout.ddl.create_type.break":       d.CreateType.Break,
		"layout.ddl.create_sequence.break":   d.CreateSequence.Break,
		"layout.ddl.create_partition.break":  d.CreatePartition.Break,
		"layout.ddl.drop.break":              d.Drop.Break,
		"layout.ddl.create_domain.break":     d.CreateDomain.Break,
		"layout.ddl.create_extension.break":  d.CreateExtension.Break,
	}
}

type UnionCfg struct {
	BlankLine UnionBlankLine `yaml:"blank_line"`
}

// BlankLineAction controls whether a blank line is added, removed, or preserved.
type BlankLineAction string

const (
	BlankLinePreserve BlankLineAction = "preserve"
	BlankLineAdd      BlankLineAction = "add"
	BlankLineRemove   BlankLineAction = "remove"
	// BlankLineRemoveInside (control_flow.if / loop, blank_line_before; engine: canonical) removes the blank
	// lines before ELSIF, ELSE, END IF and END LOOP and keeps those before the statement itself.
	BlankLineRemoveInside BlankLineAction = "remove_inside"
	// BlankLineAuto (newline_after_open, newline_before_close; engine: canonical) breaks the line unless the
	// whole body is one short SQL statement.
	BlankLineAuto BlankLineAction = "auto"
)

// BodyIndentMode controls indentation of content lines inside a dollar-quoted body.
type BodyIndentMode string

const (
	BodyIndentPreserve BodyIndentMode = "preserve" // keep as-is
	BodyIndentNone     BodyIndentMode = "none"     // remove leading indent (start at column 0)
	BodyIndentIndent   BodyIndentMode = "indent"   // add one indent level
)

// WhenEmptyMode controls whether an optional block (e.g. DECLARE) is kept when empty.
type WhenEmptyMode string

const (
	WhenEmptyPreserve WhenEmptyMode = "preserve"
	WhenEmptyAdd      WhenEmptyMode = "add"    // always emit even if empty
	WhenEmptyRemove   WhenEmptyMode = "remove" // remove if empty
)

// EndSemicolonMode controls whether END has a trailing semicolon.
type EndSemicolonMode string

const (
	EndSemicolonPreserve EndSemicolonMode = "preserve"
	EndSemicolonAdd      EndSemicolonMode = "add"
	EndSemicolonRemove   EndSemicolonMode = "remove"
)

type ControlFlowItemCfg struct {
	BodyIndent      BodyIndentMode  `yaml:"body_indent"`
	BlankLineBefore BlankLineAction `yaml:"blank_line_before"`
	BlankLineAfter  BlankLineAction `yaml:"blank_line_after"`
}

// CaseBranchCfg configures one form of PL/pgSQL CASE statement.
// Simple form:   CASE expr WHEN val  THEN ...
// Searched form: CASE       WHEN cond THEN ...
type CaseBranchCfg struct {
	WhenIndent      BodyIndentMode  `yaml:"when_indent"`       // none | indent  — WHEN/ELSE vs CASE level
	ThenBreak       BreakMode       `yaml:"then_break"`        // preserve | never | always | auto
	ThenIndent      BodyIndentMode  `yaml:"then_indent"`       // none | indent  — THEN indent when broken
	BodyBreak       BreakMode       `yaml:"body_break"`        // preserve | never | always | auto
	BodyIndent      BodyIndentMode  `yaml:"body_indent"`       // none | indent  — body indent when on new line
	BlankLineBefore BlankLineAction `yaml:"blank_line_before"` // blank line before WHEN/ELSE/END CASE
	BlankLineAfter  BlankLineAction `yaml:"blank_line_after"`  // blank line after WHEN THEN / ELSE (unused when body on same line)
}

type CaseCfg struct {
	Simple   CaseBranchCfg `yaml:"simple"`   // CASE expr WHEN val THEN ...
	Searched CaseBranchCfg `yaml:"searched"` // CASE WHEN cond THEN ...
}

type ControlFlowCfg struct {
	If   ControlFlowItemCfg `yaml:"if"`
	Loop ControlFlowItemCfg `yaml:"loop"`
	Case CaseCfg            `yaml:"case"`
}

type SQLDollarQuoteConfig struct {
	BodyIndent      BodyIndentMode  `yaml:"body_indent"`
	BlankLineBefore BlankLineAction `yaml:"blank_line_before"` // blank line after opening $$
	BlankLineAfter  BlankLineAction `yaml:"blank_line_after"`  // blank line before closing $$
}

type PLpgSQLSectionCfg struct {
	Indent          BodyIndentMode  `yaml:"indent"`
	BlankLineBefore BlankLineAction `yaml:"blank_line_before"`
	BlankLineAfter  BlankLineAction `yaml:"blank_line_after"`
}

type PLpgSQLDollarQuoteConfig struct {
	KeywordIndent BodyIndentMode    `yaml:"keyword_indent"`     // indent of DECLARE/BEGIN/END keywords
	Declare       PLpgSQLSectionCfg `yaml:"declare"`            // content between DECLARE and BEGIN
	DeclareEmpty  WhenEmptyMode     `yaml:"declare_when_empty"` // keep DECLARE when section is empty
	BeginBody     PLpgSQLSectionCfg `yaml:"begin_body"`         // content between BEGIN and EXCEPTION/END
	EndSemicolon  EndSemicolonMode  `yaml:"end_semicolon"`
	ControlFlow   ControlFlowCfg    `yaml:"control_flow"`
}

type DollarQuoteCfg struct {
	NewlineAfterOpen   BlankLineAction          `yaml:"newline_after_open"`   // \n after opening $$
	NewlineBeforeClose BlankLineAction          `yaml:"newline_before_close"` // \n before closing $$
	SQL                SQLDollarQuoteConfig     `yaml:"sql"`
	PLpgSQL            PLpgSQLDollarQuoteConfig `yaml:"plpgsql"`
}

// SQLCaseCfg controls formatting of SQL CASE expressions (SELECT, WHERE, etc.).
// This is distinct from PL/pgSQL CASE statements (layout.dollar_quote.plpgsql.control_flow.case).
type SQLCaseCfg struct {
	Break  BreakMode      `yaml:"break"`  // preserve | never | always | auto
	Indent BodyIndentMode `yaml:"indent"` // preserve | none | indent  (depth of WHEN/ELSE relative to CASE)

	// ParenSpacing mirrors paren_spacing (filled in by the formatter): the operand of a simple
	// CASE is joined onto one line the way the token pass would leave it.
	ParenSpacing ParenSpacingMode `yaml:"-"`
}

// ParenIndentMode controls indentation of content inside multi-line parenthesised blocks.
type ParenIndentMode string

const (
	// ParenIndentPreserve leaves indentation unchanged (default, no-op).
	ParenIndentPreserve ParenIndentMode = "preserve"
	// ParenIndentIndent sets each content line to exactly N*indentUnit leading whitespace,
	// where N is the number of unclosed parentheses at the start of that line.
	ParenIndentIndent ParenIndentMode = "indent"
	// ParenIndentNone strips all leading whitespace from content lines inside paren blocks.
	ParenIndentNone ParenIndentMode = "none"
)

// ParenCloseMode controls where dedent takes effect when ")" is the first token on a line.
type ParenCloseMode string

const (
	// ParenCloseBefore places the closing ")" at the outer (N-1) indent level (default).
	ParenCloseBefore ParenCloseMode = "before"
	// ParenCloseAfter keeps the closing ")" at the inner (N) indent level.
	ParenCloseAfter ParenCloseMode = "after"
)

// ParenOpenMode controls where the "(" of a parenthesised block that spans lines goes.
type ParenOpenMode string

const (
	// ParenOpenPreserve leaves the "(" where it is (default).
	ParenOpenPreserve ParenOpenMode = "preserve"
	// ParenOpenOwnLine moves a "(" that ends its line onto a line of its own, in the column
	// of the matching ")" (when that starts its line).
	ParenOpenOwnLine ParenOpenMode = "own_line"
	// ParenOpenSameLine leaves the "(" at the end of the line it belongs to (engine: canonical).
	ParenOpenSameLine ParenOpenMode = "same_line"
)

// ParenIndentCfg configures indentation of content inside multi-line paren blocks.
type ParenIndentCfg struct {
	Mode       ParenIndentMode `yaml:"mode"`
	CloseFirst ParenCloseMode  `yaml:"close_first_on_line"`
	Open       ParenOpenMode   `yaml:"open"`
}

// SubqueryCfg controls parenthesised subqueries and CTE bodies: (SELECT …), (WITH …), (VALUES …).
type SubqueryCfg struct {
	Break BreakMode `yaml:"break"` // preserve | never | always | auto
}

// LayoutEngine chooses how the layout is computed.
type LayoutEngine string

const (
	// EngineClassic edits the line breaks and indents of the input, option by option (default).
	EngineClassic LayoutEngine = "classic"
	// EngineCanonical computes every line break and indent from the tokens and the options alone;
	// the ones of the input play no part (internal/canon).
	EngineCanonical LayoutEngine = "canonical"
)

type LayoutConfig struct {
	Engine      LayoutEngine   `yaml:"engine"`
	LineLength  int            `yaml:"line_length"`
	Indent      IndentCfg      `yaml:"indent"`
	Clauses     ClausesCfg     `yaml:"clauses"`
	Union       UnionCfg       `yaml:"union"`
	Content     ContentCfg     `yaml:"content"`
	Case        SQLCaseCfg     `yaml:"case"`
	Subquery    SubqueryCfg    `yaml:"subquery"`
	DollarQuote DollarQuoteCfg `yaml:"dollar_quote"`
	ParenIndent ParenIndentCfg `yaml:"paren_indent"`
	DDL         DDLConfig      `yaml:"ddl"`

	// ParenSpacing mirrors the top-level paren_spacing option. It is not read from
	// YAML: the formatter fills it in so layout joins lines next to ( and ) the same
	// way the token pass would (keeps the output idempotent).
	ParenSpacing ParenSpacingMode `yaml:"-"`

	// CommaSpacing mirrors the top-level comma_spacing option (filled in by the formatter):
	// layout measures a line the way the token pass leaves it (no blank after a comma with compact).
	CommaSpacing CommaSpacingMode `yaml:"-"`

	// KeepStatementIndent is set by the formatter for statements of a file: a statement that
	// starts indented (inside BEGIN; … COMMIT;) is laid out relative to that indentation. It is
	// off for function bodies, whose indentation the dollar-quote settings take care of.
	KeepStatementIndent bool `yaml:"-"`

	// IndentSetLater is set by the formatter for the statements of a PL/pgSQL body when the
	// dollar-quote settings re-indent the lines afterwards: the blanks in front of a line are then
	// not what the layout leaves it with, so they do not count when a line is measured.
	IndentSetLater bool `yaml:"-"`

	// KeywordParenSpacing is keyword_paren_spacing as the formatter has it: with remove, the layout
	// writes a clause keyword and a content that starts with "(" without a blank between them.
	KeywordParenSpacing ParenSpacingMode `yaml:"-"`
}

// DefaultLayout returns the default LayoutConfig (all fields set to preserve).
func DefaultLayout() LayoutConfig { return defaultLayout() }

func defaultLayout() LayoutConfig {
	return LayoutConfig{
		Engine:     EngineClassic,
		LineLength: 128,
		Indent: IndentCfg{
			Size:      2,
			Type:      IndentTypeSpaces,
			Normalize: IndentNormalizePreserve,
			Remainder: IndentRemainderKeep,
		},
		Clauses: ClausesCfg{
			Break: BreakPreserve,
			Align: AlignSame,
		},
		Union: UnionCfg{BlankLine: UnionBlankLinePreserve},
		Content: ContentCfg{
			Break:                   BreakPreserve,
			Align:                   AlignPreserve,
			CommaPosition:           CommaPreserve,
			LogicalOperatorPosition: LogicalOperatorPreserve,
			JoinOnPosition:          JoinOnPreserve,
			AlignAliases:            AlignItemsPreserve,
			AlignSet:                AlignItemsPreserve,
			WrapExpressions:         WrapPreserve,
		},
		Case: SQLCaseCfg{
			Break:  BreakPreserve,
			Indent: BodyIndentIndent,
		},
		Subquery: SubqueryCfg{Break: BreakPreserve},
		DDL: DDLConfig{
			CreateTable:     CreateTableCfg{Break: BreakPreserve, Align: ColumnAlignPreserve},
			AlterTable:      AlterTableCfg{Break: BreakPreserve, Constraints: BreakPreserve},
			CreateView:      CreateViewCfg{Columns: BreakPreserve},
			CreateTrigger:   CreateTriggerCfg{Break: BreakPreserve},
			CreatePolicy:    CreatePolicyCfg{Break: BreakPreserve},
			Grant:           GrantCfg{Break: BreakPreserve},
			CreateType:      CreateTypeCfg{Break: BreakPreserve},
			CreateSequence:  CreateSequenceCfg{Break: BreakPreserve},
			CreatePartition: CreatePartitionCfg{Break: BreakPreserve},
			Drop:            DropCfg{Break: BreakPreserve},
			CreateDomain:    CreateDomainCfg{Break: BreakPreserve},
			CreateExtension: CreateExtensionCfg{Break: BreakPreserve},
			CreateIndex:     CreateIndexCfg{Break: BreakPreserve},
			CreateFunction:  CreateFunctionCfg{Params: BreakPreserve, Options: BreakPreserve},
		},
		DollarQuote: DollarQuoteCfg{
			NewlineAfterOpen:   BlankLinePreserve,
			NewlineBeforeClose: BlankLinePreserve,
			SQL: SQLDollarQuoteConfig{
				BodyIndent:      BodyIndentPreserve,
				BlankLineBefore: BlankLinePreserve,
				BlankLineAfter:  BlankLinePreserve,
			},
			PLpgSQL: PLpgSQLDollarQuoteConfig{
				KeywordIndent: BodyIndentPreserve,
				Declare: PLpgSQLSectionCfg{
					Indent:          BodyIndentPreserve,
					BlankLineBefore: BlankLinePreserve,
					BlankLineAfter:  BlankLinePreserve,
				},
				DeclareEmpty: WhenEmptyPreserve,
				BeginBody: PLpgSQLSectionCfg{
					Indent:          BodyIndentPreserve,
					BlankLineBefore: BlankLinePreserve,
					BlankLineAfter:  BlankLinePreserve,
				},
				EndSemicolon: EndSemicolonPreserve,
				ControlFlow: ControlFlowCfg{
					If:   ControlFlowItemCfg{BodyIndent: BodyIndentPreserve, BlankLineBefore: BlankLinePreserve, BlankLineAfter: BlankLinePreserve},
					Loop: ControlFlowItemCfg{BodyIndent: BodyIndentPreserve, BlankLineBefore: BlankLinePreserve, BlankLineAfter: BlankLinePreserve},
					Case: CaseCfg{
						Simple: CaseBranchCfg{
							WhenIndent: BodyIndentPreserve, ThenBreak: BreakPreserve, ThenIndent: BodyIndentPreserve,
							BodyBreak: BreakPreserve, BodyIndent: BodyIndentPreserve,
							BlankLineBefore: BlankLinePreserve, BlankLineAfter: BlankLinePreserve,
						},
						Searched: CaseBranchCfg{
							WhenIndent: BodyIndentPreserve, ThenBreak: BreakPreserve, ThenIndent: BodyIndentPreserve,
							BodyBreak: BreakPreserve, BodyIndent: BodyIndentPreserve,
							BlankLineBefore: BlankLinePreserve, BlankLineAfter: BlankLinePreserve,
						},
					},
				},
			},
		},
		ParenIndent: ParenIndentCfg{
			Mode:       ParenIndentPreserve,
			CloseFirst: ParenCloseBefore,
			Open:       ParenOpenPreserve,
		},
	}
}

type Section struct {
	Case       CaseRule `yaml:"case"`
	Exceptions []string `yaml:"exceptions"`
}

type DataTypesSection struct {
	Case       CaseRule `yaml:"case"`
	Form       TypeForm `yaml:"form"`
	Exceptions []string `yaml:"exceptions"`
}

type AliasSection struct {
	Case       CaseRule `yaml:"case"`
	As         AliasAs  `yaml:"as"`
	Exceptions []string `yaml:"exceptions"`
}

type Config struct {
	// Sources lists the config files that were read, in the order they were applied
	// (templates first, the file itself last). Empty when no file was found.
	Sources              []string         `yaml:"-"`
	ReservedKeywords     Section          `yaml:"reserved_keywords"`
	Keywords             Section          `yaml:"keywords"`
	DataTypes            DataTypesSection `yaml:"data_types"`
	Literals             Section          `yaml:"literals"`
	Operators            Section          `yaml:"operators"`
	Schemas              Section          `yaml:"schemas"`
	Tables               Section          `yaml:"tables"`
	Functions            Section          `yaml:"functions"`
	ConditionalFunctions Section          `yaml:"conditional_functions"`
	SystemFunctions      Section          `yaml:"system_functions"`
	// BuiltinFunctions overrides Functions for PostgreSQL built-in functions
	// (count, sum, lower, date_trunc, ...). An empty case means "same as functions".
	BuiltinFunctions   Section             `yaml:"builtin_functions"`
	Aliases            AliasSection        `yaml:"aliases"`
	Columns            Section             `yaml:"columns"`
	PLpgSQLVariables   Section             `yaml:"plpgsql_variables"`
	PLpgSQLKeywords    Section             `yaml:"plpgsql_keywords"`
	TrailingWhitespace TrailingWS          `yaml:"trailing_whitespace"`
	Semicolons         SemicolonMode       `yaml:"semicolons"`
	InequalityOp       InequalityOp        `yaml:"inequality_op"`
	PLpgSQLAssignment  PLpgSQLAssignment   `yaml:"plpgsql_assignment"`
	JoinForm           JoinForm            `yaml:"join_form"`
	OperatorSpacing    OperatorSpacingMode `yaml:"operator_spacing"`
	BlankLines         BlankLinesMode      `yaml:"blank_lines"`
	ParenSpacing       ParenSpacingMode    `yaml:"paren_spacing"`
	// CallParenSpacing controls the space between a function name and its "(".
	CallParenSpacing ParenSpacingMode `yaml:"call_paren_spacing"`
	// KeywordParenSpacing controls the space between a keyword or operator word (IF, AND, IN,
	// VALUES, USING, EXISTS, …) and its "(", and between a ")" and the keyword that follows it.
	KeywordParenSpacing ParenSpacingMode    `yaml:"keyword_paren_spacing"`
	QuotedIdents        QuotedIdentMode     `yaml:"quoted_identifiers"`
	TrailingNewline     TrailingNewlineMode `yaml:"trailing_newline"`
	SyntaxErrors        SyntaxErrorMode     `yaml:"syntax_errors"`
	OutputCheck         OutputCheckMode     `yaml:"output_check"`
	LineEndings         LineEndingMode      `yaml:"line_endings"`
	Comments            CommentsCfg         `yaml:"comments"`
	// BlankLinesBetweenStatements is "preserve" (default) or the exact number of blank
	// lines (0-10) to put between statements.
	BlankLinesBetweenStatements string `yaml:"blank_lines_between_statements"`
	// StatementBreak puts statements that share a line on lines of their own.
	StatementBreak    StatementBreakMode    `yaml:"statement_break"`
	ArithmeticSpacing ArithmeticSpacingMode `yaml:"arithmetic_spacing"`
	CommaSpacing      CommaSpacingMode      `yaml:"comma_spacing"`
	OrderAsc          OrderAscMode          `yaml:"order_asc"`
	CastStyle         CastStyleMode         `yaml:"cast_style"`
	CastSpacing       CastSpacingMode       `yaml:"cast_spacing"`
	PLpgSQLInto       PLpgSQLIntoMode       `yaml:"plpgsql_into"`
	NotIn             NotInMode             `yaml:"not_in"`
	SchemaQual        SchemaQualMode        `yaml:"schema_qualification"`
	InlineSpacing     InlineSpacingMode     `yaml:"inline_spacing"`
	Layout            LayoutConfig          `yaml:"layout"`

	// Nested is set by the formatter while it formats a fragment of a statement (the body of a
	// function) and never read from YAML.
	Nested bool `yaml:"-"`

	// SinglePass turns off the repetition of an unstable pass (formatter.FormatOnce). Never read from YAML.
	SinglePass bool `yaml:"-"`

	// OwnLineParen is set for the inner passes over a PL/pgSQL body (whose layout is applied later): the
	// layout of the file puts the "(" after a keyword on a line of its own (paren_indent.open: own_line).
	OwnLineParen bool `yaml:"-"`

	// BodyIndentUnit is the indent unit of the layout of the file, set for the inner passes over a
	// PL/pgSQL body (whose own Layout is empty): statement_break uses it for broken DECLARE lines.
	BodyIndentUnit string `yaml:"-"`
}

// defaultConfig is what an empty .pg_procrustes.yaml means: every rule is
// "preserve", so formatting changes nothing until a rule is switched on.
func defaultConfig() *Config {
	return &Config{
		ReservedKeywords:            Section{Case: CasePreserve},
		Keywords:                    Section{Case: CasePreserve},
		DataTypes:                   DataTypesSection{Case: CasePreserve, Form: TypeFormPreserve},
		Literals:                    Section{Case: CasePreserve},
		Operators:                   Section{Case: CasePreserve},
		Schemas:                     Section{Case: CasePreserve},
		Tables:                      Section{Case: CasePreserve},
		Functions:                   Section{Case: CasePreserve},
		ConditionalFunctions:        Section{Case: CasePreserve},
		SystemFunctions:             Section{Case: CasePreserve},
		Aliases:                     AliasSection{Case: CasePreserve, As: AliasAsPreserve},
		Columns:                     Section{Case: CasePreserve},
		TrailingWhitespace:          TrailingWSPreserve,
		Semicolons:                  SemicolonPreserve,
		InequalityOp:                InequalityPreserve,
		PLpgSQLAssignment:           AssignPreserve,
		JoinForm:                    JoinFormPreserve,
		OperatorSpacing:             OperatorSpacingPreserve,
		BlankLines:                  BlankLinesPreserve,
		ParenSpacing:                ParenSpacingPreserve,
		CallParenSpacing:            ParenSpacingPreserve,
		QuotedIdents:                QuotedIdentPreserve,
		TrailingNewline:             TrailingNewlinePreserve,
		SyntaxErrors:                SyntaxErrorFail,
		OutputCheck:                 OutputCheckFail,
		LineEndings:                 LineEndingPreserve,
		Comments:                    CommentsCfg{SpaceAfterMarker: CommentSpacePreserve, AlignTrailing: CommentAlignPreserve},
		BlankLinesBetweenStatements: "preserve",
		StatementBreak:              StatementBreakPreserve,
		ArithmeticSpacing:           ArithmeticSpacingPreserve,
		CommaSpacing:                CommaSpacingPreserve,
		OrderAsc:                    OrderAscPreserve,
		CastStyle:                   CastStylePreserve,
		CastSpacing:                 CastSpacingPreserve,
		PLpgSQLInto:                 PLpgSQLIntoPreserve,
		NotIn:                       NotInPreserve,
		SchemaQual:                  SchemaQualPreserve,
		Layout:                      defaultLayout(),
	}
}

// Load reads a YAML config file. If path is empty, searches for .pg_procrustes.yaml
// walking up from the current directory. Returns defaults if no file is found.
func Load(path string) (*Config, error) {
	if path == "" {
		found, err := findConfig()
		if err != nil || found == "" {
			return defaultConfig(), nil
		}
		path = found
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return defaultConfig(), nil
		}
		return nil, err
	}

	sources := []string{path}
	if hasTemplate(data) {
		var files []string
		merged, err := loadMerged(path, data, nil, &files)
		if err != nil {
			return nil, err
		}
		if data, err = yaml.Marshal(merged); err != nil {
			return nil, err
		}
		sources = files
	}
	cfg := defaultConfig()
	var engine struct {
		Layout struct {
			Engine LayoutEngine `yaml:"engine"`
		} `yaml:"layout"`
	}
	// (an error in the file is reported by decodeStrict)
	if yaml.Unmarshal(data, &engine) == nil && engine.Layout.Engine == EngineCanonical {
		useCanonicalDefaults(cfg)
	}
	cfg.Sources = sources
	if err := decodeStrict(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}

	if err := validate(cfg); err != nil {
		return nil, fmt.Errorf("invalid config %s: %w", path, err)
	}
	return cfg, nil
}

// decodeStrict reads a YAML config document into cfg. An option that does not exist (a typo
// such as `keywordz:` or `casee: upper`) is an error instead of a setting that silently does
// nothing. The top-level `template` key is not an option of Config and is allowed.
func decodeStrict(data []byte, cfg *Config) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	err := dec.Decode(cfg)
	if errors.Is(err, io.EOF) { // an empty file
		return nil
	}
	// Only the first YAML document is read: whatever follows "---" would be silently ignored.
	for {
		var next any
		e := dec.Decode(&next)
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil {
			return e
		}
		if next != nil {
			return errors.New(`only one YAML document is allowed (remove the "---" and what follows it, or merge it)`)
		}
	}
	if err == nil {
		return nil
	}
	var te *yaml.TypeError
	if !errors.As(err, &te) {
		return err
	}
	var msgs []string
	for _, m := range te.Errors {
		if f := unknownFieldRE.FindStringSubmatch(m); f != nil {
			if f[2] == "template" && f[3] == "Config" {
				continue
			}
			m = fmt.Sprintf("%sunknown option %q", f[1], f[2])
		}
		msgs = append(msgs, m)
	}
	if len(msgs) == 0 {
		return nil
	}
	return errors.New(strings.Join(msgs, "; "))
}

var unknownFieldRE = regexp.MustCompile(`^(line \d+: )?field (\S+) not found in type config\.(\S+)$`)

// Validate checks that all config fields have recognised values.
func Validate(cfg *Config) error { return validate(cfg) }

func validate(cfg *Config) error {
	cases := []CaseRule{
		cfg.ReservedKeywords.Case, cfg.Keywords.Case, cfg.DataTypes.Case,
		cfg.Literals.Case, cfg.Operators.Case,
		cfg.Schemas.Case, cfg.Tables.Case,
		cfg.Functions.Case, cfg.ConditionalFunctions.Case, cfg.SystemFunctions.Case,
		cfg.Aliases.Case, cfg.Columns.Case,
	}
	for _, v := range cases {
		if v != CaseUpper && v != CaseLower && v != CaseCapitalize && v != CasePreserve {
			return fmt.Errorf("case must be %q, %q, %q or %q, got %q", CaseUpper, CaseLower, CaseCapitalize, CasePreserve, v)
		}
	}

	switch cfg.DataTypes.Form {
	case TypeFormPreserve, TypeFormLong, TypeFormShort, TypeFormLongNoSpace, "":
	default:
		return fmt.Errorf("data_types.form must be preserve|long|short|long_no_space, got %q", cfg.DataTypes.Form)
	}

	switch cfg.Aliases.As {
	case AliasAsAdd, AliasAsPreserve, AliasAsRemove, "":
	default:
		return fmt.Errorf("aliases.as must be add|preserve|remove, got %q", cfg.Aliases.As)
	}

	switch cfg.TrailingWhitespace {
	case TrailingWSStrip, TrailingWSPreserve, "":
	default:
		return fmt.Errorf("trailing_whitespace must be strip|preserve, got %q", cfg.TrailingWhitespace)
	}

	switch cfg.Semicolons {
	case SemicolonPreserve, SemicolonAdd, SemicolonRemove, "":
	default:
		return fmt.Errorf("semicolons must be preserve|add|remove, got %q", cfg.Semicolons)
	}

	switch cfg.InequalityOp {
	case InequalityPreserve, InequalityANSI, InequalityC, "":
	default:
		return fmt.Errorf("inequality_op must be preserve|ansi|c, got %q", cfg.InequalityOp)
	}

	switch cfg.PLpgSQLAssignment {
	case AssignPreserve, AssignColonEquals, AssignEquals, "":
	default:
		return fmt.Errorf("plpgsql_assignment must be preserve|colon_equals|equals, got %q", cfg.PLpgSQLAssignment)
	}

	switch cfg.JoinForm {
	case JoinFormPreserve, JoinFormShort, JoinFormLong, "":
	default:
		return fmt.Errorf("join_form must be preserve|short|long, got %q", cfg.JoinForm)
	}

	switch cfg.OperatorSpacing {
	case OperatorSpacingPreserve, OperatorSpacingNormalize, OperatorSpacingCompact, "":
	default:
		return fmt.Errorf("operator_spacing must be preserve|normalize|compact, got %q", cfg.OperatorSpacing)
	}

	switch cfg.BlankLines {
	case BlankLinesPreserve, BlankLinesMax3, BlankLinesMax2, BlankLinesMax1, "":
	default:
		return fmt.Errorf("blank_lines must be preserve|max_3|max_2|max_1, got %q", cfg.BlankLines)
	}

	switch cfg.ParenSpacing {
	case ParenSpacingPreserve, ParenSpacingAdd, ParenSpacingRemove, "":
	default:
		return fmt.Errorf("paren_spacing must be preserve|add|remove, got %q", cfg.ParenSpacing)
	}

	switch cfg.CallParenSpacing {
	case ParenSpacingPreserve, ParenSpacingAdd, ParenSpacingRemove, "":
	default:
		return fmt.Errorf("call_paren_spacing must be preserve|add|remove, got %q", cfg.CallParenSpacing)
	}
	switch cfg.KeywordParenSpacing {
	case ParenSpacingPreserve, ParenSpacingAdd, ParenSpacingRemove, "":
	default:
		return fmt.Errorf("keyword_paren_spacing must be preserve|add|remove, got %q", cfg.KeywordParenSpacing)
	}
	if c := cfg.BuiltinFunctions.Case; c != "" && c != CaseUpper && c != CaseLower && c != CaseCapitalize && c != CasePreserve {
		return fmt.Errorf("builtin_functions.case must be upper|lower|capitalize|preserve, got %q", c)
	}

	switch cfg.QuotedIdents {
	case QuotedIdentPreserve, QuotedIdentRemoveSafe, "":
	default:
		return fmt.Errorf("quoted_identifiers must be preserve|remove_safe, got %q", cfg.QuotedIdents)
	}

	switch cfg.SyntaxErrors {
	case SyntaxErrorFail, SyntaxErrorSkip, SyntaxErrorIgnore, "":
	default:
		return fmt.Errorf("syntax_errors must be fail|skip|ignore, got %q", cfg.SyntaxErrors)
	}

	switch cfg.Layout.Engine {
	case EngineClassic, EngineCanonical, "":
	default:
		return fmt.Errorf("layout.engine must be classic|canonical, got %q", cfg.Layout.Engine)
	}

	switch cfg.OutputCheck {
	case OutputCheckFail, OutputCheckSkip, OutputCheckOff, "":
	default:
		return fmt.Errorf("output_check must be fail|skip|off, got %q", cfg.OutputCheck)
	}

	switch cfg.LineEndings {
	case LineEndingPreserve, LineEndingLF, LineEndingCRLF, "":
	default:
		return fmt.Errorf("line_endings must be preserve|lf|crlf, got %q", cfg.LineEndings)
	}
	switch cfg.Comments.SpaceAfterMarker {
	case CommentSpacePreserve, CommentSpaceAdd, "":
	default:
		return fmt.Errorf("comments.space_after_marker must be preserve|add, got %q", cfg.Comments.SpaceAfterMarker)
	}
	switch cfg.Comments.AlignTrailing {
	case CommentAlignPreserve, CommentAlignAlign, CommentAlignNone, "":
	default:
		return fmt.Errorf("comments.align_trailing must be preserve|align|none, got %q", cfg.Comments.AlignTrailing)
	}
	switch cfg.StatementBreak {
	case StatementBreakPreserve, StatementBreakAlways, "":
	default:
		return fmt.Errorf("statement_break must be preserve|always, got %q", cfg.StatementBreak)
	}
	if _, err := cfg.BlankLinesBetween(); err != nil {
		return err
	}

	switch cfg.TrailingNewline {
	case TrailingNewlinePreserve, TrailingNewlineAdd, TrailingNewlineStrip, "":
	default:
		return fmt.Errorf("trailing_newline must be preserve|add|strip, got %q", cfg.TrailingNewline)
	}

	switch cfg.ArithmeticSpacing {
	case ArithmeticSpacingPreserve, ArithmeticSpacingNormalize, ArithmeticSpacingCompact, "":
	default:
		return fmt.Errorf("arithmetic_spacing must be preserve|normalize|compact, got %q", cfg.ArithmeticSpacing)
	}

	switch cfg.CommaSpacing {
	case CommaSpacingPreserve, CommaSpacingNormalize, CommaSpacingCompact, "":
	default:
		return fmt.Errorf("comma_spacing must be preserve|normalize|compact, got %q", cfg.CommaSpacing)
	}

	switch cfg.OrderAsc {
	case OrderAscPreserve, OrderAscAdd, OrderAscRemove, "":
	default:
		return fmt.Errorf("order_asc must be preserve|add|remove, got %q", cfg.OrderAsc)
	}

	switch cfg.CastStyle {
	case CastStylePreserve, CastStyleOperator, "":
	default:
		return fmt.Errorf("cast_style must be preserve|operator, got %q", cfg.CastStyle)
	}

	switch cfg.CastSpacing {
	case CastSpacingPreserve, CastSpacingRemove, "":
	default:
		return fmt.Errorf("cast_spacing must be preserve|remove, got %q", cfg.CastSpacing)
	}

	switch cfg.PLpgSQLInto {
	case PLpgSQLIntoPreserve, PLpgSQLIntoAfterList, "":
	default:
		return fmt.Errorf("plpgsql_into must be preserve|after_list, got %q", cfg.PLpgSQLInto)
	}

	switch cfg.NotIn {
	case NotInPreserve, NotInNotIn, NotInNotEqualsAll, "":
	default:
		return fmt.Errorf("not_in must be preserve|not_in|not_equals_all, got %q", cfg.NotIn)
	}

	switch cfg.SchemaQual {
	case SchemaQualPreserve, SchemaQualRemovePublic, "":
	default:
		return fmt.Errorf("schema_qualification must be preserve|remove_public, got %q", cfg.SchemaQual)
	}

	switch cfg.InlineSpacing {
	case InlineSpacingPreserve, InlineSpacingNormalize, "":
	default:
		return fmt.Errorf("inline_spacing must be preserve|normalize, got %q", cfg.InlineSpacing)
	}

	switch cfg.Layout.Clauses.Break {
	case BreakPreserve, BreakNever, BreakAlways, BreakAuto, "":
	default:
		return fmt.Errorf("layout.clauses.break must be preserve|never|always|auto, got %q", cfg.Layout.Clauses.Break)
	}
	for _, r := range []struct {
		v    BreakMode
		name string
	}{
		{cfg.Layout.Content.Break, "layout.content.break"},
		{cfg.Layout.Content.SelectList.Break, "layout.content.select_list.break"},
		{cfg.Layout.Content.WhereConds.Break, "layout.content.where_conds.break"},
		{cfg.Layout.Content.HavingConds.Break, "layout.content.having_conds.break"},
		{cfg.Layout.Content.JoinOn.Break, "layout.content.join_on.break"},
		{cfg.Layout.Content.GroupList.Break, "layout.content.group_list.break"},
		{cfg.Layout.Content.OrderList.Break, "layout.content.order_list.break"},
		{cfg.Layout.Content.WindowList.Break, "layout.content.window_list.break"},
		{cfg.Layout.Content.SetList.Break, "layout.content.set_list.break"},
		{cfg.Layout.Content.InsertColumns.Break, "layout.content.insert_columns.break"},
		{cfg.Layout.Content.ValuesList.Break, "layout.content.values_list.break"},
		{cfg.Layout.Content.ReturningList.Break, "layout.content.returning_list.break"},
		{cfg.Layout.Content.WithList.Break, "layout.content.with_list.break"},
	} {
		switch r.v {
		case BreakPreserve, BreakNever, BreakAlways, BreakAuto, "":
		case "first_inline":
			return fmt.Errorf("%s: first_inline was removed in 0.2.0; use break: auto (or always) with first_item: inline", r.name)
		default:
			return fmt.Errorf("%s must be preserve|never|always|auto, got %q", r.name, r.v)
		}
	}
	for _, r := range []struct {
		v    FirstItemMode
		name string
	}{
		{cfg.Layout.Content.FirstItem, "layout.content.first_item"},
		{cfg.Layout.Content.SelectList.FirstItem, "layout.content.select_list.first_item"},
		{cfg.Layout.Content.WhereConds.FirstItem, "layout.content.where_conds.first_item"},
		{cfg.Layout.Content.HavingConds.FirstItem, "layout.content.having_conds.first_item"},
		{cfg.Layout.Content.JoinOn.FirstItem, "layout.content.join_on.first_item"},
		{cfg.Layout.Content.GroupList.FirstItem, "layout.content.group_list.first_item"},
		{cfg.Layout.Content.OrderList.FirstItem, "layout.content.order_list.first_item"},
		{cfg.Layout.Content.WindowList.FirstItem, "layout.content.window_list.first_item"},
		{cfg.Layout.Content.SetList.FirstItem, "layout.content.set_list.first_item"},
		{cfg.Layout.Content.InsertColumns.FirstItem, "layout.content.insert_columns.first_item"},
		{cfg.Layout.Content.ValuesList.FirstItem, "layout.content.values_list.first_item"},
		{cfg.Layout.Content.ReturningList.FirstItem, "layout.content.returning_list.first_item"},
		{cfg.Layout.Content.WithList.FirstItem, "layout.content.with_list.first_item"},
	} {
		switch r.v {
		case FirstItemBreak, FirstItemInline, "":
		default:
			return fmt.Errorf("%s must be break|inline, got %q", r.name, r.v)
		}
	}
	switch cfg.Layout.Clauses.Align {
	case AlignSame, AlignIndent, AlignRight, "":
	default:
		return fmt.Errorf("layout.clauses.align must be same|indent|right, got %q", cfg.Layout.Clauses.Align)
	}
	for _, nr := range cfg.Layout.Clauses.ClauseRules() {
		switch nr.Rule.Break {
		case BreakPreserve, BreakNever, BreakAlways, BreakAuto, "":
		default:
			return fmt.Errorf("layout.clauses.%s.break must be preserve|never|always|auto, got %q", nr.Name, nr.Rule.Break)
		}
		switch nr.Rule.Align {
		case AlignSame, AlignIndent, "":
		default:
			return fmt.Errorf("layout.clauses.%s.align must be same|indent, got %q", nr.Name, nr.Rule.Align)
		}
	}
	for _, nr := range []NamedContentRule{{"merge_on", cfg.Layout.Content.MergeOn}, {"when_actions", cfg.Layout.Content.WhenActions}} {
		switch nr.Rule.Break {
		case BreakPreserve, BreakNever, BreakAlways, BreakAuto, "":
		default:
			return fmt.Errorf("layout.content.%s.break must be preserve|never|always|auto, got %q", nr.Name, nr.Rule.Break)
		}
		switch nr.Rule.FirstItem {
		case FirstItemBreak, FirstItemInline, "":
		default:
			return fmt.Errorf("layout.content.%s.first_item must be break|inline, got %q", nr.Name, nr.Rule.FirstItem)
		}
	}
	for name, m := range map[string]AlignItemsMode{
		"align_aliases": cfg.Layout.Content.AlignAliases, "align_set": cfg.Layout.Content.AlignSet,
	} {
		if m != AlignItemsPreserve && m != AlignItemsAlign && m != AlignItemsNone && m != "" {
			return fmt.Errorf("layout.content.%s must be preserve|align|none, got %q", name, m)
		}
	}
	switch cfg.Layout.Content.Align {
	case AlignPreserve, AlignSame, AlignIndent, "":
	default:
		return fmt.Errorf("layout.content.align must be preserve|same|indent, got %q", cfg.Layout.Content.Align)
	}
	switch cfg.Layout.Content.WrapExpressions {
	case WrapPreserve, WrapWrap, "":
	default:
		return fmt.Errorf("layout.content.wrap_expressions must be preserve|wrap, got %q", cfg.Layout.Content.WrapExpressions)
	}
	switch cfg.Layout.Content.CommaPosition {
	case CommaPreserve, CommaEnd, CommaStart, "":
	default:
		return fmt.Errorf("layout.content.comma_position must be preserve|end|start, got %q", cfg.Layout.Content.CommaPosition)
	}
	switch cfg.Layout.Content.LogicalOperatorPosition {
	case LogicalOperatorPreserve, LogicalOperatorStart, LogicalOperatorEnd, "":
	default:
		return fmt.Errorf("layout.content.logical_operator_position must be preserve|start|end, got %q", cfg.Layout.Content.LogicalOperatorPosition)
	}
	switch cfg.Layout.Content.JoinOnPosition {
	case JoinOnPreserve, JoinOnInline, JoinOnNewline, JoinOnAuto, "":
	default:
		return fmt.Errorf("layout.content.join_on_position must be preserve|inline|newline|auto, got %q", cfg.Layout.Content.JoinOnPosition)
	}
	for name, b := range cfg.Layout.DDL.DDLBreakModes() {
		switch b {
		case BreakPreserve, BreakNever, BreakAlways, BreakAuto, "":
		default:
			return fmt.Errorf("%s must be preserve|never|always|auto, got %q", name, b)
		}
	}
	switch cfg.Layout.DDL.AlterTable.Constraints {
	case BreakPreserve, BreakAlways, BreakAuto, "":
	default:
		return fmt.Errorf("layout.ddl.alter_table.constraints must be preserve|always|auto, got %q", cfg.Layout.DDL.AlterTable.Constraints)
	}
	switch cfg.Layout.DDL.CreateTable.Align {
	case ColumnAlignPreserve, ColumnAlignNone, ColumnAlignTypes, ColumnAlignAll, "":
	default:
		return fmt.Errorf("layout.ddl.create_table.align must be preserve|none|types|all, got %q", cfg.Layout.DDL.CreateTable.Align)
	}
	switch cfg.Layout.Union.BlankLine {
	case UnionBlankLinePreserve, UnionBlankLineNone, UnionBlankLineBefore, UnionBlankLineAfter, UnionBlankLineBoth, "":
	default:
		return fmt.Errorf("layout.union.blank_line must be preserve|none|before|after|both, got %q", cfg.Layout.Union.BlankLine)
	}
	if n := cfg.Layout.Indent.Size; n < 0 || n > 32 {
		return fmt.Errorf("layout.indent.size must be a number from 0 to 32, got %d", n)
	}
	if n := cfg.Layout.LineLength; n < 0 {
		return fmt.Errorf("layout.line_length must not be negative, got %d", n)
	}
	switch cfg.Layout.Indent.Normalize {
	case IndentNormalizePreserve, IndentNormalizeChange, "":
	default:
		return fmt.Errorf("layout.indent.normalize must be preserve|change, got %q", cfg.Layout.Indent.Normalize)
	}

	validateCaseBranch := func(b CaseBranchCfg, prefix string) error {
		switch b.WhenIndent {
		case BodyIndentPreserve, BodyIndentNone, BodyIndentIndent, "":
		default:
			return fmt.Errorf("%s.when_indent must be preserve|none|indent, got %q", prefix, b.WhenIndent)
		}
		for _, pair := range []struct {
			v    BreakMode
			name string
		}{
			{b.ThenBreak, "then_break"},
			{b.BodyBreak, "body_break"},
		} {
			switch pair.v {
			case BreakPreserve, BreakNever, BreakAlways, BreakAuto, "":
			default:
				return fmt.Errorf("%s.%s must be preserve|never|always|auto, got %q", prefix, pair.name, pair.v)
			}
		}
		switch b.ThenIndent {
		case BodyIndentPreserve, BodyIndentNone, BodyIndentIndent, "":
		default:
			return fmt.Errorf("%s.then_indent must be preserve|none|indent, got %q", prefix, b.ThenIndent)
		}
		switch b.BodyIndent {
		case BodyIndentPreserve, BodyIndentNone, BodyIndentIndent, "":
		default:
			return fmt.Errorf("%s.body_indent must be preserve|none|indent, got %q", prefix, b.BodyIndent)
		}
		for _, pair := range []struct {
			v    BlankLineAction
			name string
		}{
			{b.BlankLineBefore, "blank_line_before"},
			{b.BlankLineAfter, "blank_line_after"},
		} {
			switch pair.v {
			case BlankLinePreserve, BlankLineAdd, BlankLineRemove, "":
			default:
				return fmt.Errorf("%s.%s must be preserve|add|remove, got %q", prefix, pair.name, pair.v)
			}
		}
		return nil
	}
	if err := validateCaseBranch(cfg.Layout.DollarQuote.PLpgSQL.ControlFlow.Case.Simple, "layout.dollar_quote.plpgsql.control_flow.case.simple"); err != nil {
		return err
	}
	if err := validateCaseBranch(cfg.Layout.DollarQuote.PLpgSQL.ControlFlow.Case.Searched, "layout.dollar_quote.plpgsql.control_flow.case.searched"); err != nil {
		return err
	}

	switch cfg.Layout.Case.Break {
	case BreakPreserve, BreakNever, BreakAlways, BreakAuto, "":
	default:
		return fmt.Errorf("layout.case.break must be preserve|never|always|auto, got %q", cfg.Layout.Case.Break)
	}
	switch cfg.Layout.ParenIndent.Open {
	case ParenOpenPreserve, ParenOpenOwnLine, ParenOpenSameLine, "":
	default:
		return fmt.Errorf("layout.paren_indent.open must be preserve|own_line|same_line, got %q", cfg.Layout.ParenIndent.Open)
	}
	switch cfg.Layout.Subquery.Break {
	case BreakPreserve, BreakNever, BreakAlways, BreakAuto, "":
	default:
		return fmt.Errorf("layout.subquery.break must be preserve|never|always|auto, got %q", cfg.Layout.Subquery.Break)
	}
	switch cfg.Layout.Case.Indent {
	case BodyIndentPreserve, BodyIndentNone, BodyIndentIndent, "":
	default:
		return fmt.Errorf("layout.case.indent must be preserve|none|indent, got %q", cfg.Layout.Case.Indent)
	}

	return validateValues(cfg)
}

// enumValues lists what an option of a type may say (an empty value is always allowed). It
// covers every option that validate does not check by name.
var enumValues = map[reflect.Type][]string{
	reflect.TypeFor[CaseRule]():           {"upper", "lower", "capitalize", "preserve"},
	reflect.TypeFor[IndentTypeVal]():      {"spaces", "tab"},
	reflect.TypeFor[IndentRemainderVal](): {"keep", "add", "remove", "round"},
	reflect.TypeFor[AlignMode]():          {"same", "indent", "preserve", "right"},
	reflect.TypeFor[BlankLineAction]():    {"preserve", "add", "remove"},
	reflect.TypeFor[BodyIndentMode]():     {"preserve", "none", "indent"},
	reflect.TypeFor[WhenEmptyMode]():      {"preserve", "add", "remove"},
	reflect.TypeFor[EndSemicolonMode]():   {"preserve", "add", "remove"},
	reflect.TypeFor[ParenIndentMode]():    {"preserve", "indent", "none"},
	reflect.TypeFor[ParenCloseMode]():     {"before", "after"},
}

func validateValues(cfg *Config) error {
	return eachOption("", reflect.ValueOf(cfg).Elem(), func(name string, v reflect.Value) error {
		value := v.String()
		allowed, ok := enumValues[v.Type()]
		if more := canonicalOnly[name]; ok && more != "" && !slices.Contains(allowed, more) {
			allowed = append(slices.Clone(allowed), more)
		}
		if ok && value != "" && !slices.Contains(allowed, value) {
			return fmt.Errorf("%s must be %s, got %q", name, strings.Join(allowed, "|"), value)
		}
		return CheckEngineValue(cfg.Layout.Engine, name, value)
	})
}

func findConfig() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return FindConfig(dir), nil
}

// FindConfig returns the .pg_procrustes.yaml nearest to dir — dir itself, then each of its
// parents — or "" when there is none.
func FindConfig(dir string) string {
	for {
		candidate := filepath.Join(dir, ".pg_procrustes.yaml")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// ConfigPathFor returns the config file that applies to the source file path (which does
// not have to exist): the nearest .pg_procrustes.yaml above the file's own directory, so
// the result does not depend on where the program is run from. Without one it falls back
// to the nearest above the working directory; "" means built-in defaults.
func ConfigPathFor(file string) string {
	if abs, err := filepath.Abs(file); err == nil {
		if found := FindConfig(filepath.Dir(abs)); found != "" {
			return found
		}
	}
	found, _ := findConfig()
	return found
}

// BlankLinesBetween returns the number of blank lines to put between statements, or -1
// for "preserve".
func (c *Config) BlankLinesBetween() (int, error) {
	v := strings.TrimSpace(c.BlankLinesBetweenStatements)
	if v == "" || v == "preserve" {
		return -1, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > 10 {
		return 0, fmt.Errorf("blank_lines_between_statements must be preserve or a number from 0 to 10, got %q", c.BlankLinesBetweenStatements)
	}
	return n, nil
}

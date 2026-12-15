package syntax

import (
	"slices"
	"strings"
	"testing"
)

func TestDeclarationAndFieldLookahead(test *testing.T) {
	chunk, err := Parse(`global <const> first, second = 1, 2
		global <const> *
		global = { first, second = first, global = second, global }`)
	if err != nil {
		test.Fatal(err)
	}
	named := chunk.Body[0].(*Global)
	if !slices.Equal(named.Names, []string{"first", "second"}) ||
		!slices.Equal(named.Attributes, []Attribute{Constant, Constant}) {
		test.Fatalf("shared attribute lost in declaration: %+v", named)
	}
	all := chunk.Body[1].(*Global)
	if !all.Collective || !slices.Equal(all.Attributes, []Attribute{Constant}) {
		test.Fatalf("wrong collective declaration: %+v", all)
	}
	assignment := chunk.Body[2].(*Assignment)
	fields := assignment.Values[0].(*Table).Fields
	if assignment.Targets[0].(*Name).Text != "global" || len(fields) != 4 ||
		fields[0].Key != nil || fields[1].Key.(*Literal).Text != "second" ||
		fields[2].Key.(*Literal).Text != "global" || fields[3].Key != nil {
		test.Fatal("lookahead confused a name with a declaration or a field key")
	}
}

func TestPositionsAcrossLongBodies(test *testing.T) {
	source := "local function saved()\n" + strings.Repeat(";", 4096) + "\nreturn visit(\n1, 2, 3, 4, 5, 6\n)\n"
	_, err := Parse(source)
	if err == nil || !strings.Contains(err.Error(), "'end' expected (to close 'function' at line 1)") {
		test.Fatalf("lost the opening keyword: %v", err)
	}
	chunk, err := Parse(source + "end\n-- trailing comment\n")
	if err != nil {
		test.Fatal(err)
	}
	local := chunk.Body[0].(*Local)
	function := local.Values[0].(*Function)
	call := function.Body[0].(*Return).Values[0].(*Call)
	if local.Names[0] != "saved" || call.Open.Line != 3 || call.LastToken().Line != 5 ||
		function.End.Line != 6 || chunk.End != function.End {
		test.Fatalf("wrong name or positions: %v, %+v, %+v, %+v", local.Names, call.Open, call.LastToken(), chunk.End)
	}
}

func TestParserReportsTheFirstError(test *testing.T) {
	_, err := Parse("local = 'unterminated")
	if err == nil || err.Error() != "1:7: <name> expected near '='" {
		test.Fatalf("unexpected first error: %v", err)
	}
}

func TestMultilineTokensAndComments(test *testing.T) {
	const source = "--[=[\r\nskip ]]\n]=]\r\nreturn [[one\r\ntwo]]\n"
	chunk, err := Parse(source)
	if err != nil {
		test.Fatal(err)
	}
	value := chunk.Body[0].(*Return).Values[0].(*Literal)
	if value.Text != "one\ntwo" || value.Position().Line != 4 || value.LastToken().Line != 5 ||
		chunk.End != value.Position() {
		test.Fatalf("wrong multiline token or position: %+v, chunk ends at %+v", value, chunk.End)
	}
	_, err = Parse("return 1\n--[=[\nmissing delimiter\n]]")
	if err == nil || !strings.Contains(err.Error(), "unfinished long comment (starting at line 2)") {
		test.Fatalf("lost the start of the comment: %v", err)
	}
}

// empty statements and comments add no nodes to the syntax tree.
func TestParserStorageForIgnoredSource(test *testing.T) {
	allocations := func(source string) float64 {
		return testing.AllocsPerRun(5, func() {
			if _, err := Parse(source); err != nil {
				test.Fatal(err)
			}
		})
	}
	for _, padding := range []struct{ short, long string }{
		{";", strings.Repeat(";", 8192)},
		{"--[=[x]=]", "--[=[" + strings.Repeat("x", 8192) + "]=]"},
	} {
		short := allocations(padding.short + "return 42")
		long := allocations(padding.long + "return 42")
		if long > short {
			test.Fatalf("extending %q increased allocations from %.0f to %.0f", padding.short, short, long)
		}
	}
}

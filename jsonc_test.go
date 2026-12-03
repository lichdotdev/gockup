package gockup

import (
	"strings"
	"testing"
)

func TestAMemberGoesInAndOutOfJSONLeavingTheRest(t *testing.T) {
	for name, c := range map[string]struct{ src, want string }{
		"no servers yet": {
			"{\n  // mine\n  \"theme\": \"dark\" // keep\n}\n",
			"{\n  // mine\n  \"theme\": \"dark\", // keep\n  \"mcp\": {\n    \"gockup\": 1\n  }\n}\n",
		},
		"beside another, tabs": {
			"{\n\t\"mcp\": {\n\t\t\"a\": {\"x\": [1, 2,]}\n\t}\n}",
			"{\n\t\"mcp\": {\n\t\t\"a\": {\"x\": [1, 2,]},\n\t\t\"gockup\": 1\n\t}\n}",
		},
		"after a trailing comma": {
			"{\n  \"mcp\": {\n    \"a\": \"//}\", /* { */\n  },\n}",
			"{\n  \"mcp\": {\n    \"a\": \"//}\", /* { */\n    \"gockup\": 1\n  },\n}",
		},
		"on one line":       {`{"mcp":{"a":1}}`, "{\"mcp\":{\"a\":1,\n    \"gockup\": 1\n  }}"},
		"in an empty one":   {"{\n  \"mcp\": {}\n}", "{\n  \"mcp\": {\n    \"gockup\": 1\n  }\n}"},
		"in an empty file":  {"", "{\n  \"mcp\": {\n    \"gockup\": 1\n  }\n}\n"},
		"over its old self": {"{\"mcp\": {\"gockup\": {\"command\": \"/old\"}, \"b\": 2}}", "{\"mcp\": {\"gockup\": 1, \"b\": 2}}"},
		"Windows lines":     {"{\r\n  \"a\": 1 // x\r\n}\r\n", "{\r\n  \"a\": 1, // x\r\n  \"mcp\": {\r\n    \"gockup\": 1\r\n  }\r\n}\r\n"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := setJSONMember(c.src, "mcp", "gockup", "1")
			if err != nil || got != c.want {
				t.Fatalf("set: %v\n%s\nwant\n%s", err, got, c.want)
			}
			if _, err := parseJSONC(got); err != nil {
				t.Errorf("what was written does not parse: %v", err)
			}
			out, err := removeJSONMember(got, "mcp", "gockup")
			if err != nil || strings.Contains(out, "gockup") {
				t.Fatalf("remove: %v\n%s", err, out)
			}
			if _, err := parseJSONC(out); err != nil {
				t.Errorf("without it, it does not parse: %v\n%s", err, out)
			}
		})
	}
}

func TestRemovingTheLastMemberKeepsTheOneBefore(t *testing.T) {
	src := "{\n  \"mcp\": {\n    \"a\": 1, // one\n    \"gockup\": 1\n  }\n}"
	want := "{\n  \"mcp\": {\n    \"a\": 1 // one\n  }\n}"
	if got, err := removeJSONMember(src, "mcp", "gockup"); err != nil || got != want {
		t.Errorf("%v\n%s", err, got)
	}
}

func TestBrokenJSONIsRefusedWithItsLine(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"{\n  \"a\": 1\n  \"b\": 2\n}", "line 3: a comma is missing"},
		{"{\n  \"a\": oops\n}", "line 2: not a JSON value"},
		{"{\n  \"a", "line 2: a string without its end"},
		{"{\n", "line 2: a name in quotes is missing"},
		{"{} {}", "line 1: text after the end"},
		{"{,}", "line 1: a name in quotes is missing"},
		{"{\"a\":[1", "line 1: a comma is missing"},
		{"{ /* ", "line 1: a comment without its end"},
		{"[]", "it is not an object"},
		{`{"mcp": []}`, `its "mcp" is not an object`},
	} {
		if _, err := setJSONMember(c.src, "mcp", "gockup", "1"); err == nil || err.Error() != c.want {
			t.Errorf("%q: %v, want %s", c.src, err, c.want)
		}
	}
}

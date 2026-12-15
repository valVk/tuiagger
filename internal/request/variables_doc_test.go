package request

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/brianvoe/gofakeit/v6"
)

// What VARIABLES.md says about variables.
func TestDocumentedInterpolation(t *testing.T) {
	vars := map[string]string{
		"anotherPort": "34", "name": "anotherPort", "port": "{{anotherPort}}", "url": "http://localhost:{{port}}",
		"loop": "{{loop}}", "seven": "{{fake.number(7,7)}}", "max": "7",
	}
	for in, want := range map[string]string{
		"{{name}}":                   "anotherPort", // a value is text, not a reference
		"{{port}}":                   "34",
		"{{url}}/x":                  "http://localhost:34/x",
		"{{loop}}":                   "{{loop}}",
		"{{unknown}}":                "{{unknown}}",
		"{{ port }}":                 "{{ port }}",
		"{port}":                     "{port}",
		"{{seven}}":                  "7",
		"{{fake.number(7,{{max}})}}": "7",
	} {
		if got := Interpolate(in, vars); got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
	}
}

// Every {{fake...}} in VARIABLES.md works.
func TestDocumentedFakeFunctions(t *testing.T) {
	doc, err := os.ReadFile("../../VARIABLES.md")
	if err != nil {
		t.Fatal(err)
	}
	calls := fakePattern.FindAllString(string(doc), -1)
	if len(calls) < 20 {
		t.Fatalf("only %d examples", len(calls))
	}
	for _, call := range calls {
		if strings.Contains(call, "fake.function") {
			continue
		}
		if got := Interpolate(call, nil); got == call || got == "" {
			t.Errorf("%s: %v", call, CheckFake(call))
		}
	}
}

func TestFakeArguments(t *testing.T) {
	for in, want := range map[string]string{
		"{{fake.number(3, 5)}}":                                `[345]`,
		"{{fake.Number(3,3)}}-{{fake.number(4,4)}}":            `3-4`,
		"{{fake.digitn(8)}}":                                   `\d{8}`,
		"{{fake.password(true,false,false,false,false,20)}}":   `[a-z]{20}`,
		"{{fake.regex([a-c]{3})}}":                             `[a-c]{3}`,
		`{{fake.regex("x{2,2}(y)")}}`:                          `xxy`,
		"{{fake.randomstring('a, b', \"c\")}}":                 `a, b|c`,
		"{{fake.randomint(8,9)}}":                              `[89]`,
		"{{fake.date(yyyy-MM-dd)}}":                            `\d{4}-\d\d-\d\d`,
		"{{fake.daterange(2024-01-01,2024-01-31,yyyy-MM-dd)}}": `2024-01-\d\d`,
		"{{fake.bool}}":                                        `true|false`,
		"{{fake.person()}}":                                    `\{.*\}`,
		"{{fake.pasttime}}":                                    `\d{4}-\d\d-\d\dT.*`,
	} {
		if got := Interpolate(in, nil); !regexp.MustCompile(`^(?:` + want + `)$`).MatchString(got) {
			t.Errorf("%s: got %q", in, got)
		}
	}
	for in, want := range map[string]string{
		"a {{fake.nope}}":                 "no such function",
		"{{fake.json}}":                   "no such function",
		"{{fake.template('{{x}}')}}":      "no such function",
		"{{fake.number(a,b)}}":            "fake.number(a,b)",
		"{{fake.number(1,2,3)}}":          "takes 2 arguments",
		"{{fake.regex('a)}}":              "quote",
		"{{fake.sentence(999999999)}}":    "more than",
		"{{fake.paragraph(999,999,999)}}": "more than",
		"{{fake.digitn(99999999999)}}":    "more than",
		"{{fake.digitn}}":                 "fake.digitn",
		"{{fake.number(1,2}}":             "write {{fake.email}}",
		"{{faker.internet.email()}}":      "is now {{fake",
	} {
		got := Interpolate(in, nil)
		if err := CheckFake(got); got != in || err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %q, %v", in, got, err)
		}
	}
	if err := CheckFake("{{port}} fake.email"); err != nil {
		t.Error(err)
	}
}

// No function panics or hangs when called bare.
func TestAllFakeFunctions(t *testing.T) {
	for name := range gofakeit.FuncLookups {
		_, _ = callFake(name, "")
	}
}

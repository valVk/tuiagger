package request

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/brianvoe/gofakeit/v6"
)

// fakePattern matches {{fake.function}} and {{fake.function(arguments)}}. Arguments
// may contain braces and parentheses, as regular expressions do.
var fakePattern = regexp.MustCompile(`\{\{fake\.([a-zA-Z0-9_]+)(?:\((.*?)\))?\}\}`)

// notFake are gofakeit functions that make files, take other functions or
// templates, or repeat them any number of times. A request may come from
// someone else's spec.
var notFake = map[string]bool{
	"csv": true, "json": true, "xml": true, "sql": true, "fixed_width": true, "template": true, "generate": true,
	"imagejpeg": true, "imagepng": true, "svg": true, "map": true, "weighted": true, "teams": true,
}

// maxFakeSize limits the product of all lengths and counts of a call.
const maxFakeSize = 10000

// callFake runs the gofakeit function called name, in any case, with
// arguments as typed between the parentheses.
func callFake(name, arguments string) (out string, err error) {
	defer func() {
		if r := recover(); r != nil { // for some impossible ranges
			err = fmt.Errorf("fake.%s(%s): %v", name, arguments, r)
		}
	}()
	info := gofakeit.GetFuncLookup(strings.ToLower(name))
	if info == nil || notFake[strings.ToLower(name)] {
		return "", fmt.Errorf("fake.%s: there is no such function, see VARIABLES.md", name)
	}
	args, err := splitArguments(arguments)
	if err != nil {
		return "", fmt.Errorf("fake.%s(%s): %w", name, arguments, err)
	}
	params, err := fakeParams(info, args)
	if err != nil {
		return "", fmt.Errorf("fake.%s(%s): %w", name, arguments, err)
	}
	value, err := info.Generate(gofakeit.NewCrypto().Rand, params, info)
	if err != nil {
		return "", fmt.Errorf("fake.%s(%s): %w", name, arguments, err)
	}
	if t, ok := value.(time.Time); ok {
		return t.Format(time.RFC3339), nil
	}
	switch reflect.ValueOf(value).Kind() {
	case reflect.Map, reflect.Slice, reflect.Struct, reflect.Pointer:
		encoded, err := json.Marshal(value)
		return string(encoded), err
	}
	return fmt.Sprint(value), nil
}

// fakeParams assigns arguments to a function's parameters, in order. Those
// left out keep their defaults.
func fakeParams(info *gofakeit.Info, args []string) (*gofakeit.MapParams, error) {
	params := gofakeit.NewMapParams()
	if len(info.Params) == 1 && strings.HasPrefix(info.Params[0].Type, "[]") {
		for _, arg := range args {
			params.Add(info.Params[0].Field, arg)
		}
		return params, nil
	}
	if len(args) > len(info.Params) {
		return nil, fmt.Errorf("takes %d arguments, not %d; put quotes around text with a comma", len(info.Params), len(args))
	}
	size := 1
	for i, arg := range args {
		field := info.Params[i].Field
		if strings.HasSuffix(field, "count") || field == "length" || field == "numdice" {
			if n, err := strconv.Atoi(arg); err == nil && n > 0 {
				if n > maxFakeSize || size*n > maxFakeSize {
					return nil, fmt.Errorf("more than %d is not supported", maxFakeSize)
				}
				size *= n
			}
		}
		params.Add(field, arg)
	}
	return params, nil
}

// splitArguments splits at commas outside of quotes.
func splitArguments(s string) ([]string, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	var args []string
	var quote rune
	start := 0
	add := func(arg string) {
		arg = strings.TrimSpace(arg)
		if n := len(arg); n > 1 && (arg[0] == '"' || arg[0] == '\'') && arg[n-1] == arg[0] {
			arg = arg[1 : n-1]
		}
		args = append(args, arg)
	}
	for i, c := range s {
		switch {
		case quote != 0 && c == quote:
			quote = 0
		case quote != 0:
		case (c == '"' || c == '\'') && strings.TrimSpace(s[start:i]) == "":
			quote = c
		case c == ',':
			add(s[start:i])
			start = i + 1
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("a quote is not closed")
	}
	add(s[start:])
	return args, nil
}

// CheckFake explains the first {{fake...}} that Interpolate left in text.
func CheckFake(text string) error {
	if strings.Contains(text, "{{faker.") {
		return fmt.Errorf("{{faker...}} is now {{fake...}} with other names, see VARIABLES.md")
	}
	i := strings.Index(text, "{{fake.")
	if i < 0 {
		return nil
	}
	if call := fakePattern.FindStringSubmatchIndex(text[i:]); call != nil && call[0] == 0 {
		match := fakePattern.FindStringSubmatch(text[i:])
		_, err := callFake(match[1], match[2])
		return err
	}
	line, _, _ := strings.Cut(text[i:], "\n")
	return fmt.Errorf("%.40s: write {{fake.email}} or {{fake.number(1,10)}}", line)
}

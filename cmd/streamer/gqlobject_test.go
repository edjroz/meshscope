package main

import "testing"

// TestGqlObject covers the JSON-object -> GraphQL-input-literal
// transform: keys lose their double quotes, string values keep them,
// numbers/bools/nulls pass through unchanged.
func TestGqlObject(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{`{}`, `{}`},
		{`{"name":"Alice"}`, `{name:"Alice"}`},
		{`{"name":"Alice","age":30}`, `{name:"Alice",age:30}`},
		{`{"flag":true,"opt":null}`, `{flag:true,opt:null}`},
		// embedded colon inside a string value must not be confused
		// with a key/value separator.
		{`{"url":"http://x:9181"}`, `{url:"http://x:9181"}`},
	}
	for _, c := range cases {
		got := gqlObject([]byte(c.in))
		if got != c.want {
			t.Errorf("gqlObject(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

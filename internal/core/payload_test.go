package core

import "testing"

func TestContextInspectorClassifications(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  PayloadKind
	}{
		{"json object", `{"name":"myL4uncher","pureGo":true}`, PayloadJSON},
		{"jwt token", `eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.sig`, PayloadJWT},
		{"hex color", `#4F7CFF`, PayloadColor},
		{"rgb color", `rgb(79, 124, 255)`, PayloadColor},
		{"uuid v4", `550e8400-e29b-41d4-a716-446655440000`, PayloadUUID},
		{"unix seconds", `1735312784`, PayloadTimestamp},
		{"unix millis", `1735312784123`, PayloadTimestamp},
		{"https url", `https://mygo.run/docs`, PayloadURL},
		{"bare domain", `github.com/egoist/mygo`, PayloadURL},
		{"base64 text", `SGVsbG8gbXlMNHVuY2hlciE=`, PayloadBase64},
		{"math expr", `(128 + 256) * 4`, PayloadMath},
		{"plain text", `just a simple sentence for scratchpad`, PayloadText},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := InspectText(tc.input)
			if !p.HasTag(tc.want) {
				t.Fatalf("InspectText(%q): primary=%q tags=%v, want tag %q", tc.input, p.Primary, p.Tags, tc.want)
			}
		})
	}
}

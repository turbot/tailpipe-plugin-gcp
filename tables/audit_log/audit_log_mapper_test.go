package audit_log

import (
	"context"
	"testing"
)

func mapThirdParty(t *testing.T, principal string, in func(string) any) map[string]string {
	t.Helper()
	line := `{"insertId":"a","logName":"projects/p/logs/cloudaudit.googleapis.com%2Factivity",` +
		`"timestamp":"2026-01-01T00:00:00Z","protoPayload":{"authenticationInfo":` +
		`{"principalEmail":"x@example.com","thirdPartyPrincipal":` + principal + `}}}`

	row, err := (&AuditLogMapper{}).Map(context.Background(), in(line))
	if err != nil {
		t.Fatalf("Map returned an error: %v", err)
	}
	if row == nil || row.AuthenticationInfo == nil {
		t.Fatalf("expected a row with authentication info, got %+v", row)
	}
	if row.AuthenticationInfo.PrincipalEmail != "x@example.com" {
		t.Fatalf("unexpected principal email %q", row.AuthenticationInfo.PrincipalEmail)
	}
	return row.AuthenticationInfo.ThirdPartyPrincipal
}

func TestMapFromBucketJson_ThirdPartyPrincipal(t *testing.T) {
	inputs := map[string]func(string) any{
		"string": func(s string) any { return s },
		"bytes":  func(s string) any { return []byte(s) },
	}
	cases := []struct {
		name string
		in   string
		want map[string]string
	}{
		{"strings are kept", `{"sub":"abc","iss":"https://x"}`, map[string]string{"sub": "abc", "iss": "https://x"}},
		{"object value is JSON-encoded", `{"claims":{"a":1,"b":"c"}}`, map[string]string{"claims": `{"a":1,"b":"c"}`}},
		{"number value is JSON-encoded", `{"exp":1700000000}`, map[string]string{"exp": "1700000000"}},
		{"bool value is JSON-encoded", `{"verified":true}`, map[string]string{"verified": "true"}},
		{"array value is JSON-encoded", `{"aud":["a","b"]}`, map[string]string{"aud": `["a","b"]`}},
		{"null value is JSON-encoded", `{"x":null}`, map[string]string{"x": "null"}},
		{"mixed", `{"sub":"abc","claims":{"k":"v"}}`, map[string]string{"sub": "abc", "claims": `{"k":"v"}`}},
		{"empty object", `{}`, map[string]string{}},
	}
	for _, tc := range cases {
		for iname, in := range inputs {
			t.Run(tc.name+"/"+iname, func(t *testing.T) {
				got := mapThirdParty(t, tc.in, in)
				if len(got) != len(tc.want) {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
				for k, v := range tc.want {
					if got[k] != v {
						t.Fatalf("key %q: got %q, want %q", k, got[k], v)
					}
				}
			})
		}
	}
}

func TestMapFromBucketJson_InvalidJSONIsAnError(t *testing.T) {
	if _, err := (&AuditLogMapper{}).Map(context.Background(), `{"protoPayload":`); err == nil {
		t.Fatal("expected an error for malformed JSON")
	}
}

package oauth

import "testing"

func TestCheckIssuer(t *testing.T) {
	const want = "https://auth.example.com"
	cases := []struct {
		name      string
		iss       string
		supported bool
		ok        bool
	}{
		{"advertised and matching", want, true, true},
		{"trailing slash is the same issuer", want + "/", true, true},
		{"advertised but missing", "", true, false},
		{"advertised and different", "https://evil.example.com", true, false},
		{"not advertised and absent", "", false, true},
		{"not advertised but matching", want, false, true},
		{"not advertised and different", "https://evil.example.com", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := checkIssuer(tc.iss, want, tc.supported); (err == nil) != tc.ok {
				t.Fatalf("checkIssuer(%q, supported=%v) = %v, want ok=%v", tc.iss, tc.supported, err, tc.ok)
			}
		})
	}
}

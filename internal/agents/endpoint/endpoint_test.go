package endpoint

import "testing"

func TestSameOrigin(t *testing.T) {
	saved := "https://api.openai.com/v1"
	for other, same := range map[string]bool{
		"https://api.openai.com/v1/":                 true,
		"https://api.openai.com/v2":                  true,
		"https://API.openai.com/v1/chat/completions": true,
		"https://attacker.example/v1":                false,
		"https://api.openai.com.attacker.example":    false,
		"http://api.openai.com/v1":                   false,
		"https://api.openai.com:8443/v1":             false,
		"api.openai.com/v1":                          false,
		"":                                           false,
	} {
		if got := SameOrigin(saved, other); got != same {
			t.Errorf("%q: %v", other, got)
		}
	}
	if SameOrigin("", "") {
		t.Error("no address is no origin")
	}
}

func TestIsLocalIncludesCGNAT(t *testing.T) {
	for raw, want := range map[string]bool{
		"http://127.0.0.1:11434/v1":  true,
		"http://100.64.0.1:11434/v1": true,
		"http://100.100.1.2:8080/v1": true,
		"http://100.127.255.254/v1":  true,
		"http://100.128.0.1/v1":      false,
		"https://api.openai.com/v1":  false,
	} {
		if got := IsLocal(raw); got != want {
			t.Errorf("IsLocal(%q) = %v, want %v", raw, got, want)
		}
	}
}

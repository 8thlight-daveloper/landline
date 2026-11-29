package hubclient

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func TestAKeyRefusalCarriesTheReasonAndTheSignedClockDifferenceFromTheAnswer(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		body       string
		reason     string
		difference int64
	}{
		{"clock ahead", `{"error":"x","reason":"clock","clock_difference":437}`, "clock", 437},
		{"clock behind", `{"error":"x","reason":"clock","clock_difference":-437}`, "clock", -437},
		{"refused", `{"error":"x","reason":"refused"}`, "refused", 0},
		{"no reason", `{"error":"x"}`, "refused", 0},
		{"clock with no difference", `{"error":"x","reason":"clock"}`, "refused", 0},
		{"clock with a difference in quotes", `{"error":"x","reason":"clock","clock_difference":"75"}`, "refused", 0},
		{"clock with a fractional difference", `{"error":"x","reason":"clock","clock_difference":75.5}`, "refused", 0},
		{"clock with a null difference", `{"error":"x","reason":"clock","clock_difference":null}`, "refused", 0},
		{"an unknown reason", `{"error":"x","reason":"weather","clock_difference":75}`, "refused", 0},
	}
	for _, each := range cases {
		t.Run(each.name, func(t *testing.T) {
			t.Parallel()
			server, _ := reasonRefusingHub(t, each.body)
			_, err := NewWith(server.URL, Credential{Machine: "linux-box", Key: reasonKey()}).Agents()
			var refusal KeyRefusal
			if !errors.As(err, &refusal) {
				t.Fatalf("%v is not a KeyRefusal", err)
			}
			if refusal.Reason != each.reason || refusal.ClockDifference != each.difference {
				t.Errorf("reason %q and difference %d, want %q and %d", refusal.Reason, refusal.ClockDifference, each.reason, each.difference)
			}
		})
	}
}

func keyFrom(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestACredentialDigestDiffersPerCredentialAndIsStableForTheSameOne(t *testing.T) {
	t.Parallel()
	keyOne, keyTwo := keyFrom(t), keyFrom(t)
	same := func(a, b Credential) bool { return a.Digest() == b.Digest() }
	if !same(Credential{Secret: "alpha-secret"}, Credential{Secret: "alpha-secret"}) || !same(Credential{Machine: "alpha", Key: keyOne}, Credential{Machine: "alpha", Key: keyOne}) {
		t.Error("the digest of one credential changes between calls")
	}
	for name, pair := range map[string][2]Credential{
		"secrets":          {{Secret: "alpha-secret"}, {Secret: "bravo-secret"}},
		"keys":             {{Machine: "alpha", Key: keyOne}, {Machine: "alpha", Key: keyTwo}},
		"machines":         {{Machine: "alpha", Key: keyOne}, {Machine: "bravo", Key: keyOne}},
		"a secret and key": {{Secret: "alpha-secret"}, {Machine: "alpha", Key: keyOne}},
	} {
		if same(pair[0], pair[1]) {
			t.Errorf("two credentials that differ in their %s have one digest", name)
		}
	}
}

func reversed(text string) string {
	runes := []rune(text)
	for i, j := 0, len(runes)-1; i < j; i, j = i+1, j-1 {
		runes[i], runes[j] = runes[j], runes[i]
	}
	return string(runes)
}

func sharesARun(digest, text string, length int) (string, bool) {
	for _, each := range []string{text, reversed(text)} {
		for start := 0; start+length <= len(each); start++ {
			if run := each[start : start+length]; strings.Contains(digest, run) {
				return run, true
			}
		}
	}
	return "", false
}

func TestACredentialDigestHasOneLengthWhateverTheCredentialIs(t *testing.T) {
	t.Parallel()
	key := keyFrom(t)
	want := len(Credential{Secret: "abcde"}.Digest())
	if want == 0 {
		t.Fatal("the digest is empty")
	}
	for name, c := range map[string]Credential{
		"a secret of 50":   {Secret: strings.Repeat("abcdef0123", 5)},
		"a machine key":    {Machine: "alpha", Key: key},
		"a longer machine": {Machine: "alpha-bravo-charlie-delta", Key: key},
	} {
		if got := len(c.Digest()); got != want {
			t.Errorf("%s: the digest is %d characters, want %d, the length for a secret of 5", name, got, want)
		}
	}
}

func TestACredentialDigestSharesNoRunOfSixCharactersOfTheSecretAndNoRunOfEightOfTheKeyInAnyForm(t *testing.T) {
	t.Parallel()
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i*7 + 3)
	}
	key := ed25519.NewKeyFromSeed(seed)
	secret := "abcdef0123456789fedcba9876543210"
	if run, found := sharesARun(Credential{Secret: secret}.Digest(), secret, 6); found {
		t.Errorf("the digest of a secret holds the run %q of it or of its reverse", run)
	}
	digest := Credential{Machine: "alpha", Key: key}.Digest()
	forms := map[string]string{
		"seed base64": base64.StdEncoding.EncodeToString(key.Seed()),
		"seed hex":    hex.EncodeToString(key.Seed()),
		"key base64":  base64.StdEncoding.EncodeToString(key),
		"key hex":     hex.EncodeToString(key),
	}
	for name, form := range forms {
		if run, found := sharesARun(digest, form, 8); found {
			t.Errorf("the digest of a key holds the run %q of its %s or of its reverse", run, name)
		}
	}
}

func TestAClientReportsTheDigestOfTheCredentialItReads(t *testing.T) {
	t.Parallel()
	key := keyFrom(t)
	for _, c := range []Credential{{Secret: "alpha-secret"}, {Machine: "alpha", Key: key}} {
		if got := NewWith("http://127.0.0.1:1", c).CredentialDigest(); got != c.Digest() {
			t.Errorf("got %q, want %q", got, c.Digest())
		}
	}
}

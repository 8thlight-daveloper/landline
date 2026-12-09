package instance

import (
	"strings"
	"testing"
)

func TestValidAcceptsOneToOneHundredTwentyEightPrintableBytes(t *testing.T) {
	for name, id := range map[string]string{
		"one letter": "a", "one space": " ", "extremes": " ~", "slash": "../x", "128 bytes": strings.Repeat("x", 128),
	} {
		if !Valid(id) {
			t.Errorf("%s should be valid", name)
		}
	}
	for name, id := range map[string]string{
		"empty": "", "129 bytes": strings.Repeat("x", 129), "tab": "a\tb", "delete": "a\x7f", "non ASCII": "café", "newline": "a\nb",
	} {
		if Valid(id) {
			t.Errorf("%s should be invalid", name)
		}
	}
}

func TestResolvePrefersAValidFlagFallsBackOnlyWhenTheFlagIsEmptyAndNeverFallsBackFromAnInvalidFlag(t *testing.T) {
	cases := []struct {
		name, flag, variable, want string
		err                        error
	}{
		{"flag wins", "from-flag", "from-env", "from-flag", nil},
		{"empty flag falls back", "", "from-env", "from-env", nil},
		{"variable only", "", "from-env", "from-env", nil},
		{"invalid flag does not fall back", "a\tb", "from-env", "", ErrInvalid},
		{"invalid variable", "", strings.Repeat("x", 129), "", ErrInvalid},
		{"nothing", "", "", "", ErrMissing},
	}
	for _, c := range cases {
		got, err := Resolve(c.flag, c.variable)
		if got != c.want || err != c.err {
			t.Errorf("%s: got %q %v", c.name, got, err)
		}
	}
}

func TestPathsAreNamedByTheFirstThirtyTwoHexCharactersOfTheSHA256AndNeverByTheId(t *testing.T) {
	paths := PathsFor("/home/p", "../../x")
	if len(Hash("rex-1")) != 32 {
		t.Fatal("the hash is not 32 characters")
	}
	if strings.Contains(paths.Socket, "..") || !strings.HasSuffix(paths.Socket, Hash("../../x")+".sock") || !strings.HasSuffix(paths.Lock, Hash("../../x")+".lock") {
		t.Errorf("%+v", paths)
	}
	if paths.Folder != "/home/p/.local/share/landline/navigators" {
		t.Errorf("%s", paths.Folder)
	}
}

func TestTheSocketPathLimitAllowsExactlyTheLimit(t *testing.T) {
	if SocketLimit("darwin") != 103 || SocketLimit("linux") != 107 {
		t.Fatal("limits")
	}
	if err := CheckSocketLength(strings.Repeat("p", 103), 103); err != nil {
		t.Errorf("exactly the limit: %v", err)
	}
	err := CheckSocketLength(strings.Repeat("p", 104), 103)
	if err == nil || !strings.Contains(err.Error(), "103") || !strings.Contains(err.Error(), strings.Repeat("p", 104)) {
		t.Errorf("one over: %v", err)
	}
}

package acceptance

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

var (
	navigateUsageLine  = regexp.MustCompile(`(?m)^\s+navigate\s`)
	selectionUsageLine = regexp.MustCompile(`(?m)^\s+selection\s`)
)

func showsNavigatorUsage(text string) bool {
	return showsUsage(text) && navigateUsageLine.MatchString(text) && selectionUsageLine.MatchString(text)
}

func nothingCreatedUnder(t *testing.T, home string) {
	t.Helper()
	if _, err := os.Lstat(navigatorFolder(home)); err == nil {
		t.Errorf("%s exists, so a command that should only refuse created the navigators folder", navigatorFolder(home))
	}
}

func TestTheUsageListsTheNavigateAndSelectionCommands(t *testing.T) {
	t.Parallel()
	home := shortHome(t, 0)
	result := runBin(t, build(t), isolatedEnv(home), "help")
	if result.code != 0 || !navigateUsageLine.MatchString(result.stdout) || !selectionUsageLine.MatchString(result.stdout) {
		t.Fatalf("help: %+v", result)
	}
	for _, flag := range []string{"--instance", "--json", "--project"} {
		if !strings.Contains(result.stdout, flag) {
			t.Errorf("the usage does not mention %s", flag)
		}
	}
}

func TestSelectionAcceptsEveryInstanceIdOfOneToOneHundredTwentyEightPrintableBytesAndSaysNoNavigatorIsRunning(t *testing.T) {
	t.Parallel()
	w := newQueryRig(t)
	for name, instance := range map[string]string{
		"one letter":             "a",
		"one space":              " ",
		"the printable extremes": " ~!",
		"with a slash":           "../../etc/passwd",
		"with quotes":            `a"b'c\d`,
		"128 bytes":              strings.Repeat("x", 128),
	} {
		result := w.query(instance)
		if result.code != 5 || result.stdout != "" || !oneLine(result.stderr) {
			t.Errorf("%s: %+v", name, result)
		}
	}
}

func TestSelectionRefusesAnInstanceIdThatIsNotOneToOneHundredTwentyEightPrintableAsciiBytesWithUsageAndExitTwo(t *testing.T) {
	t.Parallel()
	w := newQueryRig(t)
	for name, instance := range map[string]string{
		"129 bytes":     strings.Repeat("x", 129),
		"a tab":         "a\tb",
		"a newline":     "a\nb",
		"delete":        "a\x7fb",
		"a bell":        "\x07",
		"non ASCII":     "café",
		"a long digit":  strings.Repeat("9", 300),
		"escape":        "\x1b[31m",
		"carriage line": "a\rb",
	} {
		result := w.query(instance)
		if result.code != 2 || result.stdout != "" || !showsNavigatorUsage(result.stderr) {
			t.Errorf("%s: %+v", name, result)
		}
	}
	nothingCreatedUnder(t, w.home)
}

func TestSelectionWithNoInstanceFromTheFlagOrTheVariableIsAUsageErrorAndNeverFindsAnotherNavigator(t *testing.T) {
	t.Parallel()
	w := newQueryRig(t)
	serveFake(t, w.home, "someone-else", answerWith(replyLine("someone-else", "selected", nil)))
	for name, env := range map[string][]string{
		"unset":      w.env,
		"empty":      withEnv(w.env, "LANDLINE_NAVIGATOR="),
		"empty flag": withEnv(w.env, "LANDLINE_NAVIGATOR="),
	} {
		args := []string{"selection"}
		if name == "empty flag" {
			args = append(args, "--instance", "")
		}
		result := runBin(t, w.bin, env, args...)
		if result.code != 2 || result.stdout != "" || !showsNavigatorUsage(result.stderr) {
			t.Errorf("%s: %+v", name, result)
		}
	}
}

func TestTheEnvironmentVariableSuppliesTheInstanceWhenTheFlagIsAbsentOrEmptyAndTheFlagWinsOtherwise(t *testing.T) {
	t.Parallel()
	w := newQueryRig(t)
	serveFake(t, w.home, "from-env", answerWith(replyLine("from-env", "selected", map[string]any{"id": "envid"})))
	serveFake(t, w.home, "from-flag", answerWith(replyLine("from-flag", "selected", map[string]any{"id": "flagid"})))
	env := withEnv(w.env, "LANDLINE_NAVIGATOR=from-env")
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"variable only", []string{"selection"}, "envid\n"},
		{"empty flag falls back", []string{"selection", "--instance", ""}, "envid\n"},
		{"flag wins", []string{"selection", "--instance", "from-flag"}, "flagid\n"},
	}
	for _, c := range cases {
		result := runBin(t, w.bin, env, c.args...)
		if result.code != 0 || result.stdout != c.want || result.stderr != "" {
			t.Errorf("%s: %+v", c.name, result)
		}
	}
}

func TestAnInvalidFlagDoesNotFallBackToAValidVariableAndAnInvalidVariableIsAUsageError(t *testing.T) {
	t.Parallel()
	w := newQueryRig(t)
	serveFake(t, w.home, "from-env", answerWith(replyLine("from-env", "selected", nil)))
	withValid := withEnv(w.env, "LANDLINE_NAVIGATOR=from-env")
	result := runBin(t, w.bin, withValid, "selection", "--instance", "bad\tvalue")
	if result.code != 2 || result.stdout != "" || !showsNavigatorUsage(result.stderr) {
		t.Errorf("an invalid flag with a valid variable: %+v", result)
	}
	invalidVariable := withEnv(w.env, "LANDLINE_NAVIGATOR="+strings.Repeat("x", 129))
	result = runBin(t, w.bin, invalidVariable, "selection")
	if result.code != 2 || result.stdout != "" || !showsNavigatorUsage(result.stderr) {
		t.Errorf("an invalid variable: %+v", result)
	}
}

func TestTheQueryFindsTheSocketUnderTheHashOfTheInstanceAndNeverUnderTheInstanceItself(t *testing.T) {
	t.Parallel()
	w := newQueryRig(t)
	instance := "a b/../c d"
	serveFake(t, w.home, instance, answerWith(replyLine(instance, "selected", map[string]any{"id": "hashed"})))
	result := w.query(instance)
	if result.code != 0 || result.stdout != "hashed\n" {
		t.Fatalf("%+v", result)
	}
	if other := w.query("another instance"); other.code != 5 {
		t.Errorf("another instance reached the socket: %+v", other)
	}
	entries, err := os.ReadDir(navigatorFolder(w.home))
	if err != nil || len(entries) != 1 || entries[0].Name() != instanceHash(instance)+".sock" {
		t.Errorf("the folder holds %v, %v", entries, err)
	}
}

func TestASocketPathOfExactlyThePlatformLimitIsAllowedAndOneByteMoreIsRefusedWithTheLimitAndThePath(t *testing.T) {
	t.Parallel()
	limit := socketPathLimit()
	atLimit := shortHome(t, limit-socketPathOverhead)
	over := shortHome(t, limit+1-socketPathOverhead)
	bin := build(t)
	instance := "rex-1"
	if got := len(socketOf(atLimit, instance)); got != limit {
		t.Fatalf("the test path is %d bytes, not %d", got, limit)
	}
	serveFake(t, atLimit, instance, answerWith(replyLine(instance, "selected", nil)))
	if result := runBin(t, bin, isolatedEnv(atLimit), "selection", "--instance", instance); result.code != 0 || result.stdout != "a3f9\n" {
		t.Errorf("at the limit: %+v", result)
	}
	refused := runBin(t, bin, isolatedEnv(over), "selection", "--instance", instance)
	path := socketOf(over, instance)
	if refused.code != 1 || refused.stdout != "" || !oneLine(refused.stderr) || !strings.Contains(refused.stderr, path) || !strings.Contains(refused.stderr, strconv.Itoa(limit)) {
		t.Errorf("one byte over: %+v wanting the path %s and the limit %d", refused, path, limit)
	}
	nothingCreatedUnder(t, over)
}

func TestTheNavigatorRefusesASocketPathOverThePlatformLimitWithExitOneTheLimitAndThePath(t *testing.T) {
	t.Parallel()
	limit := socketPathLimit()
	over := shortHome(t, limit+1-socketPathOverhead)
	w := startNavigatorWorldAt(t, over, "")
	code, text := w.startRefusedNavigator("rex-1")
	if code != 1 || !strings.Contains(text, socketOf(over, "rex-1")) || !strings.Contains(text, strconv.Itoa(limit)) {
		t.Errorf("exit %d: %s", code, text)
	}
	if _, err := os.Lstat(navigatorFolder(over)); err == nil {
		t.Error("the refusal created the navigators folder")
	}
}

func TestNavigateWithStandardInputAndOutputThatAreNotTerminalsPrintsTheUsageOnStandardErrorAndExitsTwo(t *testing.T) {
	t.Parallel()
	w := startNavigatorWorld(t)
	result := runBin(t, w.bin, w.env, "navigate", "--instance", "rex-1")
	if result.code != 2 || result.stdout != "" || !showsNavigatorUsage(result.stderr) {
		t.Errorf("%+v", result)
	}
	nothingCreatedUnder(t, w.home)
}

func TestNavigateWithOnlyOneOfStandardInputAndOutputATerminalPrintsTheUsageAndExitsTwo(t *testing.T) {
	t.Parallel()
	w := startNavigatorWorld(t)
	for name, terminalIn := range map[string]bool{"only input a terminal": true, "only output a terminal": false} {
		code, stderr := w.runWithOneTerminal("rex-1", terminalIn)
		if code != 2 || !showsNavigatorUsage(stderr) {
			t.Errorf("%s: exit %d: %s", name, code, stderr)
		}
	}
	nothingCreatedUnder(t, w.home)
}

func TestNavigateTakesTheInstanceFromTheVariableWhenTheFlagIsAbsentOrEmptyAndTheValidFlagWins(t *testing.T) {
	t.Parallel()
	w := startNavigatorWorld(t)
	env := withoutNoColor(withEnv(w.env, "LANDLINE_NAVIGATOR=from-env"))
	cases := []struct {
		name     string
		args     []string
		instance string
		other    string
	}{
		{"variable only", []string{"navigate"}, "from-env", "from-flag"},
		{"empty flag falls back", []string{"navigate", "--instance", ""}, "from-env", "from-flag"},
		{"flag wins", []string{"navigate", "--instance", "from-flag"}, "from-flag", "from-env"},
	}
	for _, c := range cases {
		nav := w.startNavigatorWith(env, append(c.args, "--interval", navigatorInterval)...)
		nav.instance = c.instance
		nav.waitListening()
		if _, err := os.Lstat(socketOf(w.home, c.other)); err == nil {
			t.Errorf("%s: the socket of %s exists", c.name, c.other)
		}
		nav.press("q")
		nav.waitExit(10 * time.Second)
	}
	nav := w.startNavigatorWith(env, "navigate", "--instance", "bad\tvalue")
	if code := nav.waitExit(10 * time.Second); code != 2 || !showsNavigatorUsage(nav.terminal.Text()) {
		t.Errorf("an invalid flag with a valid variable: exit %d: %s", code, nav.terminal.Text())
	}
}

func TestNavigateWithAnInvalidOrMissingInstanceExitsTwoWithTheUsageAndCreatesNothing(t *testing.T) {
	t.Parallel()
	w := startNavigatorWorld(t)
	for name, args := range map[string][]string{
		"missing":   {"navigate"},
		"too long":  {"navigate", "--instance", strings.Repeat("x", 129)},
		"a control": {"navigate", "--instance", "a\tb"},
	} {
		nav := w.startNavigatorWith(withoutNoColor(withEnv(w.env, "LANDLINE_NAVIGATOR=")), args...)
		code := nav.waitExit(10 * time.Second)
		if code != 2 || !showsNavigatorUsage(nav.terminal.Text()) {
			t.Errorf("%s: exit %d: %s", name, code, nav.terminal.Text())
		}
	}
	nothingCreatedUnder(t, w.home)
}

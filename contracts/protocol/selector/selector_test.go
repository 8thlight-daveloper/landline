package selector

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

const waitFor = 3 * time.Second

type frontEnd struct {
	mu     sync.Mutex
	called int
	read   []byte
	write  string
	err    error
}

func (f *frontEnd) serve(in io.Reader, out io.Writer) error {
	read, _ := io.ReadAll(in)
	f.mu.Lock()
	f.called++
	f.read = read
	f.mu.Unlock()
	if f.write != "" {
		if _, err := io.WriteString(out, f.write); err != nil {
			return err
		}
	}
	return f.err
}

func (f *frontEnd) calls() (int, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.called, string(f.read)
}

type run struct {
	mcp    *frontEnd
	bridge *frontEnd
	out    string
	err    error
}

func serve(t *testing.T, input string, mcp, bridge *frontEnd) run {
	t.Helper()
	var out bytes.Buffer
	selector := newImpl(Options{MCP: mcp.serve, Bridge: bridge.serve})
	err := selector.Serve(strings.NewReader(input), &out)
	return run{mcp: mcp, bridge: bridge, out: out.String(), err: err}
}

func lines(text ...string) string {
	return strings.Join(text, "\n") + "\n"
}

func answers(t *testing.T, out string) []map[string]any {
	t.Helper()
	var decoded []map[string]any
	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		var value map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &value); err != nil {
			t.Fatalf("line %q is not a JSON object: %v", scanner.Text(), err)
		}
		decoded = append(decoded, value)
	}
	return decoded
}

func success(id any) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{}}
}

func failure(id any, code float64, message string) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}}
}

const (
	hello      = `{"jsonrpc":"2.0","id":1,"method":"landline/hello","params":{"bridge":1,"harness":"pi"}}`
	agents     = `{"jsonrpc":"2.0","id":2,"method":"landline/agents"}`
	initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`
	toolsList  = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
	pingSeven  = `{"jsonrpc":"2.0","id":7,"method":"ping"}`
)

func TestALandlineMethodPicksTheBridgeWhichReadsThatRequestAndEverythingAfterIt(t *testing.T) {
	got := serve(t, lines(hello, agents), &frontEnd{}, &frontEnd{})

	if got.err != nil {
		t.Fatalf("Serve = %v", got.err)
	}
	if n, _ := got.mcp.calls(); n != 0 {
		t.Fatalf("MCP called %d times, want 0", n)
	}
	n, read := got.bridge.calls()
	if n != 1 || read != lines(hello, agents) {
		t.Fatalf("bridge called %d times and read %q, want once and %q", n, read, lines(hello, agents))
	}
	if got.out != "" {
		t.Fatalf("the selector wrote %q, want nothing", got.out)
	}
}

func TestInitializePicksMCPWhichReadsThatRequestAndEverythingAfterIt(t *testing.T) {
	got := serve(t, lines(initialize, toolsList), &frontEnd{}, &frontEnd{})

	if n, _ := got.bridge.calls(); n != 0 {
		t.Fatalf("bridge called %d times, want 0", n)
	}
	n, read := got.mcp.calls()
	if n != 1 || read != lines(initialize, toolsList) {
		t.Fatalf("MCP called %d times and read %q, want once and %q", n, read, lines(initialize, toolsList))
	}
	if got.out != "" {
		t.Fatalf("the selector wrote %q, want nothing", got.out)
	}
}

func TestEveryMethodThatDoesNotStartWithLandlineSlashPicksMCP(t *testing.T) {
	for _, method := range []string{"tools/list", "tools/call", "resources/list", "landline", "Landline/hello", "landlinex/hello", "x/landline/hello", "Ping", "PING", " ping"} {
		t.Run(method, func(t *testing.T) {
			request := `{"jsonrpc":"2.0","id":3,"method":"` + method + `"}`
			got := serve(t, lines(request), &frontEnd{}, &frontEnd{})

			if n, _ := got.bridge.calls(); n != 0 {
				t.Fatalf("bridge called for %q", method)
			}
			if n, read := got.mcp.calls(); n != 1 || read != lines(request) {
				t.Fatalf("MCP called %d times and read %q for %q", n, read, method)
			}
		})
	}
}

func TestEveryMethodThatStartsWithLandlineSlashPicksTheBridge(t *testing.T) {
	for _, method := range []string{"landline/hello", "landline/describe", "landline/send", "landline/report", "landline/unknown", "landline/"} {
		t.Run(method, func(t *testing.T) {
			request := `{"jsonrpc":"2.0","id":"r","method":"` + method + `"}`
			got := serve(t, lines(request), &frontEnd{}, &frontEnd{})

			if n, _ := got.mcp.calls(); n != 0 {
				t.Fatalf("MCP called for %q", method)
			}
			if n, read := got.bridge.calls(); n != 1 || read != lines(request) {
				t.Fatalf("bridge called %d times and read %q for %q", n, read, method)
			}
		})
	}
}

func TestTheMethodIsReadAsJSONWhateverTheKeyOrderSpacingOrEscapes(t *testing.T) {
	cases := []struct {
		line   string
		bridge bool
	}{
		{`{"method":"landline/hello","id":1,"jsonrpc":"2.0"}`, true},
		{`{ "jsonrpc" : "2.0" , "id" : 1 , "method" : "landline/hello" }`, true},
		{`{"jsonrpc":"2.0","id":1,"method":"landline\/hello"}`, true},
		{`{"jsonrpc":"2.0","id":1,"method":"\u006candline/hello"}`, true},
		{`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"method":"landline/hello"}}`, false},
		{`{"jsonrpc":"2.0","params":{"method":"landline/hello"},"id":1,"method":"tools/list"}`, false},
	}
	for _, c := range cases {
		t.Run(c.line, func(t *testing.T) {
			got := serve(t, lines(c.line), &frontEnd{}, &frontEnd{})

			chosen, other := got.mcp, got.bridge
			if c.bridge {
				chosen, other = got.bridge, got.mcp
			}
			if n, read := chosen.calls(); n != 1 || read != lines(c.line) {
				t.Fatalf("the expected front end was called %d times and read %q", n, read)
			}
			if n, _ := other.calls(); n != 0 {
				t.Fatalf("the other front end was called")
			}
		})
	}
}

func TestTheLastOfARepeatedKeyWinsAsMCPDoesToday(t *testing.T) {
	got := serve(t, lines(`{"jsonrpc":"2.0","id":7,"method":"landline/hello","method":"ping"}`, `{"jsonrpc":"2.0","id":1,"method":"ping","method":"initialize"}`), &frontEnd{}, &frontEnd{})

	if answered := answers(t, got.out); !reflect.DeepEqual(answered, []map[string]any{success(float64(7))}) {
		t.Fatalf("answers = %v, want the first line answered as a ping", answered)
	}
	if n, _ := got.mcp.calls(); n != 1 {
		t.Fatalf("MCP called %d times, want the second line to pick it", n)
	}
}

func TestKeysAreMatchedWithoutCaseAsMCPDoesToday(t *testing.T) {
	got := serve(t, lines(`{"jsonrpc":"2.0","ID":7,"Method":"ping"}`, `{"jsonrpc":"2.0","Id":2,"METHOD":"landline/hello"}`), &frontEnd{}, &frontEnd{})

	if answered := answers(t, got.out); !reflect.DeepEqual(answered, []map[string]any{success(float64(7))}) {
		t.Fatalf("answers = %v, want the ping answered", answered)
	}
	if n, _ := got.bridge.calls(); n != 1 {
		t.Fatalf("bridge called %d times, want once", n)
	}
}

func TestALineLongerThanSixtyFourKibibytesIsReadWhole(t *testing.T) {
	long := `{"jsonrpc":"2.0","id":1,"method":"landline/hello","params":{"bridge":1,"project":"` + strings.Repeat("a", 200*1024) + `"}}`
	got := serve(t, lines(long), &frontEnd{}, &frontEnd{})

	if n, read := got.bridge.calls(); n != 1 || read != lines(long) {
		t.Fatalf("bridge called %d times and read %d bytes, want once and %d", n, len(read), len(lines(long)))
	}
}

func TestAnAnswerEchoesTheRequestIDExactlyAsSent(t *testing.T) {
	for _, id := range []string{`123456789012345678901`, `1.0`, `-0`, `1e3`, `"a\"b"`, `"\u0041"`, `""`} {
		t.Run(id, func(t *testing.T) {
			got := serve(t, lines(`{"jsonrpc":"2.0","id":`+id+`,"method":"ping"}`, `{"jsonrpc":"2.0","id":`+id+`}`), &frontEnd{}, &frontEnd{})

			written := strings.Split(strings.TrimSuffix(got.out, "\n"), "\n")
			if len(written) != 2 {
				t.Fatalf("output = %q, want two answers", got.out)
			}
			for _, line := range written {
				var value map[string]json.RawMessage
				if err := json.Unmarshal([]byte(line), &value); err != nil {
					t.Fatalf("line %q is not JSON", line)
				}
				if string(value["id"]) != id {
					t.Fatalf("id = %s, want %s as sent", value["id"], id)
				}
			}
		})
	}
}

func TestPingIsAnsweredWithItsOwnIDAndPicksNothing(t *testing.T) {
	pingString := `{"jsonrpc":"2.0","id":"p-1","method":"ping"}`
	got := serve(t, lines(pingSeven, pingString, hello), &frontEnd{}, &frontEnd{})

	want := []map[string]any{success(float64(7)), success("p-1")}
	if answered := answers(t, got.out); !reflect.DeepEqual(answered, want) {
		t.Fatalf("answers = %v, want %v", answered, want)
	}
	if n, read := got.bridge.calls(); n != 1 || read != lines(hello) {
		t.Fatalf("bridge called %d times and read %q, want once and only the hello", n, read)
	}
	if n, _ := got.mcp.calls(); n != 0 {
		t.Fatalf("MCP called %d times, want 0", n)
	}
}

func TestALineMCPRefusesBeforeTheChoiceGetsMCPsAnswerAndPicksNothing(t *testing.T) {
	cases := []struct {
		name string
		line string
		want map[string]any
	}{
		{"not JSON", `{"jsonrpc":`, failure(nil, -32700, "parse error")},
		{"a JSON value that is not an object", `5`, failure(nil, -32700, "parse error")},
		{"a batch", `[` + hello + `]`, failure(nil, -32600, "batch requests are not supported")},
		{"an id that is a boolean", `{"jsonrpc":"2.0","id":true,"method":"landline/hello"}`, failure(nil, -32600, "id must be a string or a number")},
		{"an id that is null", `{"jsonrpc":"2.0","id":null,"method":"landline/hello"}`, failure(nil, -32600, "id must be a string or a number")},
		{"an id that is an object", `{"jsonrpc":"2.0","id":{"a":1},"method":"initialize"}`, failure(nil, -32600, "id must be a string or a number")},
		{"a JSON string", `"initialize"`, failure(nil, -32700, "parse error")},
		{"a method that is a number", `{"jsonrpc":"2.0","id":1,"method":5}`, failure(nil, -32700, "parse error")},
		{"a notification whose method is a number", `{"jsonrpc":"2.0","method":5}`, failure(nil, -32700, "parse error")},
		{"a method that is an object", `{"jsonrpc":"2.0","id":"x","method":{"name":"landline/hello"}}`, failure(nil, -32700, "parse error")},
		{"a batch after white space", `  [1]`, failure(nil, -32600, "batch requests are not supported")},
		{"a bad id and a method that is a number", `{"jsonrpc":"2.0","id":true,"method":5}`, failure(nil, -32700, "parse error")},
		{"a null id and a method that is an object", `{"jsonrpc":"2.0","id":null,"method":{"a":1}}`, failure(nil, -32700, "parse error")},
		{"a request with another JSON value after it", `{"jsonrpc":"2.0","id":1,"method":"initialize"} {"x":1}`, failure(nil, -32700, "parse error")},
		{"a ping with text after it", `{"jsonrpc":"2.0","id":1,"method":"ping"} x`, failure(nil, -32700, "parse error")},
		{"a bridge request with text after it", `{"jsonrpc":"2.0","id":1,"method":"landline/hello"}}`, failure(nil, -32700, "parse error")},
		{"a bad id and no method", `{"jsonrpc":"2.0","id":true}`, failure(nil, -32600, "id must be a string or a number")},
		{"a ping whose id is a boolean", `{"jsonrpc":"2.0","id":false,"method":"ping"}`, failure(nil, -32600, "id must be a string or a number")},
		{"a ping whose id is null", `{"jsonrpc":"2.0","id":null,"method":"ping"}`, failure(nil, -32600, "id must be a string or a number")},
		{"a ping whose id is an object", `{"jsonrpc":"2.0","id":{"n":7},"method":"ping"}`, failure(nil, -32600, "id must be a string or a number")},
		{"a ping whose id is an array", `{"jsonrpc":"2.0","id":[7],"method":"ping"}`, failure(nil, -32600, "id must be a string or a number")},
		{"an id too large for a number", `{"jsonrpc":"2.0","id":1e999,"method":"ping"}`, failure(nil, -32600, "id must be a string or a number")},
		{"no method", `{"jsonrpc":"2.0","id":4}`, failure(float64(4), -32600, "method is required")},
		{"a null method", `{"jsonrpc":"2.0","id":4,"method":null}`, failure(float64(4), -32600, "method is required")},
		{"an empty method", `{"jsonrpc":"2.0","id":"m","method":""}`, failure("m", -32600, "method is required")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := serve(t, lines(c.line, initialize), &frontEnd{}, &frontEnd{})

			if answered := answers(t, got.out); !reflect.DeepEqual(answered, []map[string]any{c.want}) {
				t.Fatalf("answers = %v, want %v", answered, c.want)
			}
			if n, read := got.mcp.calls(); n != 1 || read != lines(initialize) {
				t.Fatalf("MCP called %d times and read %q, want once and only the initialize", n, read)
			}
			if n, _ := got.bridge.calls(); n != 0 {
				t.Fatalf("bridge called %d times, want 0", n)
			}
		})
	}
}

func TestNotificationsBeforeTheChoicePickNothingAndReachMCPFirstInOrderButNotTheBridge(t *testing.T) {
	initialized := `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	landlineNote := `{"jsonrpc":"2.0","method":"landline/report","params":{"id":"d-1"}}`
	pingNote := `{"jsonrpc":"2.0","method":"ping"}`

	t.Run("MCP", func(t *testing.T) {
		got := serve(t, lines(landlineNote, "  null\t", " "+initialized+" ", pingNote, toolsList), &frontEnd{}, &frontEnd{})

		if n, _ := got.bridge.calls(); n != 0 {
			t.Fatalf("a landline/ notification picked the bridge")
		}
		want := lines(landlineNote, "null", initialized, pingNote, toolsList)
		if n, read := got.mcp.calls(); n != 1 || read != want {
			t.Fatalf("MCP called %d times and read %q, want once and %q", n, read, want)
		}
		if got.out != "" {
			t.Fatalf("the selector answered a notification: %q", got.out)
		}
	})
	t.Run("bridge", func(t *testing.T) {
		got := serve(t, lines(initialized, "null", landlineNote, hello, agents), &frontEnd{}, &frontEnd{})

		if n, _ := got.mcp.calls(); n != 0 {
			t.Fatalf("an MCP notification picked MCP")
		}
		if n, read := got.bridge.calls(); n != 1 || read != lines(hello, agents) {
			t.Fatalf("bridge called %d times and read %q, want its input to start with the hello", n, read)
		}
		if got.out != "" {
			t.Fatalf("the selector answered a notification: %q", got.out)
		}
	})
}

func TestEmptyLinesBeforeTheChoiceAreSkippedAndTheChoosingLineIsPassedTrimmed(t *testing.T) {
	got := serve(t, "\n   \n\t\n  "+initialize+"  \r\n"+toolsList+"\n", &frontEnd{}, &frontEnd{})

	if got.out != "" {
		t.Fatalf("the selector answered an empty line: %q", got.out)
	}
	if n, read := got.mcp.calls(); n != 1 || read != lines(initialize, toolsList) {
		t.Fatalf("MCP called %d times and read %q, want once and %q", n, read, lines(initialize, toolsList))
	}
}

func TestTrimmingRemovesUnicodeWhiteSpaceAsMCPDoesToday(t *testing.T) {
	got := serve(t, "\u0085\n\u00a0\u2003"+initialize+"\u00a0\u3000\n", &frontEnd{}, &frontEnd{})

	if got.out != "" {
		t.Fatalf("the selector answered a white-space line: %q", got.out)
	}
	if n, read := got.mcp.calls(); n != 1 || read != lines(initialize) {
		t.Fatalf("MCP called %d times and read %q, want once and %q", n, read, lines(initialize))
	}
}

func TestEverythingAfterTheChoosingLineReachesTheFrontEndByteForByte(t *testing.T) {
	rest := "  " + agents + "  \n\n[1,2]\nnot json\n" + `{"jsonrpc":"2.0","id":9,"method":"ping"}`
	got := serve(t, hello+"\n"+rest, &frontEnd{}, &frontEnd{})

	if n, read := got.bridge.calls(); n != 1 || read != hello+"\n"+rest {
		t.Fatalf("bridge called %d times and read %q, want once and %q", n, read, hello+"\n"+rest)
	}
	if got.out != "" {
		t.Fatalf("the selector answered after the choice: %q", got.out)
	}
}

func TestAChoosingLineWithNoNewlineAtTheEndStillPicksAndReachesTheFrontEndWithOne(t *testing.T) {
	got := serve(t, initialize, &frontEnd{}, &frontEnd{})

	if n, read := got.mcp.calls(); n != 1 || read != lines(initialize) {
		t.Fatalf("MCP called %d times and read %q, want once and %q", n, read, lines(initialize))
	}
}

func TestInputThatEndsBeforeAChoiceCallsNeitherFrontEndAndReturnsNil(t *testing.T) {
	initialized := `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	for name, input := range map[string]string{
		"empty":                     "",
		"a ping":                    lines(pingSeven),
		"a notification":            lines(initialized),
		"a refused line":            lines(`not json`),
		"a ping with no newline":    pingSeven,
		"only blank lines":          "\n\n  \n",
		"a notification no newline": initialized,
	} {
		t.Run(name, func(t *testing.T) {
			got := serve(t, input, &frontEnd{}, &frontEnd{})

			if got.err != nil {
				t.Fatalf("Serve = %v, want nil", got.err)
			}
			if n, _ := got.mcp.calls(); n != 0 {
				t.Fatalf("MCP called")
			}
			if n, _ := got.bridge.calls(); n != 0 {
				t.Fatalf("bridge called")
			}
		})
	}
}

func TestAPingWithNoNewlineAtTheEndIsStillAnswered(t *testing.T) {
	got := serve(t, pingSeven, &frontEnd{}, &frontEnd{})

	if answered := answers(t, got.out); !reflect.DeepEqual(answered, []map[string]any{success(float64(7))}) {
		t.Fatalf("answers = %v", answered)
	}
}

func TestTheChosenFrontEndsErrorIsWhatServeReturns(t *testing.T) {
	refused := errors.New("the front end stopped")
	for name, input := range map[string]string{"MCP": lines(initialize), "bridge": lines(hello)} {
		t.Run(name, func(t *testing.T) {
			mcp, bridge := &frontEnd{}, &frontEnd{}
			if name == "MCP" {
				mcp.err = refused
			} else {
				bridge.err = refused
			}
			got := serve(t, input, mcp, bridge)

			if !errors.Is(got.err, refused) {
				t.Fatalf("Serve = %v, want %v", got.err, refused)
			}
		})
	}
}

type failingReader struct {
	data []byte
	err  error
}

func (r *failingReader) Read(p []byte) (int, error) {
	if len(r.data) > 0 {
		n := copy(p, r.data)
		r.data = r.data[n:]
		return n, nil
	}
	return 0, r.err
}

func TestAReadErrorBeforeTheChoiceIsReturnedAndCallsNeitherFrontEnd(t *testing.T) {
	broken := errors.New("standard input broke")
	mcp, bridge := &frontEnd{}, &frontEnd{}
	var out bytes.Buffer
	selector := newImpl(Options{MCP: mcp.serve, Bridge: bridge.serve})

	err := selector.Serve(&failingReader{data: []byte(lines(pingSeven)), err: broken}, &out)

	if !errors.Is(err, broken) {
		t.Fatalf("Serve = %v, want %v", err, broken)
	}
	if n, _ := mcp.calls(); n != 0 {
		t.Fatalf("MCP called")
	}
	if n, _ := bridge.calls(); n != 0 {
		t.Fatalf("bridge called")
	}
	if answered := answers(t, out.String()); !reflect.DeepEqual(answered, []map[string]any{success(float64(7))}) {
		t.Fatalf("answers = %v, want the ping answered before the error", answered)
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestAWriteErrorOnAnAnswerIsReturnedAndCallsNeitherFrontEnd(t *testing.T) {
	closed := errors.New("standard output closed")
	mcp, bridge := &frontEnd{}, &frontEnd{}
	selector := newImpl(Options{MCP: mcp.serve, Bridge: bridge.serve})

	for _, first := range []string{pingSeven, `not json`, `[1]`, `{"jsonrpc":"2.0","id":true}`, `{"jsonrpc":"2.0","id":4}`} {
		err := selector.Serve(strings.NewReader(lines(first, initialize)), failingWriter{closed})

		if !errors.Is(err, closed) {
			t.Fatalf("Serve after %q = %v, want %v", first, err, closed)
		}
	}
	if n, _ := mcp.calls(); n != 0 {
		t.Fatalf("MCP called after the write failed")
	}
	if n, _ := bridge.calls(); n != 0 {
		t.Fatalf("bridge called after the write failed")
	}
}

type recordingFrontEnd struct {
	read    string
	readErr error
}

func (f *recordingFrontEnd) serve(in io.Reader, out io.Writer) error {
	read, err := io.ReadAll(in)
	f.read, f.readErr = string(read), err
	return err
}

func TestALastLineThatArrivesWithAReadErrorIsHandledAndTheErrorFollowsIt(t *testing.T) {
	broken := errors.New("standard input broke")

	t.Run("it picks a front end", func(t *testing.T) {
		mcp := &recordingFrontEnd{}
		selector := newImpl(Options{MCP: mcp.serve, Bridge: (&frontEnd{}).serve})

		err := selector.Serve(&failingReader{data: []byte(initialize), err: broken}, io.Discard)

		if mcp.read != lines(initialize) {
			t.Fatalf("MCP read %q, want %q", mcp.read, lines(initialize))
		}
		if !errors.Is(mcp.readErr, broken) {
			t.Fatalf("MCP's reader ended with %v, want %v", mcp.readErr, broken)
		}
		if !errors.Is(err, broken) {
			t.Fatalf("Serve = %v, want %v", err, broken)
		}
	})
	t.Run("it is answered", func(t *testing.T) {
		var out bytes.Buffer
		mcp, bridge := &frontEnd{}, &frontEnd{}
		selector := newImpl(Options{MCP: mcp.serve, Bridge: bridge.serve})

		err := selector.Serve(&failingReader{data: []byte(pingSeven), err: broken}, &out)

		if !errors.Is(err, broken) {
			t.Fatalf("Serve = %v, want %v", err, broken)
		}
		if answered := answers(t, out.String()); !reflect.DeepEqual(answered, []map[string]any{success(float64(7))}) {
			t.Fatalf("answers = %v, want the ping answered", answered)
		}
		if n, _ := mcp.calls(); n != 0 {
			t.Fatalf("MCP called")
		}
	})
}

func TestTheFrontEndWritesToTheSameOutputAfterTheSelectorsAnswers(t *testing.T) {
	mcp := &frontEnd{write: `{"from":"mcp"}` + "\n"}
	got := serve(t, lines(pingSeven, initialize), mcp, &frontEnd{})

	want := `{"from":"mcp"}`
	written := strings.Split(strings.TrimSuffix(got.out, "\n"), "\n")
	if len(written) != 2 || written[1] != want {
		t.Fatalf("output = %q, want the ping answer then %q", got.out, want)
	}
	if answered := answers(t, written[0]+"\n"); !reflect.DeepEqual(answered, []map[string]any{success(float64(7))}) {
		t.Fatalf("first line = %q, want the ping answer", written[0])
	}
}

func TestTheFrontEndStartsAsSoonAsTheChoosingLineArrivesWithoutWaitingForMoreInput(t *testing.T) {
	reader, writer := io.Pipe()
	started := make(chan string, 1)
	release := make(chan struct{})
	bridge := func(in io.Reader, out io.Writer) error {
		first, _ := bufio.NewReader(in).ReadString('\n')
		started <- first
		<-release
		return nil
	}
	selector := newImpl(Options{MCP: (&frontEnd{}).serve, Bridge: bridge})
	done := make(chan error, 1)
	go func() { done <- selector.Serve(reader, io.Discard) }()

	go func() { _, _ = io.WriteString(writer, lines(pingSeven, hello)) }()

	select {
	case first := <-started:
		if first != hello+"\n" {
			t.Fatalf("the bridge read %q first, want the hello", first)
		}
	case <-time.After(waitFor):
		t.Fatalf("the bridge did not start while the input stayed open")
	}
	close(release)
	_ = writer.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve = %v", err)
		}
	case <-time.After(waitFor):
		t.Fatalf("Serve did not return after the front end did")
	}
}

func TestAPingBeforeTheChoiceIsAnsweredWhileTheInputStaysOpen(t *testing.T) {
	reader, writer := io.Pipe()
	out := &syncBuffer{}
	selector := newImpl(Options{MCP: (&frontEnd{}).serve, Bridge: (&frontEnd{}).serve})
	done := make(chan error, 1)
	go func() { done <- selector.Serve(reader, out) }()

	go func() { _, _ = io.WriteString(writer, lines(pingSeven)) }()

	deadline := time.Now().Add(waitFor)
	for out.String() == "" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if answered := answers(t, out.String()); !reflect.DeepEqual(answered, []map[string]any{success(float64(7))}) {
		t.Fatalf("answers = %v, want the ping answered before the input closed", answered)
	}
	_ = writer.Close()
	<-done
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestEachAnswerIsOneLineWithJSONRPCTwo(t *testing.T) {
	got := serve(t, lines(pingSeven, `not json`, `{"jsonrpc":"2.0","id":4}`), &frontEnd{}, &frontEnd{})

	written := strings.Split(strings.TrimSuffix(got.out, "\n"), "\n")
	if len(written) != 3 || !strings.HasSuffix(got.out, "\n") {
		t.Fatalf("output = %q, want three lines each ending in a newline", got.out)
	}
	for _, line := range written {
		var value map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &value); err != nil {
			t.Fatalf("line %q is not JSON", line)
		}
		if string(value["jsonrpc"]) != `"2.0"` {
			t.Fatalf("line %q lacks jsonrpc 2.0", line)
		}
		if _, ok := value["id"]; !ok {
			t.Fatalf("line %q has no id", line)
		}
	}
}

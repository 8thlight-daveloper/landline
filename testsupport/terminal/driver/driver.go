package driver

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Terminal struct {
	master *os.File
	slave  *os.File
	mu     sync.Mutex
	output bytes.Buffer
	read   chan struct{}
}

func Open(rows, columns uint16) (*Terminal, error) {
	master, slave, err := openPair()
	if err != nil {
		return nil, err
	}
	if err := resize(master, rows, columns); err != nil {
		master.Close()
		slave.Close()
		return nil, err
	}
	terminal := &Terminal{master: master, slave: slave, read: make(chan struct{})}
	go terminal.collect()
	return terminal, nil
}

func (t *Terminal) collect() {
	defer close(t.read)
	chunk := make([]byte, 4096)
	for {
		count, err := t.master.Read(chunk)
		if count > 0 {
			t.mu.Lock()
			t.output.Write(chunk[:count])
			t.mu.Unlock()
			t.answerQueries(chunk[:count])
		}
		if err != nil {
			return
		}
	}
}

var queryAnswers = []struct{ ask, reply string }{
	{"\x1b]11;?", "\x1b]11;rgb:0000/0000/0000\x1b\\"},
	{"\x1b]10;?", "\x1b]10;rgb:ffff/ffff/ffff\x1b\\"},
	{"\x1b[6n", "\x1b[1;1R"},
	{"\x1b[c", "\x1b[?1;2c"},
	{"\x1b[0c", "\x1b[?1;2c"},
}

func (t *Terminal) answerQueries(chunk []byte) {
	for _, query := range queryAnswers {
		for range bytes.Count(chunk, []byte(query.ask)) {
			t.master.WriteString(query.reply)
		}
	}
}

func (t *Terminal) Start(command *exec.Cmd) error {
	command.Stdin, command.Stdout, command.Stderr = t.slave, t.slave, t.slave
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	err := command.Start()
	t.slave.Close()
	return err
}

func (t *Terminal) Slave() *os.File { return t.slave }

func (t *Terminal) CloseSlave() { t.slave.Close() }

func (t *Terminal) Type(keys string) error {
	_, err := t.master.WriteString(keys)
	return err
}

func (t *Terminal) Raw() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.output.String()
}

var escapeSequence = regexp.MustCompile("\x1b\\[[0-9;?<=>]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(\x07|\x1b\\\\)|\x1b[()][A-Za-z0-9]|\x1b[=>]")

func StripEscapes(text string) string { return escapeSequence.ReplaceAllString(text, "") }

func (t *Terminal) Text() string { return StripEscapes(t.Raw()) }

func (t *Terminal) WaitForText(want string, within time.Duration) error {
	deadline := time.Now().Add(within)
	for {
		if strings.Contains(t.Text(), want) {
			return nil
		}
		if !time.Now().Before(deadline) {
			return errors.New("the terminal never showed " + want)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func (t *Terminal) WaitForMatch(pattern *regexp.Regexp, within time.Duration) error {
	deadline := time.Now().Add(within)
	for {
		if pattern.MatchString(t.Text()) {
			return nil
		}
		if !time.Now().Before(deadline) {
			return errors.New("the terminal never matched " + pattern.String())
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func (t *Terminal) Close() {
	t.slave.Close()
	t.master.Close()
	select {
	case <-t.read:
	case <-time.After(time.Second):
	}
}

package driver

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestAChildStartedThroughTheTerminalSeesATerminalOfTheAskedSizeAndReadsTypedKeys(t *testing.T) {
	terminal, err := Open(31, 97)
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	command := exec.Command("sh", "-c", "test -t 0 && test -t 1 && stty size && read line && echo got:$line")
	if err := terminal.Start(command); err != nil {
		t.Fatal(err)
	}
	if err := terminal.WaitForText("31 97", 5*time.Second); err != nil {
		t.Fatal(err, terminal.Raw())
	}
	if err := terminal.Type("hello\n"); err != nil {
		t.Fatal(err)
	}
	if err := terminal.WaitForText("got:hello", 5*time.Second); err != nil {
		t.Fatal(err, terminal.Raw())
	}
	if err := command.Wait(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(terminal.Text(), "\x1b") {
		t.Errorf("escape sequences stayed in the text: %q", terminal.Text())
	}
}

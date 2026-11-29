package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/8thlight-daveloper/landline/internal/model"
)

const CallLimit = 15 * time.Second

const notFoundName = "SessionNotFoundError"

var ErrSessionNotFound = errors.New("opencode session not found")

var sessionPattern = regexp.MustCompile(`^ses_[A-Za-z0-9]+$`)

type Run func(name string, args ...string) ([]byte, error)

type Waker struct{ run Run }

type notFound struct{ text string }

func (e notFound) Error() string { return e.text }

func (e notFound) Is(target error) bool { return target == ErrSessionNotFound }

type promptBody struct {
	Text     string `json:"text"`
	Delivery string `json:"delivery"`
}

func New() Waker { return NewWithin(CallLimit) }

func NewWithin(limit time.Duration) Waker {
	return Waker{run: func(name string, args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		command := exec.CommandContext(ctx, name, args...)
		command.WaitDelay = 2 * time.Second
		return command.CombinedOutput()
	}}
}

func NewWith(run Run) Waker { return Waker{run: run} }

func (w Waker) Wake(session, text string) error {
	if !sessionPattern.MatchString(session) {
		return fmt.Errorf("not an opencode session id: %q", session)
	}
	if !strings.HasPrefix(text, "[landline] "+model.Marker+"\n") {
		return fmt.Errorf("refusing to wake with text that lacks the landline marker")
	}
	body, err := json.Marshal(promptBody{Text: text, Delivery: "queue"})
	if err != nil {
		return err
	}
	out, err := w.run("opencode", "api", "POST", "/api/session/"+session+"/prompt", "-d", string(body))
	if err == nil {
		return nil
	}
	return failure(out, err)
}

func failure(out []byte, runErr error) error {
	trimmed := strings.TrimSpace(string(out))
	if strings.Contains(trimmed, notFoundName) {
		return notFound{text: trimmed}
	}
	if trimmed == "" {
		return errors.New(runErr.Error())
	}
	return errors.New(trimmed)
}

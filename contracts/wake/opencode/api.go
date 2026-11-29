package opencode

type Run func(name string, args ...string) ([]byte, error)

type Waker interface {
	Wake(session, text string) error
}

package selector

import "io"

type FrontEnd func(in io.Reader, out io.Writer) error

type Options struct {
	MCP    FrontEnd
	Bridge FrontEnd
}

type Selector interface {
	Serve(in io.Reader, out io.Writer) error
}

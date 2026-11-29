package selector

import impl "github.com/8thlight-daveloper/landline/internal/protocol/selector"

func newImpl(options Options) Selector {
	return impl.New(impl.Options{
		MCP:    impl.FrontEnd(options.MCP),
		Bridge: impl.FrontEnd(options.Bridge),
	})
}

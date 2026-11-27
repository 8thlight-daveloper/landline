//go:build contract_bridge_server

package server

import impl "github.com/8thlight-daveloper/landline/internal/bridge/server"

func newImpl(options Options) Bridge {
	return impl.New(options.Session, options.Clock, options.Limit, options.Ignored, options.IdentityFlagSet)
}

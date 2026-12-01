package runner

import impl "github.com/8thlight-daveloper/landline/internal/delivery/runner"

func newImpl(options Options) Runner {
	return impl.New(impl.Options{
		Server:      options.Server,
		Handle:      impl.Handler(options.Handle),
		Gone:        options.Gone,
		Backoff:     options.Backoff,
		Sleep:       options.Sleep,
		Now:         options.Now,
		Notify:      options.Notify,
		StreamEnded: options.StreamEnded,
	})
}

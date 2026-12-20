package proxy

import (
	"net/http"
	"net/url"
)

// markSameOrigin sets Sec-Fetch-Site on a request whose Origin is the host it
// was sent to. Immich 4 refuses cross-origin requests that use the session
// cookie. Browsers leave Sec-Fetch-Site out over plain HTTP, and Immich then
// compares Origin with Host, which the proxy replaces with Immich's own.
func markSameOrigin(r *http.Request) {
	if r.Header.Get("Sec-Fetch-Site") != "" {
		return
	}
	origin, err := url.Parse(r.Header.Get("Origin"))
	if err == nil && origin.Host != "" && origin.Host == r.Host {
		r.Header.Set("Sec-Fetch-Site", "same-origin")
	}
}

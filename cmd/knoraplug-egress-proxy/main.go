// Command knoraplug-egress-proxy is the trusted network-policy endpoint for
// KnoraPlug containers. It is intentionally small: each instance gets its own
// proxy and Docker internal network, and every connection is resolved and
// checked again before dialing.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

type resolver interface {
	LookupIPAddr(context.Context, string) ([]net.IPAddr, error)
}

type proxy struct {
	allow    map[string]struct{}
	resolver resolver
	dialer   *net.Dialer
}

func newProxy(rawAllowlist string) (*proxy, error) {
	allow := make(map[string]struct{})
	for _, raw := range strings.Split(rawAllowlist, ",") {
		host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
		if !validDNSName(host) {
			return nil, fmt.Errorf("invalid allowlist hostname %q", raw)
		}
		allow[host] = struct{}{}
	}
	if len(allow) == 0 {
		return nil, errors.New("egress allowlist is empty")
	}
	return &proxy{
		allow: allow, resolver: net.DefaultResolver,
		dialer: &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 15 * time.Second},
	}, nil
}

func validDNSName(host string) bool {
	if host == "" || len(host) > 253 || net.ParseIP(host) != nil || strings.ContainsAny(host, "/*:@[]") {
		return false
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, char := range label {
			if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' {
				return false
			}
		}
	}
	return true
}

func (p *proxy) resolvePublic(ctx context.Context, host string) (net.IP, error) {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if _, ok := p.allow[host]; !ok {
		return nil, errors.New("destination is not allowlisted")
	}
	addresses, err := p.resolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolve destination: %w", err)
	}
	if len(addresses) == 0 {
		return nil, errors.New("destination has no addresses")
	}
	var selected net.IP
	for _, address := range addresses {
		ip := address.IP
		if !safePublicIP(ip) {
			// Reject the entire answer rather than selecting only its public
			// members; mixed public/private answers are a rebinding signal.
			return nil, errors.New("destination resolved to a non-public address")
		}
		if selected == nil {
			selected = append(net.IP(nil), ip...)
		}
	}
	return selected, nil
}

var deniedNetworks = mustCIDRs(
	"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24",
	"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
	"2001:db8::/32", "2001:10::/28", "64:ff9b:1::/48",
)

func mustCIDRs(values ...string) []*net.IPNet {
	result := make([]*net.IPNet, 0, len(values))
	for _, value := range values {
		_, network, err := net.ParseCIDR(value)
		if err != nil {
			panic(err)
		}
		result = append(result, network)
	}
	return result
}

func safePublicIP(ip net.IP) bool {
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() ||
		ip.IsLinkLocalMulticast() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	for _, network := range deniedNetworks {
		if network.Contains(ip) {
			return false
		}
	}
	return true
}

func (p *proxy) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if req.Method == http.MethodConnect {
		p.connect(w, req)
		return
	}
	p.forwardHTTP(w, req)
}

func (p *proxy) connect(w http.ResponseWriter, req *http.Request) {
	host, port, err := net.SplitHostPort(req.Host)
	if err != nil || port != "443" {
		log.Printf("egress denied method=CONNECT destination=%q reason=invalid_host_or_port", req.Host)
		http.Error(w, "CONNECT requires an allowlisted host on port 443", http.StatusForbidden)
		return
	}
	ip, err := p.resolvePublic(req.Context(), host)
	if err != nil {
		log.Printf("egress denied method=CONNECT host=%q reason=%q", host, err.Error())
		http.Error(w, "destination denied", http.StatusForbidden)
		return
	}
	upstream, err := p.dialer.DialContext(req.Context(), "tcp", net.JoinHostPort(ip.String(), port))
	if err != nil {
		log.Printf("egress failed method=CONNECT host=%q reason=upstream_unavailable", host)
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}
	log.Printf("egress allowed method=CONNECT host=%q port=443", host)
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		_ = upstream.Close()
		http.Error(w, "tunnel unsupported", http.StatusInternalServerError)
		return
	}
	client, buffered, err := hijacker.Hijack()
	if err != nil {
		_ = upstream.Close()
		return
	}
	if _, err := buffered.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		_ = client.Close()
		_ = upstream.Close()
		return
	}
	if err := buffered.Flush(); err != nil {
		_ = client.Close()
		_ = upstream.Close()
		return
	}
	pipeBoth(client, upstream)
}

func pipeBoth(left, right net.Conn) {
	var once sync.Once
	closeBoth := func() {
		_ = left.Close()
		_ = right.Close()
	}
	copySide := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		once.Do(closeBoth)
	}
	go copySide(left, right)
	go copySide(right, left)
}

func (p *proxy) forwardHTTP(w http.ResponseWriter, req *http.Request) {
	if req.URL == nil || req.URL.Scheme != "http" {
		log.Printf("egress denied method=%q destination=%q reason=unsupported_scheme", req.Method, req.Host)
		http.Error(w, "only HTTP proxy requests are supported", http.StatusBadRequest)
		return
	}
	host := req.URL.Hostname()
	port := req.URL.Port()
	if port == "" {
		port = "80"
	}
	if port != "80" {
		log.Printf("egress denied method=%q host=%q reason=invalid_port", req.Method, host)
		http.Error(w, "destination port denied", http.StatusForbidden)
		return
	}
	ip, err := p.resolvePublic(req.Context(), host)
	if err != nil {
		log.Printf("egress denied method=%q host=%q reason=%q", req.Method, host, err.Error())
		http.Error(w, "destination denied", http.StatusForbidden)
		return
	}
	log.Printf("egress allowed method=%q host=%q port=80", req.Method, host)
	forward := req.Clone(req.Context())
	forward.RequestURI = ""
	forward.Header = req.Header.Clone()
	removeHopHeaders(forward.Header)
	forward.Header.Del("Proxy-Authorization")
	transport := &http.Transport{
		Proxy: nil, DisableKeepAlives: true,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return p.dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		},
	}
	response, err := transport.RoundTrip(forward)
	if err != nil {
		log.Printf("egress failed method=%q host=%q reason=upstream_unavailable", req.Method, host)
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}
	defer response.Body.Close()
	removeHopHeaders(response.Header)
	for key, values := range response.Header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(response.StatusCode)
	_, _ = io.Copy(w, response.Body)
}

func removeHopHeaders(header http.Header) {
	for _, key := range []string{
		"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate",
		"Proxy-Authorization", "TE", "Trailer", "Transfer-Encoding", "Upgrade",
	} {
		header.Del(key)
	}
}

func main() {
	listen := strings.TrimSpace(os.Getenv("WEKNORA_EGRESS_LISTEN"))
	if listen == "" {
		listen = ":3128"
	}
	handler, err := newProxy(os.Getenv("WEKNORA_EGRESS_ALLOWLIST"))
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{
		Addr: listen, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 0, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 32 << 10,
	}
	log.Printf("KnoraPlug egress policy proxy listening on %s", listen)
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

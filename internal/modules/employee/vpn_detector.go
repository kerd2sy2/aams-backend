package employee

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type vpnCheckEntry struct {
	IsVPN     bool
	Country   string
	CheckedAt time.Time
}

type ipVPNDetector struct {
	mu      sync.RWMutex
	cache   map[string]vpnCheckEntry
	client  *http.Client
	inFlight map[string]bool
}

var defaultVPNDetector = &ipVPNDetector{
	cache:    make(map[string]vpnCheckEntry),
	inFlight: make(map[string]bool),
	client:   &http.Client{Timeout: 3 * time.Second},
}

const vpnCacheTTL = 12 * time.Hour

func isPrivateOrLoopbackIP(raw string) bool {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil {
		return true
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
}

// CheckIPCached returns (isVPN, cacheHit). If cache miss, triggers an async lookup
// and invokes onResolved(isVPN) once complete so the request path stays < 1ms.
func (d *ipVPNDetector) CheckIPCached(ip string, onResolved func(isVPN bool)) (bool, bool) {
	ip = strings.TrimSpace(ip)
	if ip == "" || isPrivateOrLoopbackIP(ip) {
		return false, true
	}

	now := time.Now()
	d.mu.RLock()
	entry, ok := d.cache[ip]
	d.mu.RUnlock()
	if ok && now.Sub(entry.CheckedAt) < vpnCacheTTL {
		return entry.IsVPN, true
	}

	d.mu.Lock()
	if d.inFlight[ip] {
		d.mu.Unlock()
		return false, false
	}
	d.inFlight[ip] = true
	d.mu.Unlock()

	go func() {
		defer func() {
			d.mu.Lock()
			delete(d.inFlight, ip)
			d.mu.Unlock()
		}()

		isVPN, country, valid := d.lookupIP(ip)
		if !valid {
			return
		}
		d.mu.Lock()
		d.cache[ip] = vpnCheckEntry{
			IsVPN:     isVPN,
			Country:   country,
			CheckedAt: time.Now(),
		}
		d.mu.Unlock()

		if onResolved != nil {
			onResolved(isVPN)
		}
	}()

	return false, false
}

func (d *ipVPNDetector) lookupIP(ip string) (bool, string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// ip-api.com returns countryCode, proxy (VPN/Tor/Proxy), and hosting (datacenter/VPS)
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		"http://ip-api.com/json/"+ip+"?fields=status,countryCode,proxy,hosting",
		nil,
	)
	if err != nil {
		return false, "", false
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return false, "", false
	}
	defer resp.Body.Close()

	var body struct {
		Status      string `json:"status"`
		CountryCode string `json:"countryCode"`
		Proxy       bool   `json:"proxy"`
		Hosting     bool   `json:"hosting"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || body.Status != "success" {
		return false, "", false
	}

	cc := strings.ToUpper(strings.TrimSpace(body.CountryCode))
	// Flag as VPN if: known proxy/VPN, datacenter/hosting IP, or routed outside Saudi Arabia
	isVPN := body.Proxy || body.Hosting || (cc != "" && cc != "SA")
	return isVPN, cc, true
}

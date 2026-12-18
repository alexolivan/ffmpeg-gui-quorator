// Package netutil detects active LAN IP addresses to help suggest Join Token endpoints.
package netutil

import (
	"fmt"
	"net"
	"sort"
)

// DetectLocalIPs returns active non-loopback IPv4 addresses sorted with private RFC1918 LAN IPs first.
func DetectLocalIPs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return []string{"127.0.0.1"}
	}

	seen := make(map[string]struct{})
	var ips []net.IP
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil {
				continue
			}
			ip4 := ip.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			key := ip4.String()
			if _, ok := seen[key]; !ok {
				seen[key] = struct{}{}
				ips = append(ips, ip4)
			}
		}
	}

	if len(ips) == 0 {
		return []string{"127.0.0.1"}
	}

	sort.SliceStable(ips, func(i, j int) bool {
		pi := isPrivateIPv4(ips[i])
		pj := isPrivateIPv4(ips[j])
		if pi != pj {
			return pi
		}
		return ips[i].String() < ips[j].String()
	})

	out := make([]string, len(ips))
	for i, ip := range ips {
		out[i] = ip.String()
	}
	return out
}

// SuggestedEndpoints builds candidate URLs from detected local IPs and the configured scheme/port.
func SuggestedEndpoints(scheme string, port int) []string {
	ips := DetectLocalIPs()
	out := make([]string, len(ips))
	for i, ip := range ips {
		out[i] = fmt.Sprintf("%s://%s:%d", scheme, ip, port)
	}
	return out
}

func isPrivateIPv4(ip net.IP) bool {
	if ip[0] == 10 {
		return true
	}
	if ip[0] == 172 && ip[1] >= 16 && ip[1] <= 31 {
		return true
	}
	if ip[0] == 192 && ip[1] == 168 {
		return true
	}
	return false
}

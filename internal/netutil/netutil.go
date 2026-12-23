// Package netutil detects active LAN IP addresses and subnet broadcasts for discovery and Join Token endpoints.
package netutil

import (
	"fmt"
	"net"
	"os"
	"regexp"
	"sort"
	"strings"
)

var ignoredIfacePrefixes = []string{
	"lo",
	"docker",
	"veth",
	"virbr",
	"lxc",
	"lxd",
	"podman",
	"cni",
	"flannel",
	"kube",
	"calico",
	"tun",
	"tap",
	"wg",
	"tailscale",
	"zt",
	"vmnet",
	"vboxnet",
	"dummy",
	"ifb",
}

var dockerBridgeRe = regexp.MustCompile(`(?i)^br-[0-9a-f]{6,}$`)

func isVirtualOrIgnoredIface(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return true
	}
	for _, p := range ignoredIfacePrefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return dockerBridgeRe.MatchString(lower)
}

func collectIPv4Nets(skipVirtual bool) ([]*net.IPNet, []net.IP) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, nil
	}
	seen := make(map[string]struct{})
	var nets []*net.IPNet
	var ips []net.IP
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if skipVirtual && isVirtualOrIgnoredIface(iface.Name) {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok || ipNet == nil || ipNet.IP == nil {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || ip4.IsMulticast() {
				continue
			}
			key := ip4.String()
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			nets = append(nets, &net.IPNet{IP: ip4, Mask: ipNet.Mask})
			ips = append(ips, ip4)
		}
	}
	return nets, ips
}

// DetectLocalIPs returns active non-loopback IPv4 addresses sorted with private RFC1918 LAN IPs first.
// Virtual/container interfaces are ignored unless no physical interface has an IPv4 address.
func DetectLocalIPs() []string {
	_, ips := collectIPv4Nets(true)
	if len(ips) == 0 {
		_, ips = collectIPv4Nets(false)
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

// DetectBroadcastAddrs returns directed subnet broadcast addresses for active LAN interfaces plus 255.255.255.255.
func DetectBroadcastAddrs() []string {
	nets, _ := collectIPv4Nets(true)
	if len(nets) == 0 {
		nets, _ = collectIPv4Nets(false)
	}

	seen := make(map[string]struct{})
	var out []string
	for _, n := range nets {
		mask := n.Mask
		if len(mask) == 16 {
			mask = mask[12:16]
		}
		if len(mask) != 4 {
			continue
		}
		ones, bits := n.Mask.Size()
		if bits == 32 && ones == 32 {
			continue
		}
		bcast := make(net.IP, 4)
		for i := 0; i < 4; i++ {
			bcast[i] = n.IP[i] | ^mask[i]
		}
		s := bcast.String()
		if _, exists := seen[s]; !exists {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	if _, exists := seen["255.255.255.255"]; !exists {
		out = append(out, "255.255.255.255")
	}
	return out
}

// LocalMDNSName returns "<hostname>.local" when the host has a usable short hostname, otherwise "".
func LocalMDNSName() string {
	host, err := os.Hostname()
	if err != nil {
		return ""
	}
	host = strings.TrimSpace(strings.TrimSuffix(host, "."))
	if host == "" || strings.EqualFold(host, "localhost") {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(host), ".local") {
		return host
	}
	return host + ".local"
}

// SuggestedEndpoints builds candidate URLs from detected local IPs plus mDNS <hostname>.local.
func SuggestedEndpoints(scheme string, port int) []string {
	ips := DetectLocalIPs()
	out := make([]string, 0, len(ips)+1)
	for _, ip := range ips {
		out = append(out, fmt.Sprintf("%s://%s:%d", scheme, ip, port))
	}
	if mdns := LocalMDNSName(); mdns != "" {
		out = append(out, fmt.Sprintf("%s://%s:%d", scheme, mdns, port))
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

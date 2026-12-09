package esphome

import (
	"net"
	"strings"
	"time"
)

// DefaultPort is the default TCP port for ESPHome's Native API.
const DefaultPort = "6053"

// NormalizeAddress guarantees host carries a TCP port, defaulting to 6053.
func NormalizeAddress(host string) string {
	host = strings.TrimSpace(host)
	if host == "" {
		return ""
	}
	if _, _, err := net.SplitHostPort(host); err == nil {
		return host
	}
	host = strings.TrimPrefix(host, "[")
	host = strings.TrimSuffix(host, "]")
	return net.JoinHostPort(host, DefaultPort)
}

// ResolveLocalAdvertiseHost determines the local interface IP used to reach
// peerAddr without transmitting any packets.
func ResolveLocalAdvertiseHost(peerAddr string) (string, error) {
	target := NormalizeAddress(peerAddr)
	conn, err := net.DialTimeout("udp", target, 2*time.Second)
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()
	udpAddr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || udpAddr.IP == nil {
		return "", nil
	}
	return udpAddr.IP.String(), nil
}

// Copyright (c) 2025-2026 Oleg Ivanchenko
// SPDX-License-Identifier: GPL-3.0-or-later

package exclusions

import (
	"encoding/base64"
	"fmt"
	"net"
	"net/netip"
	"strings"
)

// TrustedIPPrefixes returns canonical source networks for Logwatch reports.
func (c *Config) TrustedIPPrefixes() ([]netip.Prefix, error) {
	if c == nil || len(c.TrustedIPs) == 0 {
		return nil, nil
	}
	if version := strings.TrimSpace(c.Version); version != "1.3" && version != "1.4" {
		return nil, fmt.Errorf("trusted_ips requires exclusions version 1.3 or later")
	}
	if len(c.TrustedIPs) > maxPatternsPerList {
		return nil, fmt.Errorf("trusted_ips: too many entries (%d); maximum allowed is %d", len(c.TrustedIPs), maxPatternsPerList)
	}

	prefixes := make([]netip.Prefix, 0, len(c.TrustedIPs))
	seen := make(map[netip.Prefix]struct{}, len(c.TrustedIPs))
	for i, item := range c.TrustedIPs {
		prefix := trustedIPPrefix(strings.TrimSpace(item))
		if !prefix.IsValid() {
			return nil, fmt.Errorf("trusted_ips[%d]: expected an IPv4 or IPv6 address, CIDR range, or IPv4 network with a dotted netmask", i)
		}
		if _, found := seen[prefix]; found {
			return nil, fmt.Errorf("trusted_ips[%d]: duplicate network %s", i, prefix)
		}
		seen[prefix] = struct{}{}
		prefixes = append(prefixes, prefix)
	}
	return prefixes, nil
}

// SSHFingerprints returns the approved OpenSSH SHA256 public-key fingerprints.
func (c *Config) SSHFingerprints() ([]string, error) {
	if c == nil || len(c.TrustedSSHFingerprints) == 0 {
		return nil, nil
	}
	if strings.TrimSpace(c.Version) != "1.4" || len(c.TrustedIPs) == 0 {
		return nil, fmt.Errorf("trusted_ssh_fingerprints requires exclusions version 1.4 and trusted_ips")
	}
	if len(c.TrustedSSHFingerprints) > maxPatternsPerList {
		return nil, fmt.Errorf("trusted_ssh_fingerprints: maximum is %d entries", maxPatternsPerList)
	}
	fingerprints := make([]string, 0, len(c.TrustedSSHFingerprints))
	seen := make(map[string]struct{}, len(c.TrustedSSHFingerprints))
	for i, item := range c.TrustedSSHFingerprints {
		fingerprint := strings.TrimSpace(item)
		encoded, ok := strings.CutPrefix(fingerprint, "SHA256:")
		decoded, err := base64.RawStdEncoding.Strict().DecodeString(encoded)
		if !ok || err != nil || len(encoded) != 43 || len(decoded) != 32 {
			return nil, fmt.Errorf("trusted_ssh_fingerprints[%d]: expected an OpenSSH SHA256 fingerprint", i)
		}
		if _, duplicate := seen[fingerprint]; duplicate {
			return nil, fmt.Errorf("trusted_ssh_fingerprints[%d]: duplicate fingerprint", i)
		}
		seen[fingerprint] = struct{}{}
		fingerprints = append(fingerprints, fingerprint)
	}
	return fingerprints, nil
}

func trustedIPPrefix(entry string) netip.Prefix {
	if addr, err := netip.ParseAddr(entry); err == nil && addr.Zone() == "" {
		addr = addr.Unmap()
		return netip.PrefixFrom(addr, addr.BitLen())
	}
	if prefix, err := netip.ParsePrefix(entry); err == nil {
		if prefix.Addr().Is4In6() && prefix.Bits() >= 96 {
			prefix = netip.PrefixFrom(prefix.Addr().Unmap(), prefix.Bits()-96)
		}
		return prefix.Masked()
	}

	address, mask, found := strings.Cut(entry, "/")
	if found {
		addr, addrErr := netip.ParseAddr(address)
		maskAddr, maskErr := netip.ParseAddr(mask)
		if addrErr == nil && maskErr == nil && addr.Is4() && maskAddr.Is4() {
			maskBytes := maskAddr.As4()
			ones, bits := net.IPMask(maskBytes[:]).Size()
			if bits == 32 {
				return netip.PrefixFrom(addr, ones).Masked()
			}
		}
	}
	return netip.Prefix{}
}

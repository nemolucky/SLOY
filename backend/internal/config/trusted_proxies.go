package config

import (
	"errors"
	"net/netip"
	"strings"
)

type TrustedProxies []netip.Prefix

func (p *TrustedProxies) UnmarshalText(text []byte) error {
	var prefixes TrustedProxies
	if strings.TrimSpace(string(text)) != "" {
		for _, value := range strings.Split(string(text), ",") {
			value = strings.TrimSpace(value)
			if addr, err := netip.ParseAddr(value); err == nil && addr.Zone() == "" {
				addr = addr.Unmap()
				prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
				continue
			}
			prefix, err := netip.ParsePrefix(value)
			if err != nil {
				return errors.New("HTTP_TRUSTED_PROXIES must contain IP addresses or CIDRs")
			}
			if prefix.Addr().Is4In6() {
				if prefix.Bits() <= 96 {
					return errors.New("HTTP_TRUSTED_PROXIES contains an overly broad mapped IPv4 network")
				}
				prefix = netip.PrefixFrom(prefix.Addr().Unmap(), prefix.Bits()-96)
			}
			if prefix.Bits() == 0 {
				return errors.New("HTTP_TRUSTED_PROXIES must not trust an entire address family")
			}
			prefixes = append(prefixes, prefix.Masked())
		}
	}
	*p = prefixes
	return nil
}
